package plugins

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("idempotency", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &idempotency{
			base:     base{name: "idempotency", priority: 55},
			header:   plugin.String(raw, "header", "Idempotency-Key"),
			ttl:      plugin.Duration(raw, "ttl", 24*time.Hour),
			required: plugin.Bool(raw, "required", false),
			maxItems: plugin.Int(raw, "max_items", 10000),
			methods:  map[string]bool{},
			entries:  map[string]*idemEntry{},
		}
		if p.ttl <= 0 {
			p.ttl = 24 * time.Hour
		}
		if p.maxItems <= 0 {
			p.maxItems = 10000
		}
		for _, m := range plugin.StringSlice(raw, "methods", []string{"POST", "PUT", "PATCH"}) {
			p.methods[strings.ToUpper(m)] = true
		}
		return p, nil
	})
}

type idemEntry struct {
	status  int
	header  http.Header
	body    []byte
	pending bool
	expires time.Time
}

type idempotency struct {
	base
	header   string
	ttl      time.Duration
	required bool
	maxItems int
	methods  map[string]bool

	mu      sync.Mutex
	entries map[string]*idemEntry
}

func (p *idempotency) BuffersResponse() {}

func (p *idempotency) OnRequest(ctx *plugin.Context) error {
	if !p.methods[ctx.R.Method] {
		return nil
	}
	key := strings.TrimSpace(ctx.R.Header.Get(p.header))
	if key == "" {
		if p.required {
			ctx.AbortJSON(http.StatusBadRequest, map[string]string{"message": "missing " + p.header + " header"})
		}
		return nil
	}
	if !validIdempotencyKey(key) {
		ctx.AbortJSON(http.StatusBadRequest, map[string]string{"message": "invalid " + p.header + " header"})
		return nil
	}
	scope := p.scope(ctx, key)
	now := time.Now()
	p.mu.Lock()
	p.pruneLocked(now)
	if entry := p.entries[scope]; entry != nil {
		if entry.pending {
			p.mu.Unlock()
			ctx.ResponseHeader().Set("Retry-After", "1")
			ctx.AbortJSON(http.StatusConflict, map[string]string{"message": "a request with this idempotency key is already in progress"})
			return nil
		}
		header := entry.header.Clone()
		header.Set("X-Idempotency-Replayed", "true")
		status, body := entry.status, append([]byte(nil), entry.body...)
		p.mu.Unlock()
		ctx.Vars["idempotency_replayed"] = true
		ctx.ShortCircuit(&plugin.Response{Status: status, Header: header, Body: body})
		return nil
	}
	if len(p.entries) >= p.maxItems {
		p.mu.Unlock()
		ctx.AbortJSON(http.StatusServiceUnavailable, map[string]string{"message": "idempotency store is full"})
		return nil
	}
	entry := &idemEntry{pending: true, expires: now.Add(p.ttl)}
	p.entries[scope] = entry
	p.mu.Unlock()
	ctx.Vars["idempotency_scope"] = scope
	ctx.Vars["idempotency_entry"] = entry
	return nil
}

func (p *idempotency) OnResponse(ctx *plugin.Context) error {
	entry, _ := ctx.Vars["idempotency_entry"].(*idemEntry)
	scope, _ := ctx.Vars["idempotency_scope"].(string)
	if entry == nil || scope == "" {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries[scope] != entry {
		return nil
	}
	if ctx.Resp == nil || ctx.Resp.Status >= 500 {
		delete(p.entries, scope)
		return nil
	}
	header := ctx.Resp.Header.Clone()
	header.Del("X-Idempotency-Replayed")
	entry.status = ctx.Resp.Status
	entry.header = header
	entry.body = append([]byte(nil), ctx.Resp.Body...)
	entry.pending = false
	entry.expires = time.Now().Add(p.ttl)
	return nil
}

func (p *idempotency) OnError(ctx *plugin.Context, err error) {
	entry, _ := ctx.Vars["idempotency_entry"].(*idemEntry)
	scope, _ := ctx.Vars["idempotency_scope"].(string)
	if entry == nil || scope == "" {
		return
	}
	p.mu.Lock()
	if p.entries[scope] == entry {
		delete(p.entries, scope)
	}
	p.mu.Unlock()
}

func (p *idempotency) scope(ctx *plugin.Context, key string) string {
	subject := ""
	if ctx.Consumer != nil {
		subject = ctx.Consumer.Username
	}
	return ctx.Route + "|" + subject + "|" + ctx.R.Method + "|" + ctx.R.URL.Path + "|" + key
}

func (p *idempotency) pruneLocked(now time.Time) {
	for k, e := range p.entries {
		if !e.pending && !now.Before(e.expires) {
			delete(p.entries, k)
		}
	}
}

func validIdempotencyKey(key string) bool {
	if len(key) == 0 || len(key) > 128 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return true
}
