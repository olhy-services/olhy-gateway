package jwt

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func signHS256(t *testing.T, secret string, claims map[string]any) string {
	t.Helper()
	header := map[string]any{"alg": "HS256", "typ": "JWT"}
	hb, _ := json.Marshal(header)
	cb, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestVerifyHS256(t *testing.T) {
	raw := signHS256(t, "topsecret", map[string]any{"sub": "user-1", "exp": time.Now().Add(time.Hour).Unix()})
	v := &Verifier{Algorithm: "HS256", Secret: []byte("topsecret")}
	tok, err := v.Verify(raw)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if sub, _ := StringClaim(tok.Claims, "sub"); sub != "user-1" {
		t.Fatalf("unexpected sub %q", sub)
	}
}

func TestVerifyWrongSecret(t *testing.T) {
	raw := signHS256(t, "topsecret", map[string]any{"sub": "user-1"})
	v := &Verifier{Algorithm: "HS256", Secret: []byte("other")}
	if _, err := v.Verify(raw); err == nil {
		t.Fatal("expected signature failure")
	}
}

func TestVerifyTamperedPayload(t *testing.T) {
	raw := signHS256(t, "topsecret", map[string]any{"sub": "user-1"})
	parts := []byte(raw)
	parts[10] ^= 0x01
	v := &Verifier{Algorithm: "HS256", Secret: []byte("topsecret")}
	if _, err := v.Verify(string(parts)); err == nil {
		t.Fatal("expected tamper detection")
	}
}

func TestExpired(t *testing.T) {
	raw := signHS256(t, "s", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()})
	v := &Verifier{Algorithm: "HS256", Secret: []byte("s")}
	tok, err := v.Verify(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateClaims(tok, Options{}); err == nil {
		t.Fatal("expected expired error")
	}
}

func TestAlgorithmConfusion(t *testing.T) {
	raw := signHS256(t, "s", map[string]any{})
	v := &Verifier{Algorithm: "RS256", Secret: []byte("s")}
	if _, err := v.Verify(raw); err == nil {
		t.Fatal("expected algorithm mismatch")
	}
}

func TestAudience(t *testing.T) {
	raw := signHS256(t, "s", map[string]any{"aud": []any{"api", "web"}})
	v := &Verifier{Algorithm: "HS256", Secret: []byte("s")}
	tok, _ := v.Verify(raw)
	if err := ValidateClaims(tok, Options{Audience: "web"}); err != nil {
		t.Fatalf("expected audience match: %v", err)
	}
	if err := ValidateClaims(tok, Options{Audience: "other"}); err == nil {
		t.Fatal("expected audience mismatch")
	}
}
