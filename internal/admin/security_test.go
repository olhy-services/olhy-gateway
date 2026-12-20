package admin_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func applyConfigForTest(t *testing.T, f *fixture, mutate func(cfg *config.Config)) {
	t.Helper()
	cfg, err := f.controller.Current()
	if err != nil {
		t.Fatal(err)
	}
	mutate(cfg)
	if err := f.controller.Apply(cfg, false); err != nil {
		t.Fatalf("apply fixture config: %v", err)
	}
}

func TestAdminRBACAndNamedTokens(t *testing.T) {
	f := newFixture(t)
	applyConfigForTest(t, f, func(cfg *config.Config) {
		cfg.Admin.Tokens = []config.AdminToken{
			{Name: "viewer", Token: "viewer-token", Role: "viewer"},
			{Name: "ops", Token: "ops-token", Role: "operator"},
			{Name: "root", Token: "root-token", Role: "admin"},
		}
	})

	if rec := f.request(t, http.MethodGet, "/api/v1/status", "viewer-token", nil); rec.Code != http.StatusOK {
		t.Fatalf("viewer read status = %d", rec.Code)
	}
	if rec := f.request(t, http.MethodPost, "/api/v1/ui", "viewer-token", []byte(`{"title":"Nope"}`)); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer write status = %d, want 403", rec.Code)
	}
	if rec := f.request(t, http.MethodPost, "/api/v1/ui", "ops-token", []byte(`{"title":"Ops"}`)); rec.Code != http.StatusOK {
		t.Fatalf("operator ui status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/config/export?secrets=1", "ops-token", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("operator export secrets status = %d, want 403", rec.Code)
	}
	if rec := f.request(t, http.MethodPost, "/api/v1/admin/token/rotate", "ops-token", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("operator rotate status = %d, want 403", rec.Code)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/audit", "ops-token", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("operator audit status = %d, want 403", rec.Code)
	}
	rec := f.request(t, http.MethodPost, "/api/v1/admin/tokens/viewer/rotate", "root-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("named rotate status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.Token == "" {
		t.Fatalf("rotate payload = %s (%v)", rec.Body.String(), err)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", "viewer-token", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old viewer token status = %d, want 401", rec.Code)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", payload.Token, nil); rec.Code != http.StatusOK {
		t.Fatalf("new viewer token status = %d", rec.Code)
	}
	auditRec := f.request(t, http.MethodGet, "/api/v1/audit", "root-token", nil)
	if auditRec.Code != http.StatusOK || !strings.Contains(auditRec.Body.String(), `"verified":true`) {
		t.Fatalf("audit = %d %s", auditRec.Code, auditRec.Body.String())
	}
	if !strings.Contains(auditRec.Body.String(), "token.rotate") {
		t.Fatalf("audit missing token.rotate: %s", auditRec.Body.String())
	}
}

func TestAdminTwoPersonApproval(t *testing.T) {
	f := newFixture(t)
	applyConfigForTest(t, f, func(cfg *config.Config) {
		cfg.Admin.RequireApproval = true
		cfg.Admin.Tokens = []config.AdminToken{
			{Name: "alice", Token: "alice-token", Role: "operator"},
			{Name: "bob", Token: "bob-token", Role: "operator"},
			{Name: "root", Token: "root-token", Role: "admin"},
		}
	})

	current, err := f.controller.Current()
	if err != nil {
		t.Fatal(err)
	}
	current.UI.Title = "Aprovado em Quatro Olhos"
	raw, err := config.MarshalYAML(current)
	if err != nil {
		t.Fatal(err)
	}
	rec := f.request(t, http.MethodPut, "/api/v1/config", "alice-token", raw)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("propose status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var proposal struct {
		Pending    bool   `json:"pending"`
		ChangeID   string `json:"change_id"`
		ProposedBy string `json:"proposed_by"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &proposal); err != nil {
		t.Fatal(err)
	}
	if !proposal.Pending || proposal.ChangeID == "" || proposal.ProposedBy != "alice" {
		t.Fatalf("proposal = %+v", proposal)
	}
	if got := f.controller.CurrentRef().UI.Title; got == "Aprovado em Quatro Olhos" {
		t.Fatal("proposal was applied before approval")
	}
	if rec := f.request(t, http.MethodPost, "/api/v1/config/changes/"+proposal.ChangeID+"/approve", "alice-token", nil); rec.Code != http.StatusConflict {
		t.Fatalf("self approve status = %d, want 409", rec.Code)
	}
	rec = f.request(t, http.MethodPost, "/api/v1/config/changes/"+proposal.ChangeID+"/approve", "bob-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := f.controller.CurrentRef().UI.Title; got != "Aprovado em Quatro Olhos" {
		t.Fatalf("UI.Title after approval = %q", got)
	}

	// Rejection by a second principal keeps the live config.
	next := *f.controller.CurrentRef()
	next.UI.Title = "Rejeitado"
	raw2, _ := config.MarshalYAML(&next)
	rec = f.request(t, http.MethodPut, "/api/v1/config", "alice-token", raw2)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("second propose status = %d", rec.Code)
	}
	var proposal2 struct {
		ChangeID string `json:"change_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &proposal2)
	if rec := f.request(t, http.MethodPost, "/api/v1/config/changes/"+proposal2.ChangeID+"/reject", "bob-token", nil); rec.Code != http.StatusOK {
		t.Fatalf("reject status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := f.controller.CurrentRef().UI.Title; got != "Aprovado em Quatro Olhos" {
		t.Fatalf("rejected change altered config: %q", got)
	}

	// Audit chain covers propose/approve/reject and verifies.
	rec = f.request(t, http.MethodGet, "/api/v1/audit", "root-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"config.propose", "config.approve", "config.reject", `"verified":true`} {
		if !strings.Contains(body, want) {
			t.Fatalf("audit missing %q: %s", want, body)
		}
	}
}

func TestAdminJWTRevocationEndpoints(t *testing.T) {
	f := newFixture(t)
	rec := f.request(t, http.MethodPost, "/api/v1/security/jwt/revocations", testToken, []byte(`{"jti":"token-123","ttl_seconds":60}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/security/jwt/revocations", testToken, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "token-123") {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodDelete, "/api/v1/security/jwt/revocations/token-123", testToken, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unrevoke status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = f.request(t, http.MethodGet, "/api/v1/security/jwt/revocations", testToken, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "token-123") {
		t.Fatalf("list after delete = %d %s", rec.Code, rec.Body.String())
	}
}

func signTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	payload, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestAdminOIDCAuthenticationAndMFA(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := map[string]any{
		"keys": []any{map[string]any{
			"kty": "RSA",
			"kid": "k1",
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}},
	}
	rawJWKS, _ := json.Marshal(jwks)
	jwksServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(rawJWKS)
	}))
	defer jwksServer.Close()

	f := newFixture(t)
	applyConfigForTest(t, f, func(cfg *config.Config) {
		cfg.Admin.OIDC = &config.AdminOIDC{
			Issuer:       "https://idp.example.test",
			Audience:     "olhy-admin",
			JWKSURL:      jwksServer.URL,
			RolesClaim:   "roles",
			RequireMFA:   true,
			MFAACRValues: []string{"mfa"},
			Roles:        map[string]string{"bank-admin": "admin", "bank-viewer": "viewer"},
		}
	})
	baseClaims := func(roles []any, acr string) map[string]any {
		claims := map[string]any{
			"iss":   "https://idp.example.test",
			"aud":   "olhy-admin",
			"sub":   "analyst-42",
			"exp":   time.Now().Add(time.Hour).Unix(),
			"roles": roles,
		}
		if acr != "" {
			claims["acr"] = acr
		}
		return claims
	}

	viewerToken := signTestJWT(t, key, "k1", baseClaims([]any{"bank-viewer"}, "mfa"))
	// Authentication uses Authorization header; fixture.request accepts token param.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req.Header.Set("Authorization", "Bearer "+viewerToken)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("oidc viewer status = %d, body = %s", rec.Code, rec.Body.String())
	}

	noMFA := signTestJWT(t, key, "k1", baseClaims([]any{"bank-viewer"}, ""))
	rec = f.request(t, http.MethodGet, "/api/v1/status", noMFA, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("oidc without MFA status = %d, want 401", rec.Code)
	}

	adminToken := signTestJWT(t, key, "k1", baseClaims([]any{"bank-admin"}, "mfa"))
	rec = f.request(t, http.MethodGet, "/api/v1/audit", adminToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("oidc admin audit status = %d, body = %s", rec.Code, rec.Body.String())
	}

	unmappedRole := signTestJWT(t, key, "k1", baseClaims([]any{"unknown"}, "mfa"))
	rec = f.request(t, http.MethodGet, "/api/v1/status", unmappedRole, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("oidc unmapped role status = %d, want 401", rec.Code)
	}
}
