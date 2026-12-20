package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/cache"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
	"github.com/olhy-services/olhy-gateway/internal/redis"
)

func init() {
	plugin.Register("cache", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &cachePlugin{
			base:         base{name: "cache", priority: 60},
			ttl:          plugin.Duration(raw, "ttl", time.Minute),
			strategy:     strings.ToLower(plugin.String(raw, "strategy", "memory")),
			vary:         plugin.StringSlice(raw, "vary_headers", nil),
			methods:      map[string]bool{},
			statusCodes:  map[int]bool{},
			cacheControl: plugin.Bool(raw, "cache_control", false),
			cacheAuth:    plugin.Bool(raw, "cache_authorized", false),
			cacheCookies: plugin.Bool(raw, "cache_cookies", false),
			maxBody:      plugin.Int(raw, "max_body", 2<<20),
			namespace:    plugin.String(raw, "namespace", "default"),
			redisPrefix:  env.RedisPrefix,
			metrics:      env.Metrics,
		}
		if p.ttl <= 0 {
			p.ttl = time.Minute
		}
		for _, m := range plugin.StringSlice(raw, "methods", []string{"GET", "HEAD"}) {
			p.methods[strings.ToUpper(m)] = true
		}
		for _, s := range plugin.IntSlice(raw, "status_codes", []int{200}) {
			p.statusCodes[s] = true
		}
		switch p.strategy {
		case "memory":
			p.memory = cache.NewMemory(plugin.Int(raw, "max_items", 10000))
		case "redis":
			if env.Redis == nil {
				return nil, errConfig("cache", "strategy redis requires redis.url")
			}
			p.redis = env.Redis
		default:
			return nil, errConfig("cache", "strategy must be memory or redis")
		}
		return p, nil
	})
}

type cachePlugin struct {
	base
	ttl          time.Duration
	strategy     string
	vary         []string
	methods      map[string]bool
	statusCodes  map[int]bool
	cacheControl bool
	cacheAuth    bool
	cacheCookies bool
	maxBody      int
	namespace    string
	memory       *cache.Memory
	redis        *redis.Client
	redisPrefix  string
	metrics      *metrics.Metrics
}

type cacheRecord struct {
	Status int         `json:"status"`
	Header http.Header `json:"header"`
	Body   []byte      `json:"body"`
}

// BuffersResponse tells the proxy to buffer the body before caching it.
func (p *cachePlugin) BuffersResponse() {}

func (p *cachePlugin) OnRequest(ctx *plugin.Context) error {
	if !p.methods[ctx.R.Method] {
		return nil
	}
	if !p.cacheAuth && (ctx.Consumer != nil || ctx.R.Header.Get("Authorization") != "" || ctx.R.Header.Get("Cookie") != "" || ctx.R.Header.Get("X-API-Key") != "") {
		ctx.Vars["cache_status"] = "bypass"
		return nil
	}
	key := p.key(ctx)
	ctx.Vars["cache_key"] = key

	data, ok := p.load(ctx.R, key)
	if !ok {
		ctx.Vars["cache_status"] = "miss"
		return nil
	}
	var rec cacheRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		ctx.Vars["cache_status"] = "miss"
		return nil
	}
	header := rec.Header.Clone()
	if header == nil {
		header = make(http.Header)
	}
	header.Set("X-Cache-Status", "hit")
	ctx.Vars["cache_status"] = "hit"
	ctx.Vars["cache_hit"] = true
	if p.metrics != nil {
		p.metrics.Cache.With("hit").Inc()
	}
	ctx.ShortCircuit(&plugin.Response{Status: rec.Status, Header: header, Body: rec.Body})
	return nil
}

func (p *cachePlugin) OnResponse(ctx *plugin.Context) error {
	if ctx.Resp == nil || ctx.Resp.Streaming {
		return nil
	}
	status, _ := ctx.Vars["cache_status"].(string)
	if hit, _ := ctx.Vars["cache_hit"].(bool); hit {
		return nil
	}
	key, _ := ctx.Vars["cache_key"].(string)
	if key == "" || status == "bypass" {
		return nil
	}
	if !p.statusCodes[ctx.Resp.Status] {
		ctx.Resp.Header.Set("X-Cache-Status", "bypass")
		return nil
	}
	if len(ctx.Resp.Body) > p.maxBody {
		ctx.Resp.Header.Set("X-Cache-Status", "bypass")
		return nil
	}
	if !p.cacheCookies && ctx.Resp.Header.Get("Set-Cookie") != "" {
		ctx.Resp.Header.Set("X-Cache-Status", "bypass")
		return nil
	}
	if p.cacheControl {
		cc := strings.ToLower(ctx.Resp.Header.Get("Cache-Control"))
		if strings.Contains(cc, "no-store") || strings.Contains(cc, "private") {
			ctx.Resp.Header.Set("X-Cache-Status", "bypass")
			return nil
		}
	}

	rec := cacheRecord{Status: ctx.Resp.Status, Header: ctx.Resp.Header.Clone(), Body: append([]byte(nil), ctx.Resp.Body...)}
	if rec.Header != nil {
		rec.Header.Del("X-Cache-Status")
	}
	data, err := json.Marshal(rec)
	if err == nil {
		p.store(ctx.R, key, data)
	}
	ctx.Resp.Header.Set("X-Cache-Status", "miss")
	if p.metrics != nil {
		p.metrics.Cache.With("miss").Inc()
	}
	return nil
}

func (p *cachePlugin) key(ctx *plugin.Context) string {
	var b strings.Builder
	b.WriteString(p.namespace)
	b.WriteByte('|')
	if ctx.Consumer != nil {
		b.WriteString("consumer:")
		b.WriteString(ctx.Consumer.Username)
		b.WriteByte('|')
	}
	// Even when no auth plugin resolved a consumer, credentials and cookies
	// must never share a cache entry with another caller's identity.
	for _, header := range []string{"Authorization", "Cookie", "X-API-Key"} {
		for _, value := range ctx.R.Header.Values(header) {
			b.WriteString(strings.ToLower(header))
			b.WriteByte('=')
			b.WriteString(plugin.Hash(value))
			b.WriteByte('|')
		}
	}
	b.WriteString(ctx.R.Method)
	b.WriteByte('|')
	b.WriteString(ctx.R.Host)
	b.WriteString(ctx.R.URL.EscapedPath())
	b.WriteByte('?')
	b.WriteString(ctx.R.URL.RawQuery)
	for _, name := range p.vary {
		b.WriteByte('|')
		b.WriteString(strings.ToLower(name))
		b.WriteByte('=')
		for _, v := range ctx.R.Header.Values(name) {
			b.WriteString(v)
			b.WriteByte(',')
		}
	}
	return p.redisPrefix + ":cache:" + plugin.Hash(b.String())
}

func (p *cachePlugin) load(r *http.Request, key string) ([]byte, bool) {
	if p.memory != nil {
		return p.memory.Get(key)
	}
	if p.redis != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		data, ok, err := p.redis.Get(ctx, key)
		if err != nil {
			return nil, false
		}
		return data, ok
	}
	return nil, false
}

func (p *cachePlugin) store(r *http.Request, key string, data []byte) {
	if p.memory != nil {
		p.memory.Set(key, data, p.ttl)
		return
	}
	if p.redis != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		_ = p.redis.Set(ctx, key, data, p.ttl)
	}
}
