package telemetry

import "testing"

func FuzzRedactQuery(f *testing.F) {
	f.Add("token=abc&normal=1")
	f.Add("x%5Fapi%5Fkey=leak&q=ok")
	f.Add("&&=&")
	f.Fuzz(func(t *testing.T, raw string) {
		out := RedactQuery(raw)
		if out == "" && raw != "" {
			t.Fatal("redaction dropped non-empty query")
		}
	})
}

func FuzzIsSecretHeader(f *testing.F) {
	f.Add("Authorization")
	f.Add("X-Custom-Key")
	f.Add("Content-Type")
	f.Fuzz(func(t *testing.T, name string) {
		_ = IsSecretHeader(name)
	})
}
