package plugins

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
	"github.com/olhy-services/olhy-gateway/internal/ratelimit"
	"github.com/olhy-services/olhy-gateway/internal/redis"
)

func init() {
	plugin.Register("rate-limit", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &rateLimit{
			base:        base{name: "rate-limit", priority: 40},
			limit:       plugin.Int(raw, "limit", 100),
			window:      plugin.Duration(raw, "window", time.Minute),
			policy:      strings.ToLower(plugin.String(raw, "policy", "local")),
			keyOn:       strings.ToLower(plugin.String(raw, "key", "")),
			header:      plugin.String(raw, "header", ""),
			namespace:   plugin.String(raw, "namespace", "default"),
			hideHeaders: plugin.Bool(raw, "hide_client_headers", false),
			failOpen:    plugin.Bool(raw, "fail_open", true),
			redisPrefix: env.RedisPrefix,
			metrics:     env.Metrics,
			logger:      env.Logger,
		}
		if p.limit <= 0 {
			return nil, errConfig("rate-limit", "limit must be greater than zero")
		}
		if p.window <= 0 {
			return nil, errConfig("rate-limit", "window must be greater than zero")
		}
		switch p.policy {
		case "local":
			p.local = ratelimit.New(p.limit, p.window)
		case "redis":
			if env.Redis == nil {
				return nil, errConfig("rate-limit", "policy redis requires redis.url")
			}
			p.redis = env.Redis
		default:
			return nil, errConfig("rate-limit", "policy must be local or redis")
		}
		if p.keyOn == "header" && p.header == "" {
			return nil, errConfig("rate-limit", "key=header requires header")
		}
		return p, nil
	})
}

type rateLimit struct {
	base
	limit       int
	window      time.Duration
	policy      string
	keyOn       string
	header      string
	namespace   string
	hideHeaders bool
	failOpen    bool
	local       *ratelimit.Bucket
	redis       *redis.Client
	redisPrefix string
	metrics     *metrics.Metrics
	logger      *slog.Logger
}

func (p *rateLimit) OnRequest(ctx *plugin.Context) error {
	key := p.key(ctx)
	allowed, remaining, reset := true, 0, p.window

	if p.local != nil {
		allowed, remaining, reset = p.local.Allow(key)
	} else if p.redis != nil {
		rkey := p.redisPrefix + ":rl:" + p.namespace + ":" + plugin.Hash(key)
		reqCtx, cancel := context.WithTimeout(ctx.R.Context(), 2*time.Second)
		defer cancel()
		n, err := p.redis.Incr(reqCtx, rkey)
		if err != nil {
			p.logWarn("redis increment failed", err)
			if p.failOpen {
				return nil
			}
			ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "rate limit backend unavailable"})
			return nil
		}
		if n == 1 {
			_, _ = p.redis.Expire(reqCtx, rkey, p.window)
		}
		allowed = n <= int64(p.limit)
		remaining = p.limit - int(n)
		if remaining < 0 {
			remaining = 0
		}
	}

	ctx.Vars["ratelimit_limit"] = p.limit
	ctx.Vars["ratelimit_remaining"] = remaining
	ctx.Vars["ratelimit_reset"] = int(reset.Seconds())

	if !p.hideHeaders {
		h := ctx.ResponseHeader()
		h.Set("X-RateLimit-Limit", strconv.Itoa(p.limit))
		h.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
		h.Set("X-RateLimit-Reset", strconv.Itoa(int(reset.Seconds())))
	}
	if !allowed {
		if p.metrics != nil {
			p.metrics.RateLimited.With(ctx.Route).Inc()
		}
		ctx.ResponseHeader().Set("Retry-After", strconv.Itoa(max(1, int(reset.Seconds()))))
		ctx.AbortJSON(http.StatusTooManyRequests, map[string]string{"message": "API rate limit exceeded"})
	}
	return nil
}

func (p *rateLimit) OnResponse(ctx *plugin.Context) error {
	if p.hideHeaders {
		return nil
	}
	h := ctx.ResponseHeader()
	if limit, ok := ctx.Vars["ratelimit_limit"].(int); ok {
		h.Set("X-RateLimit-Limit", strconv.Itoa(limit))
	}
	if remaining, ok := ctx.Vars["ratelimit_remaining"].(int); ok {
		h.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
	}
	if reset, ok := ctx.Vars["ratelimit_reset"].(int); ok {
		h.Set("X-RateLimit-Reset", strconv.Itoa(reset))
	}
	return nil
}

func (p *rateLimit) key(ctx *plugin.Context) string {
	prefix := ctx.Route + "|"
	switch p.keyOn {
	case "ip":
		return prefix + "ip:" + ctx.ClientIP()
	case "header":
		if v := ctx.R.Header.Get(p.header); v != "" {
			return prefix + "header:" + p.header + ":" + v
		}
		return prefix + "ip:" + ctx.ClientIP()
	case "consumer":
		if ctx.Consumer != nil {
			return prefix + "consumer:" + ctx.Consumer.Username
		}
		return prefix + "ip:" + ctx.ClientIP()
	default:
		if ctx.Consumer != nil {
			return prefix + "consumer:" + ctx.Consumer.Username
		}
		return prefix + "ip:" + ctx.ClientIP()
	}
}

func (p *rateLimit) logWarn(msg string, err error) {
	if p.logger != nil {
		p.logger.Warn(msg, "error", err)
	}
}
