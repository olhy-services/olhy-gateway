package telemetry

import (
	"strings"
	"testing"
)

func TestRedactQueryHandlesEncodedAndCustomKeys(t *testing.T) {
	raw := "normal=ok&token=abc&x_custom_secret=leak&api_key=123&access_token=zzz&encoded%5Ftoken=hidden"
	out := RedactQuery(raw)
	for _, secret := range []string{"abc", "leak", "123", "zzz", "hidden"} {
		if strings.Contains(out, secret) {
			t.Fatalf("query leaked %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "normal=ok") {
		t.Fatalf("normal parameter lost: %s", out)
	}
}

func TestIsSecretHeaderRecognizesCustomAuthHeaders(t *testing.T) {
	for _, name := range []string{
		"Authorization", "Cookie", "X-API-Key", "X-Gateway-Signature",
		"X-Hmac-Signature", "X-Custom-Key", "X-Auth-Token", "X-Client-Secret",
	} {
		if !IsSecretHeader(name) {
			t.Fatalf("header %q should be considered secret", name)
		}
	}
	for _, name := range []string{"Content-Type", "Accept", "X-Request-Id", "User-Agent"} {
		if IsSecretHeader(name) {
			t.Fatalf("header %q should not be considered secret", name)
		}
	}
}
