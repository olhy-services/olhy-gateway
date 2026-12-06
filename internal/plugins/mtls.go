package plugins

import (
	"crypto/x509"
	"net/http"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("mtls-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		return &mtlsAuth{
			base:            base{name: "mtls-auth", priority: 34},
			requireConsumer: plugin.Bool(raw, "require_consumer", false),
			trustHeader:     plugin.Bool(raw, "trust_forwarded_header", false),
			header:          plugin.String(raw, "forwarded_header", "X-Client-Cert-CN"),
			env:             env,
		}, nil
	})
}

type mtlsAuth struct {
	base
	requireConsumer bool
	trustHeader     bool
	header          string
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

func (p *mtlsAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}
