package plugins

import (
	"net/http"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("circuit-breaker", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &circuitBreaker{
			base:             base{name: "circuit-breaker", priority: 50},
			failureThreshold: plugin.Int(raw, "failure_threshold", 5),
			successThreshold: plugin.Int(raw, "success_threshold", 2),
			timeout:          plugin.Duration(raw, "timeout", 30*time.Second),
			halfOpenMax:      plugin.Int(raw, "half_open_max", 1),
			statusCodes:      map[int]bool{},
			metrics:          env.Metrics,
			states:           map[string]*circuitState{},
		}
		for _, s := range plugin.IntSlice(raw, "status_codes", []int{500, 502, 503, 504}) {
			p.statusCodes[s] = true
		}
		if p.failureThreshold <= 0 {
			return nil, errConfig("circuit-breaker", "failure_threshold must be greater than zero")
		}
		return p, nil
	})
}

type circuitBreaker struct {
	base
	failureThreshold int
	successThreshold int
	timeout          time.Duration
	halfOpenMax      int
	statusCodes      map[int]bool
	metrics          *metrics.Metrics

	mu     sync.Mutex
	states map[string]*circuitState
}

type circuitState struct {
	open         bool
	halfOpen     bool
	failures     int
	successes    int
	openUntil    time.Time
	halfInFlight int
}

func (p *circuitBreaker) OnRequest(ctx *plugin.Context) error {
	key := p.key(ctx)
	p.mu.Lock()
	st := p.states[key]
	if st == nil {
		st = &circuitState{}
		p.states[key] = st
	}
	now := time.Now()
	if st.open && now.After(st.openUntil) {
		st.open = false
		st.halfOpen = true
		st.successes = 0
		st.halfInFlight = 0
	}
	if st.open {
		retryAfter := max(1, int(time.Until(st.openUntil).Seconds()))
		p.mu.Unlock()
		if p.metrics != nil {
			p.metrics.CircuitOpen.With(ctx.Route).Inc()
		}
		ctx.ResponseHeader().Set("Retry-After", itoa(retryAfter))
		ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "circuit breaker is open"})
		return nil
	}
	if st.halfOpen {
		if st.halfInFlight >= p.halfOpenMax {
			p.mu.Unlock()
			ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "circuit breaker is half open"})
			return nil
		}
		st.halfInFlight++
	}
	ctx.Vars["circuit_key"] = key
	ctx.Vars["circuit_half"] = st.halfOpen
	p.mu.Unlock()
	return nil
}

func (p *circuitBreaker) OnResponse(ctx *plugin.Context) error {
	failure := false
	if ctx.Resp != nil {
		failure = p.statusCodes[ctx.Resp.Status]
	}
	p.finish(ctx, failure)
	return nil
}

func (p *circuitBreaker) OnError(ctx *plugin.Context, err error) {
	p.finish(ctx, true)
}

// finish reports one outcome per request, even when both OnError and
// OnResponse run for the same failed request.
func (p *circuitBreaker) finish(ctx *plugin.Context, failure bool) {
	key, _ := ctx.Vars["circuit_key"].(string)
	if key == "" {
		return
	}
	if done, _ := ctx.Vars["circuit_done"].(bool); done {
		return
	}
	ctx.Vars["circuit_done"] = true
	p.report(key, failure, ctx)
}

func (p *circuitBreaker) report(key string, failure bool, ctx *plugin.Context) {
	half, _ := ctx.Vars["circuit_half"].(bool)
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.states[key]
	if st == nil {
		return
	}
	if half {
		if st.halfInFlight > 0 {
			st.halfInFlight--
		}
		if failure {
			st.halfOpen = false
			st.open = true
			st.openUntil = time.Now().Add(p.timeout)
			st.failures = 0
			return
		}
		st.successes++
		if st.successes >= p.successThreshold {
			st.halfOpen = false
			st.open = false
			st.failures = 0
			st.successes = 0
		}
		return
	}
	if failure {
		st.failures++
		if st.failures >= p.failureThreshold {
			st.open = true
			st.openUntil = time.Now().Add(p.timeout)
			st.failures = 0
			if p.metrics != nil {
				p.metrics.CircuitOpen.With(ctx.Route).Inc()
			}
		}
		return
	}
	st.failures = 0
}

func (p *circuitBreaker) key(ctx *plugin.Context) string {
	if ctx.Target != "" {
		return ctx.Route + "|" + ctx.Target
	}
	return ctx.Route + "|" + ctx.Upstream
}
