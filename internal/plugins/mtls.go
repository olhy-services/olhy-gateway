package plugins

import (
	"crypto/x509"
	"net"
	"net/http"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("mtls-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		var trusted []*net.IPNet
		if env != nil {
			trusted = env.TrustedProxies
		}
		return &mtlsAuth{
			base:            base{name: "mtls-auth", priority: 34},
			requireConsumer: plugin.Bool(raw, "require_consumer", false),
			trustHeader:     plugin.Bool(raw, "trust_forwarded_header", false),
			header:          plugin.String(raw, "forwarded_header", "X-Client-Cert-CN"),
			trustedProxies:  trusted,
			env:             env,
		}, nil
	})
}

type mtlsAuth struct {
	base
	requireConsumer bool
	trustHeader     bool
	header          string
	trustedProxies  []*net.IPNet
	env             *plugin.Env
}

func (p *mtlsAuth) OnRequest(ctx *plugin.Context) error {
	if ctx.Consumer != nil {
		return nil
	}
	var cert *x509.Certificate
	if ctx.R.TLS != nil && len(ctx.R.TLS.PeerCertificates) > 0 {
		cert = ctx.R.TLS.PeerCertificates[0]
	}
	if cert == nil && p.trustHeader {
		// The forwarded header is only trustworthy when the direct peer is a
		// configured proxy; otherwise any client could assert its own CN.
		if !p.peerIsTrusted(ctx.R.RemoteAddr) {
			ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "client certificate required"})
			return nil
		}
		cn := ctx.R.Header.Get(p.header)
		if cn == "" {
			ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "client certificate required"})
			return nil
		}
		ctx.R.Header.Set("X-Client-Cert-CN", cn)
		ctx.Vars["mtls_cn"] = cn
		return p.bind(ctx, cn)
	}
	if cert == nil {
		ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "client certificate required"})
		return nil
	}
	cn := cert.Subject.CommonName
	subject := cert.Subject.String()
	ctx.R.Header.Set("X-Client-Cert-CN", cn)
	ctx.R.Header.Set("X-Client-Cert-Subject", subject)
	ctx.Vars["mtls_cn"] = cn
	return p.bind(ctx, cn)
}

func (p *mtlsAuth) bind(ctx *plugin.Context, cn string) error {
	if p.env.Consumers != nil {
		if consumer, ok := p.env.Consumers.ByUsername[cn]; ok {
			applyConsumer(ctx, consumer)
			return nil
		}
	}
	if p.requireConsumer {
		ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "client certificate is not bound to a consumer"})
	}
	return nil
}

func (p *mtlsAuth) peerIsTrusted(remoteAddr string) bool {
	if len(p.trustedProxies) == 0 {
		return false
	}
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, network := range p.trustedProxies {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func (p *mtlsAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}
