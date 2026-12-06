package plugins

import (
	"net/http"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("concurrency-limit", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &concurrencyLimit{
			base:  base{name: "concurrency-limit", priority: 42},
			limit: plugin.Int(raw, "limit", 100),
			wait:  plugin.Duration(raw, "wait", 0),
		}
		if p.limit <= 0 {
			return nil, errConfig("concurrency-limit", "limit must be greater than zero")
		}
		p.sem = make(chan struct{}, p.limit)
		return p, nil
	})
}

// concurrencyLimit caps concurrent requests for a route. It is a fast
// admission control mechanism that protects slow upstreams.
type concurrencyLimit struct {
	base
	limit int
	wait  time.Duration
	sem   chan struct{}
}

const concurrencyVarsKey = "concurrency_acquired"

func (p *concurrencyLimit) OnRequest(ctx *plugin.Context) error {
	select {
	case p.sem <- struct{}{}:
		ctx.Vars[concurrencyVarsKey] = p
		return nil
	default:
	}
	if p.wait <= 0 {
		ctx.ResponseHeader().Set("Retry-After", "1")
		ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "server is at capacity"})
		return nil
	}
	timer := time.NewTimer(p.wait)
	defer timer.Stop()
	select {
	case p.sem <- struct{}{}:
		ctx.Vars[concurrencyVarsKey] = p
		return nil
	case <-timer.C:
		ctx.ResponseHeader().Set("Retry-After", "1")
		ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "server is at capacity"})
		return nil
	case <-ctx.R.Context().Done():
		ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "request cancelled"})
		return nil
	}
}

func (p *concurrencyLimit) OnResponse(ctx *plugin.Context) error {
	p.release(ctx)
	return nil
}

func (p *concurrencyLimit) OnError(ctx *plugin.Context, err error) {
	p.release(ctx)
}

func (p *concurrencyLimit) release(ctx *plugin.Context) {
	if holder, ok := ctx.Vars[concurrencyVarsKey].(*concurrencyLimit); ok && holder == p {
		delete(ctx.Vars, concurrencyVarsKey)
		<-p.sem
	}
}
