package plugins

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("cors", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		origins := plugin.StringSlice(raw, "origins", []string{"*"})
		credentials := plugin.Bool(raw, "credentials", false)
		if credentials {
			for _, o := range origins {
				if strings.TrimSpace(o) == "*" {
					return nil, errConfig("cors", "wildcard origin '*' cannot be combined with credentials: true")
				}
			}
		}
		return &cors{
			base:          base{name: "cors", priority: 10},
			origins:       origins,
			methods:       plugin.StringSlice(raw, "methods", []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}),
			headers:       plugin.StringSlice(raw, "headers", nil),
			exposeHeaders: plugin.StringSlice(raw, "exposed_headers", nil),
			credentials:   credentials,
			maxAge:        plugin.Int(raw, "max_age", 3600),
		}, nil
	})
}

type cors struct {
	base
	origins       []string
	methods       []string
	headers       []string
	exposeHeaders []string
	credentials   bool
	maxAge        int
}

func (p *cors) OnRequest(ctx *plugin.Context) error {
	origin := ctx.R.Header.Get("Origin")
	if origin == "" {
		return nil
	}
	allowed, wildcard := p.allowedOrigin(origin)
	if !allowed {
		if isPreflight(ctx.R) {
			ctx.AbortJSON(http.StatusForbidden, map[string]string{"message": "origin not allowed"})
		}
		return nil
	}
	ctx.Vars["cors_origin"] = origin
	ctx.Vars["cors_wildcard"] = wildcard
	if isPreflight(ctx.R) {
		p.apply(ctx, origin, wildcard)
		ctx.Abort(http.StatusNoContent, "", nil)
	}
	return nil
}

func (p *cors) OnResponse(ctx *plugin.Context) error {
	origin, _ := ctx.Vars["cors_origin"].(string)
	if origin == "" {
		return nil
	}
	wildcard, _ := ctx.Vars["cors_wildcard"].(bool)
	p.apply(ctx, origin, wildcard)
	return nil
}

func (p *cors) apply(ctx *plugin.Context, origin string, wildcard bool) {
	h := ctx.ResponseHeader()
	allowOrigin := origin
	if wildcard && !p.credentials {
		allowOrigin = "*"
	}
	h.Set("Access-Control-Allow-Origin", allowOrigin)
	ensureVary(h, "Origin")
	if p.credentials {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	if isPreflight(ctx.R) {
		h.Set("Access-Control-Allow-Methods", strings.Join(p.methods, ", "))
		reqHeaders := ctx.R.Header.Get("Access-Control-Request-Headers")
		switch {
		case len(p.headers) > 0:
			h.Set("Access-Control-Allow-Headers", strings.Join(p.headers, ", "))
		case reqHeaders != "":
			h.Set("Access-Control-Allow-Headers", reqHeaders)
		}
		if p.maxAge > 0 {
			h.Set("Access-Control-Max-Age", strconv.Itoa(p.maxAge))
		}
	}
	if len(p.exposeHeaders) > 0 {
		h.Set("Access-Control-Expose-Headers", strings.Join(p.exposeHeaders, ", "))
	}
}

func (p *cors) allowedOrigin(origin string) (bool, bool) {
	for _, pattern := range p.origins {
		if pattern == "*" {
			return true, true
		}
		if strings.EqualFold(pattern, origin) {
			return true, false
		}
		if strings.HasPrefix(pattern, "*.") && strings.HasSuffix(origin, pattern[1:]) {
			return true, false
		}
	}
	return false, false
}

func isPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
}
