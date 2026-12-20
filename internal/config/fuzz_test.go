package config

import "testing"

func FuzzParse(f *testing.F) {
	f.Add([]byte("version: \"1\"\nadmin:\n  token: test\n"))
	f.Add([]byte(`{"version":"1","admin":{"token":"x"}}`))
	f.Add([]byte("gateway: {proxy_listen: \":8080\"}"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		cfg, err := Parse(raw)
		if err == nil && cfg == nil {
			t.Fatal("Parse returned nil config and nil error")
		}
	})
}
