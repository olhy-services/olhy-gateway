package plugins

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func TestCircuitBreakerConcurrentOpenState(t *testing.T) {
	p := &circuitBreaker{
		base:             base{name: "circuit-breaker", priority: 50},
		failureThreshold: 1,
		successThreshold: 1,
		timeout:          20 * time.Millisecond,
		halfOpenMax:      1,
		statusCodes:      map[int]bool{500: true},
		states:           map[string]*circuitState{},
	}
	newCtx := func() *plugin.Context {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		rec := httptest.NewRecorder()
		return plugin.NewContext(rec, req, "route", "svc", "up", "127.0.0.1:1", "203.0.113.9")
	}

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				ctx := newCtx()
				if err := p.OnRequest(ctx); err != nil {
					t.Errorf("OnRequest: %v", err)
					return
				}
				if !ctx.Aborted() {
					ctx.Resp = &plugin.Response{Status: http.StatusInternalServerError, Header: make(http.Header)}
					_ = p.OnResponse(ctx)
				}
				time.Sleep(time.Millisecond)
			}
		}()
	}
	wg.Wait()
}
