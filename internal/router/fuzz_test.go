package router

import (
	"net/http"
	"testing"
)

func FuzzMatchPath(f *testing.F) {
	f.Add("/api/v1/orders/123")
	f.Add("/../../etc/passwd")
	f.Add("/%2e%2e/admin")
	f.Add("//a/./b/../c/")
	r, err := New([]Route{
		{Name: "api", Paths: []string{"/api"}},
		{Name: "regex", Paths: []string{"~^/v[0-9]+/items"}, StripPath: true},
		{Name: "exact", Paths: []string{"=/_health"}},
		{Name: "host", Hosts: []string{"*.example.com"}, Paths: []string{"/"}},
	})
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, path string) {
		m, ok := r.Match(Request{Method: http.MethodGet, Host: "api.example.com", Path: path, Header: http.Header{}})
		if ok && m.Route == "" {
			t.Fatal("matched route without name")
		}
	})
}
