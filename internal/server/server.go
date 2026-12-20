// Package server binds the data plane and control plane listeners with
// optional TLS, HTTP/2 over TLS and graceful shutdown.
package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

// Server owns both listeners.
type Server struct {
	cfg   *config.Config
	proxy http.Handler
	admin http.Handler
	log   *slog.Logger

	mu        sync.Mutex
	servers   []*http.Server
	listeners []net.Listener
	errCh     chan error
	started   bool

	proxyAddr string
	adminAddr string
}

// New creates a server. adminHandler may be nil when the admin listener is
// disabled.
func New(cfg *config.Config, proxyHandler, adminHandler http.Handler, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{cfg: cfg, proxy: proxyHandler, admin: adminHandler, log: log, errCh: make(chan error, 4)}
}

// Errors returns fatal listener errors. The channel is closed on Shutdown.
func (s *Server) Errors() <-chan error { return s.errCh }

// ProxyAddr returns the bound proxy address (useful with ":0").
func (s *Server) ProxyAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proxyAddr
}

// AdminAddr returns the bound admin address.
func (s *Server) AdminAddr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.adminAddr
}

// Start binds the listeners and begins serving. It returns after both sockets
// are bound so callers can read the real addresses.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errors.New("server already started")
	}

	var (
		proxyTLS *tls.Config
		adminTLS *tls.Config
		err      error
	)
	if s.cfg.Gateway.ProxyTLS != nil {
		proxyTLS, err = buildTLS(s.cfg.Gateway.ProxyTLS)
		if err != nil {
			return fmt.Errorf("proxy tls: %w", err)
		}
	}
	if s.cfg.Gateway.AdminTLS != nil {
		adminTLS, err = buildTLS(s.cfg.Gateway.AdminTLS)
		if err != nil {
			return fmt.Errorf("admin tls: %w", err)
		}
	}

	proxyLn, err := net.Listen("tcp", s.cfg.Gateway.ProxyListen)
	if err != nil {
		return fmt.Errorf("listen proxy %s: %w", s.cfg.Gateway.ProxyListen, err)
	}
	s.proxyAddr = proxyLn.Addr().String()

	proxySrv := s.newHTTPServer(s.proxy, false)
	s.servers = append(s.servers, proxySrv)
	s.listeners = append(s.listeners, proxyLn)
	go s.serve(proxySrv, proxyLn, proxyTLS, "proxy")

	if s.admin != nil && !s.cfg.Admin.Disabled {
		adminLn, listenErr := net.Listen("tcp", s.cfg.Gateway.AdminListen)
		if listenErr != nil {
			_ = proxyLn.Close()
			return fmt.Errorf("listen admin %s: %w", s.cfg.Gateway.AdminListen, listenErr)
		}
		s.adminAddr = adminLn.Addr().String()
		adminSrv := s.newHTTPServer(s.admin, true)
		s.servers = append(s.servers, adminSrv)
		s.listeners = append(s.listeners, adminLn)
		go s.serve(adminSrv, adminLn, adminTLS, "admin")
	}

	s.started = true
	s.log.Info("listeners bound",
		"proxy", s.proxyAddr,
		"proxy_tls", proxyTLS != nil,
		"admin", s.adminAddr,
		"admin_tls", adminTLS != nil,
	)
	return nil
}

func (s *Server) newHTTPServer(handler http.Handler, admin bool) *http.Server {
	writeTimeout := s.cfg.Gateway.WriteTimeout.D()
	if !admin {
		// Reverse proxying streams bodies and WebSockets; a global write
		// deadline would cut long lived connections.
		writeTimeout = 0
	}
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: s.cfg.Gateway.ReadHeaderTimeout.D(),
		ReadTimeout:       s.cfg.Gateway.ReadTimeout.D(),
		WriteTimeout:      writeTimeout,
		IdleTimeout:       s.cfg.Gateway.IdleTimeout.D(),
		MaxHeaderBytes:    s.cfg.Gateway.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelWarn),
	}
}

func (s *Server) serve(srv *http.Server, ln net.Listener, tlsCfg *tls.Config, label string) {
	var err error
	if tlsCfg != nil {
		srv.TLSConfig = tlsCfg
		err = srv.ServeTLS(ln, "", "")
	} else {
		err = srv.Serve(ln)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		select {
		case s.errCh <- fmt.Errorf("%s listener: %w", label, err):
		default:
		}
		s.log.Error("listener stopped", "listener", label, "error", err)
	}
}

// Shutdown gracefully stops both listeners within the configured timeout.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	servers := append([]*http.Server(nil), s.servers...)
	s.mu.Unlock()
	if len(servers) == 0 {
		return nil
	}
	timeout := s.cfg.Gateway.ShutdownTimeout.D()
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	shutdownCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var wg sync.WaitGroup
	errs := make(chan error, len(servers))
	for _, srv := range servers {
		wg.Add(1)
		go func(srv *http.Server) {
			defer wg.Done()
			if err := srv.Shutdown(shutdownCtx); err != nil {
				errs <- err
			}
		}(srv)
	}
	wg.Wait()
	close(errs)
	close(s.errCh)
	for err := range errs {
		return err
	}
	return nil
}

func buildTLS(c *config.TLS) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load key pair: %w", err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"h2", "http/1.1"},
	}
	switch strings.TrimSpace(c.MinVersion) {
	case "", "1.2", "tls1.2", "TLS1.2":
		cfg.MinVersion = tls.VersionTLS12
	case "1.3", "tls1.3", "TLS1.3":
		cfg.MinVersion = tls.VersionTLS13
	default:
		return nil, fmt.Errorf("unsupported tls min_version %q", c.MinVersion)
	}
	if c.ClientCA != "" {
		pem, err := os.ReadFile(c.ClientCA)
		if err != nil {
			return nil, fmt.Errorf("read client ca: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("client ca %q has no valid certificate", c.ClientCA)
		}
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	if c.ClientCRL != "" {
		raw, err := os.ReadFile(c.ClientCRL)
		if err != nil {
			return nil, fmt.Errorf("read client crl: %w", err)
		}
		crls, err := parseCRLs(raw)
		if err != nil {
			return nil, fmt.Errorf("parse client crl: %w", err)
		}
		cfg.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return nil
			}
			now := time.Now()
			for _, rl := range crls {
				if !rl.NextUpdate.IsZero() && now.After(rl.NextUpdate) {
					return fmt.Errorf("revocation list expired at %s", rl.NextUpdate.UTC().Format(time.RFC3339))
				}
				for _, cert := range state.PeerCertificates {
					if string(cert.RawIssuer) != string(rl.RawIssuer) {
						continue
					}
					for _, entry := range rl.RevokedCertificateEntries {
						if entry.SerialNumber.Cmp(cert.SerialNumber) == 0 {
							return fmt.Errorf("client certificate revoked")
						}
					}
				}
			}
			return nil
		}
	}
	return cfg, nil
}

func parseCRLs(raw []byte) ([]*x509.RevocationList, error) {
	var crls []*x509.RevocationList
	rest := raw
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		rl, err := x509.ParseRevocationList(block.Bytes)
		if err != nil {
			return nil, err
		}
		crls = append(crls, rl)
	}
	if len(crls) == 0 {
		rl, err := x509.ParseRevocationList(raw)
		if err != nil {
			return nil, err
		}
		crls = append(crls, rl)
	}
	return crls, nil
}
