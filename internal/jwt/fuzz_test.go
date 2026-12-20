package jwt

import "testing"

func FuzzParse(f *testing.F) {
	f.Add("a.b.c")
	f.Add("eyJhbGciOiJub25lIn0.e30.")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		tok, err := Parse(raw)
		if err == nil && tok == nil {
			t.Fatal("Parse returned nil token and nil error")
		}
	})
}
