package plugins

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/jwt"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("key-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		if env.Consumers == nil || len(env.Consumers.ByKey) == 0 {
			if !plugin.Bool(raw, "allow_no_consumers", false) {
				return nil, errConfig("key-auth", "no consumer has key_auth credentials")
			}
		}
		return &keyAuth{
			base:            base{name: "key-auth", priority: 30},
			keyNames:        plugin.StringSlice(raw, "key_names", []string{"X-API-Key"}),
			queryParam:      plugin.String(raw, "query_param", "apikey"),
			hideCredentials: plugin.Bool(raw, "hide_credentials", false),
			env:             env,
		}, nil
	})
	plugin.Register("basic-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		if env.Consumers == nil || len(env.Consumers.Basic) == 0 {
			return nil, errConfig("basic-auth", "no consumer has basic_auth credentials")
		}
		return &basicAuth{
			base:            base{name: "basic-auth", priority: 31},
			realm:           plugin.String(raw, "realm", "olhy-gateway"),
			hideCredentials: plugin.Bool(raw, "hide_credentials", false),
			env:             env,
		}, nil
	})
	plugin.Register("jwt", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		return newJWTAuth(raw, env)
	})
}

func applyConsumer(ctx *plugin.Context, consumer *config.Consumer) {
	ctx.Consumer = consumer
	ctx.R.Header.Set("X-Consumer-Username", consumer.Username)
	if consumer.CustomID != "" {
		ctx.R.Header.Set("X-Consumer-Custom-Id", consumer.CustomID)
	}
	ctx.Vars["consumer"] = consumer.Username
}

func consumerResponseHeaders(ctx *plugin.Context) {
	if ctx.Consumer == nil {
		return
	}
	h := ctx.ResponseHeader()
	h.Set("X-Consumer-Username", ctx.Consumer.Username)
	if ctx.Consumer.CustomID != "" {
		h.Set("X-Consumer-Custom-Id", ctx.Consumer.CustomID)
	}
}

type keyAuth struct {
	base
	keyNames        []string
	queryParam      string
	hideCredentials bool
	env             *plugin.Env
}

func (p *keyAuth) OnRequest(ctx *plugin.Context) error {
	if ctx.Consumer != nil {
		return nil
	}
	key, source := extractAPIKey(ctx.R, p.keyNames, p.queryParam)
	if key == "" {
		ctx.ResponseHeader().Set("WWW-Authenticate", `Key realm="olhy-gateway"`)
		ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "No API key found in request"})
		return nil
	}
	if p.env.Consumers == nil {
		ctx.ResponseHeader().Set("WWW-Authenticate", `Key realm="olhy-gateway"`)
		ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "Invalid API key"})
		return nil
	}
	consumer := p.env.Consumers.ByKey[plugin.Hash(key)]
	if consumer == nil {
		ctx.ResponseHeader().Set("WWW-Authenticate", `Key realm="olhy-gateway"`)
		ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "Invalid API key"})
		return nil
	}
	applyConsumer(ctx, consumer)
	if p.hideCredentials {
		switch source {
		case "header":
			for _, name := range p.keyNames {
				ctx.R.Header.Del(name)
			}
		case "query":
			removeQueryParam(ctx.R, p.queryParam)
		}
	}
	return nil
}

func (p *keyAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}

func extractAPIKey(r *http.Request, names []string, query string) (string, string) {
	for _, name := range names {
		if v := r.Header.Get(name); v != "" {
			return v, "header"
		}
	}
	if query != "" && query != "off" {
		if v := r.URL.Query().Get(query); v != "" {
			return v, "query"
		}
	}
	return "", ""
}

func removeQueryParam(r *http.Request, name string) {
	q := r.URL.Query()
	if !q.Has(name) {
		return
	}
	q.Del(name)
	r.URL.RawQuery = q.Encode()
}

type basicAuth struct {
	base
	realm           string
	hideCredentials bool
	env             *plugin.Env
}

func (p *basicAuth) OnRequest(ctx *plugin.Context) error {
	if ctx.Consumer != nil {
		return nil
	}
	username, password, ok := parseBasicAuth(ctx.R.Header.Get("Authorization"))
	if !ok {
		p.challenge(ctx)
		return nil
	}
	entry, found := p.env.Consumers.Basic[username]
	if !found || subtle.ConstantTimeCompare([]byte(entry.PasswordHash), []byte(plugin.Hash(password))) != 1 {
		p.challenge(ctx)
		return nil
	}
	applyConsumer(ctx, entry.Consumer)
	if p.hideCredentials {
		ctx.R.Header.Del("Authorization")
	}
	return nil
}

func (p *basicAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}

func (p *basicAuth) challenge(ctx *plugin.Context) {
	ctx.ResponseHeader().Set("WWW-Authenticate", `Basic realm="`+p.realm+`"`)
	ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "Unauthorized"})
}

func parseBasicAuth(header string) (string, string, bool) {
	const prefix = "Basic "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(header[len(prefix):]))
	if err != nil {
		return "", "", false
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	return user, pass, ok
}

type jwtAuth struct {
	base
	verifier           *jwt.Verifier
	consumerVerif      map[string]*jwt.Verifier
	header             string
	tokenParam         string
	issuer             string
	audience           string
	leeway             time.Duration
	requireExp         bool
	requireJTI         bool
	revocationFailOpen bool
	consumerClaim      string
	hideCredentials    bool
	requireConsumer    bool
	env                *plugin.Env
}

func newJWTAuth(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
	p := &jwtAuth{
		base:               base{name: "jwt", priority: 32},
		header:             plugin.String(raw, "header", "Authorization"),
		tokenParam:         plugin.String(raw, "token_param", ""),
		issuer:             plugin.String(raw, "issuer", ""),
		audience:           plugin.String(raw, "audience", ""),
		leeway:             plugin.Duration(raw, "leeway", 30*time.Second),
		requireExp:         plugin.Bool(raw, "require_exp", true),
		requireJTI:         plugin.Bool(raw, "require_jti", false),
		revocationFailOpen: plugin.Bool(raw, "revocation_fail_open", false),
		consumerClaim:      plugin.String(raw, "consumer_claim", "sub"),
		hideCredentials:    plugin.Bool(raw, "hide_credentials", true),
		requireConsumer:    plugin.Bool(raw, "require_consumer", false),
		env:                env,
		consumerVerif:      map[string]*jwt.Verifier{},
	}
	algorithm := strings.ToUpper(plugin.String(raw, "algorithm", ""))
	secret := plugin.String(raw, "secret", "")
	publicKeyPEM := plugin.String(raw, "public_key", "")
	jwksURL := plugin.String(raw, "jwks_url", "")

	switch {
	case jwksURL != "":
		p.verifier = &jwt.Verifier{Algorithm: algorithm, JWKS: jwt.NewJWKS(jwksURL)}
	case publicKeyPEM != "":
		key, err := jwt.ParsePublicKey(publicKeyPEM)
		if err != nil {
			return nil, errConfig("jwt", "invalid public_key: "+err.Error())
		}
		if algorithm == "" {
			algorithm = "RS256"
		}
		p.verifier = &jwt.Verifier{Algorithm: algorithm, PublicKey: key}
	case secret != "":
		if algorithm == "" {
			algorithm = "HS256"
		}
		p.verifier = &jwt.Verifier{Algorithm: algorithm, Secret: []byte(secret)}
	default:
		return nil, errConfig("jwt", "one of secret, public_key or jwks_url is required")
	}

	if env.Consumers != nil {
		for key, entry := range env.Consumers.JWT {
			v := &jwt.Verifier{}
			alg := strings.ToUpper(entry.Secret.Algorithm)
			if alg == "" {
				alg = "HS256"
			}
			v.Algorithm = alg
			if entry.Secret.PublicKey != "" {
				pub, err := jwt.ParsePublicKey(entry.Secret.PublicKey)
				if err != nil {
					return nil, errConfig("jwt", "consumer "+entry.Consumer.Username+": invalid public_key")
				}
				v.PublicKey = pub
			} else {
				v.Secret = []byte(entry.Secret.Secret)
			}
			p.consumerVerif[key] = v
		}
	}
	return p, nil
}

func (p *jwtAuth) OnRequest(ctx *plugin.Context) error {
	if ctx.Consumer != nil {
		return nil
	}
	token := p.extractToken(ctx.R)
	if token == "" {
		p.challenge(ctx, "Missing bearer token")
		return nil
	}
	unverified, err := jwt.Parse(token)
	if err != nil {
		p.challenge(ctx, "Malformed token")
		return nil
	}
	key, _ := jwt.StringClaim(unverified.Claims, "iss")
	if key == "" {
		key, _ = jwt.StringClaim(unverified.Claims, "key")
	}

	verifier := p.verifier
	var entry *plugin.JWTEntry
	if key != "" && p.env.Consumers != nil {
		if e, ok := p.env.Consumers.JWT[key]; ok {
			copyEntry := e
			entry = &copyEntry
			if cv, ok := p.consumerVerif[key]; ok {
				verifier = cv
			}
		}
	}
	parsed, err := verifier.Verify(token)
	if err != nil {
		p.challenge(ctx, "Invalid token")
		return nil
	}
	if err := jwt.ValidateClaims(parsed, jwt.Options{
		Leeway:     p.leeway,
		Issuer:     p.issuer,
		Audience:   p.audience,
		RequireExp: p.requireExp,
	}); err != nil {
		p.challenge(ctx, "Invalid token")
		return nil
	}
	jti, _ := jwt.StringClaim(parsed.Claims, "jti")
	if p.requireJTI && jti == "" {
		p.challenge(ctx, "Token missing jti")
		return nil
	}
	if jti != "" && p.env != nil && p.env.Revocations != nil && p.env.Revocations.IsRevoked(jti) {
		p.challenge(ctx, "Token revoked")
		return nil
	}
	if jti != "" && p.env != nil && p.env.Redis != nil {
		rctx, cancel := context.WithTimeout(ctx.R.Context(), 500*time.Millisecond)
		revoked, err := plugin.IsJTIRevoked(rctx, p.env.Redis, p.env.RedisPrefix, jti)
		cancel()
		if err != nil {
			if !p.revocationFailOpen {
				p.challenge(ctx, "Token revocation check unavailable")
				return nil
			}
		} else if revoked {
			p.challenge(ctx, "Token revoked")
			return nil
		}
	}

	if entry != nil {
		applyConsumer(ctx, entry.Consumer)
	} else if sub, ok := jwt.StringClaim(parsed.Claims, p.consumerClaim); ok && p.env.Consumers != nil {
		if consumer := p.env.Consumers.ForSubject(sub); consumer != nil {
			applyConsumer(ctx, consumer)
		}
	}
	if p.requireConsumer && ctx.Consumer == nil {
		p.challenge(ctx, "Token is not bound to a consumer")
		return nil
	}
	if p.hideCredentials {
		ctx.R.Header.Del(p.header)
		if p.tokenParam != "" {
			removeQueryParam(ctx.R, p.tokenParam)
		}
	}
	return nil
}

func (p *jwtAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}

func (p *jwtAuth) extractToken(r *http.Request) string {
	if p.header != "" {
		v := r.Header.Get(p.header)
		if len(v) > 7 && strings.EqualFold(v[:7], "Bearer ") {
			return strings.TrimSpace(v[7:])
		}
	}
	if p.tokenParam != "" {
		return r.URL.Query().Get(p.tokenParam)
	}
	return ""
}

func (p *jwtAuth) challenge(ctx *plugin.Context, message string) {
	ctx.ResponseHeader().Set("WWW-Authenticate", `Bearer realm="olhy-gateway"`)
	ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": message})
}

func errConfig(pluginName, message string) error {
	return &configError{plugin: pluginName, message: message}
}

type configError struct {
	plugin  string
	message string
}

func (e *configError) Error() string { return e.plugin + ": " + e.message }
