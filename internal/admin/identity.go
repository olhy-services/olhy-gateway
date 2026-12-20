package admin

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/jwt"
)

// Role is a control-plane authorization level.
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

func roleRank(r Role) int {
	switch r {
	case RoleAdmin:
		return 3
	case RoleOperator:
		return 2
	case RoleViewer:
		return 1
	default:
		return 0
	}
}

func parseRole(raw string) (Role, bool) {
	switch Role(strings.ToLower(strings.TrimSpace(raw))) {
	case RoleViewer:
		return RoleViewer, true
	case RoleOperator:
		return RoleOperator, true
	case RoleAdmin:
		return RoleAdmin, true
	default:
		return "", false
	}
}

type principal struct {
	Name   string
	Role   Role
	Method string
}

type principalKey struct{}

func withPrincipal(r *http.Request, p principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}

func principalFrom(r *http.Request) principal {
	p, _ := r.Context().Value(principalKey{}).(principal)
	return p
}

// authenticate verifies static named tokens, the legacy admin token, or an
// OIDC bearer JWT. Failed attempts are rate limited by the caller.
func (s *Server) authenticate(r *http.Request) (principal, bool) {
	cfg := s.adminConfig()
	if cfg == nil {
		return principal{}, false
	}
	token := requestToken(r)
	if token == "" {
		return principal{}, false
	}
	if cfg.Admin.Token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(cfg.Admin.Token)) == 1 {
		return principal{Name: "default", Role: RoleAdmin, Method: "token"}, true
	}
	for _, t := range cfg.Admin.Tokens {
		if t.Token == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(t.Token)) == 1 {
			role, ok := parseRole(t.Role)
			if !ok {
				return principal{}, false
			}
			return principal{Name: t.Name, Role: role, Method: "token"}, true
		}
	}
	if cfg.Admin.OIDC != nil {
		if p, ok := s.authenticateOIDC(cfg.Admin.OIDC, token); ok {
			return p, true
		}
	}
	return principal{}, false
}

func (s *Server) oidcVerifier(o *config.AdminOIDC) *jwt.Verifier {
	key := o.Issuer + "|" + o.Audience + "|" + o.JWKSURL
	s.oidcMu.Lock()
	defer s.oidcMu.Unlock()
	if s.oidcCache == nil {
		s.oidcCache = map[string]*jwt.Verifier{}
	}
	if v := s.oidcCache[key]; v != nil {
		return v
	}
	v := &jwt.Verifier{JWKS: jwt.NewJWKS(o.JWKSURL)}
	s.oidcCache[key] = v
	return v
}

func (s *Server) authenticateOIDC(o *config.AdminOIDC, token string) (principal, bool) {
	parsed, err := jwt.Parse(token)
	if err != nil {
		return principal{}, false
	}
	alg, _ := parsed.Header["alg"].(string)
	switch strings.ToUpper(alg) {
	case "RS256", "RS384", "RS512", "ES256", "ES384", "ES512":
	default:
		return principal{}, false
	}
	verified, err := s.oidcVerifier(o).Verify(token)
	if err != nil {
		return principal{}, false
	}
	if err := jwt.ValidateClaims(verified, jwt.Options{
		Leeway:     30 * time.Second,
		Issuer:     o.Issuer,
		Audience:   o.Audience,
		RequireExp: true,
	}); err != nil {
		return principal{}, false
	}
	if o.RequireMFA && !claimsHaveMFA(verified.Claims, o.MFAACRValues) {
		return principal{}, false
	}
	role, ok := roleFromClaims(verified.Claims, o.RolesClaim, o.Roles)
	if !ok {
		return principal{}, false
	}
	subjectClaim := o.SubjectClaim
	if subjectClaim == "" {
		subjectClaim = "sub"
	}
	subject, ok := jwt.StringClaim(verified.Claims, subjectClaim)
	if !ok || strings.TrimSpace(subject) == "" {
		return principal{}, false
	}
	return principal{Name: "oidc:" + subject, Role: role, Method: "oidc"}, true
}

func roleFromClaims(claims map[string]any, claimName string, mapping map[string]string) (Role, bool) {
	if claimName == "" {
		claimName = "roles"
	}
	var values []string
	switch v := claims[claimName].(type) {
	case string:
		if strings.TrimSpace(v) != "" {
			values = append(values, strings.TrimSpace(v))
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				values = append(values, strings.TrimSpace(s))
			}
		}
	}
	var best Role
	for _, value := range values {
		mapped, ok := mapping[value]
		if !ok {
			continue
		}
		r, ok := parseRole(mapped)
		if !ok {
			continue
		}
		if roleRank(r) > roleRank(best) {
			best = r
		}
	}
	return best, best != ""
}

func claimsHaveMFA(claims map[string]any, allowedACR []string) bool {
	if len(allowedACR) == 0 {
		allowedACR = []string{
			"mfa",
			"urn:mace:incommon:iap:silver",
			"http://schemas.openid.net/pape/policies/2007/06/multi-factor",
		}
	}
	if acr, ok := claims["acr"].(string); ok {
		for _, want := range allowedACR {
			if strings.EqualFold(acr, want) {
				return true
			}
		}
	}
	if amr, ok := claims["amr"].([]any); ok {
		for _, item := range amr {
			s, ok := item.(string)
			if !ok {
				continue
			}
			switch strings.ToLower(s) {
			case "mfa", "otp", "totp", "hwk", "swk":
				return true
			}
		}
	}
	return false
}

// requireRole wraps a handler enforcing the minimum control-plane role.
func (s *Server) requireRole(min Role, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := principalFrom(r)
		if roleRank(p.Role) < roleRank(min) {
			writeError(w, http.StatusForbidden, "insufficient role for this operation")
			return
		}
		next(w, r)
	}
}

func (s *Server) auditRequest(r *http.Request, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	p := principalFrom(r)
	s.Audit.Append(p.Name, string(p.Role), action, target, detail)
}
