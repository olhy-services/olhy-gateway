package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func writePEM(t *testing.T, path, typ string, der []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), mode); err != nil {
		t.Fatal(err)
	}
}

func makeCAAndLeaf(t *testing.T, serial int64) (*x509.Certificate, *ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	return caCert, caKey, leaf
}

func writeCRL(t *testing.T, path string, ca *x509.Certificate, caKey *ecdsa.PrivateKey, revoked *x509.Certificate, next time.Time) {
	t.Helper()
	der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
		Number:     big.NewInt(1),
		ThisUpdate: time.Now().Add(-time.Hour),
		NextUpdate: next,
		RevokedCertificateEntries: []x509.RevocationListEntry{{
			SerialNumber:   revoked.SerialNumber,
			RevocationTime: time.Now().Add(-time.Minute),
		}},
	}, ca, caKey)
	if err != nil {
		t.Fatal(err)
	}
	writePEM(t, path, "X509 CRL", der, 0o600)
}

func TestBuildTLSEnforcesClientCRL(t *testing.T) {
	dir := t.TempDir()
	caCert, caKey, revoked := makeCAAndLeaf(t, 42)
	_, _, active := makeCAAndLeaf(t, 43)
	// The active leaf must be issued by the same CA; re-issue with serial 43.
	activeKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(43),
		Subject:      pkix.Name{CommonName: "active-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	activeDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &activeKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	active, _ = x509.ParseCertificate(activeDER)

	serverKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serverTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "gateway"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTmpl, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	serverKeyDER, _ := x509.MarshalPKCS8PrivateKey(serverKey)
	certFile := filepath.Join(dir, "server.crt")
	keyFile := filepath.Join(dir, "server.key")
	caFile := filepath.Join(dir, "ca.crt")
	crlFile := filepath.Join(dir, "ca.crl")
	writePEM(t, certFile, "CERTIFICATE", serverDER, 0o600)
	writePEM(t, keyFile, "PRIVATE KEY", serverKeyDER, 0o600)
	writePEM(t, caFile, "CERTIFICATE", caCert.Raw, 0o600)
	writeCRL(t, crlFile, caCert, caKey, revoked, time.Now().Add(time.Hour))

	cfg, err := buildTLS(&config.TLS{CertFile: certFile, KeyFile: keyFile, ClientCA: caFile, ClientCRL: crlFile})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VerifyConnection == nil {
		t.Fatal("VerifyConnection not configured")
	}
	if err := cfg.VerifyConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{active}}); err != nil {
		t.Fatalf("active certificate rejected: %v", err)
	}
	if err := cfg.VerifyConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{revoked}}); err == nil {
		t.Fatal("revoked certificate was accepted")
	}
	// Expired CRL fails closed.
	writeCRL(t, crlFile, caCert, caKey, revoked, time.Now().Add(-time.Minute))
	expiredCfg, err := buildTLS(&config.TLS{CertFile: certFile, KeyFile: keyFile, ClientCA: caFile, ClientCRL: crlFile})
	if err != nil {
		t.Fatal(err)
	}
	if err := expiredCfg.VerifyConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{active}}); err == nil {
		t.Fatal("expired CRL was accepted")
	}
}
