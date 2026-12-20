// Package plugin defines the plugin contract, the request/response context and
// the global plugin registry.
package plugin

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/redis"
)

// Response is a buffered upstream response that plugins may mutate.
type Response struct {
	Status    int
	Header    http.Header
	Body      []byte
	Streaming bool
}

// Clone deep copies a response.
func (r *Response) Clone() *Response {
	if r == nil {
		return nil
	}
	return &Response{
		Status:    r.Status,
		Header:    r.Header.Clone(),
		Body:      append([]byte(nil), r.Body...),
		Streaming: r.Streaming,
	}
}

// Context is shared by every plugin for one request.
type Context struct {
	W  http.ResponseWriter
	R  *http.Request
	ID string

	Route    string
	Service  string
	Upstream string
	Target   string
	Client   string

	Consumer *config.Consumer
	Resp     *Response
	Vars     map[string]any
	Start    time.Time
	TraceID  string
	SpanID   string
	Err      error

	aborted bool
}

// NewContext builds a plugin context.
func NewContext(w http.ResponseWriter, r *http.Request, route, service, upstream, target, clientIP string) *Context {
	return &Context{
		W:        w,
		R:        r,
		Route:    route,
		Service:  service,
		Upstream: upstream,
		Target:   target,
		Client:   clientIP,
		Vars:     map[string]any{},
		Start:    time.Now(),
	}
}

// ClientIP returns the resolved caller address.
func (c *Context) ClientIP() string {
	if c.Client != "" {
		return c.Client
	}
	host, _, err := net.SplitHostPort(c.R.RemoteAddr)
	if err != nil {
		return c.R.RemoteAddr
	}
	return host
}

// Abort short-circuits the request with a fixed response. Headers already set
// on the context are preserved so plugins can add challenges before aborting.
func (c *Context) Abort(status int, contentType string, body []byte) {
	h := make(http.Header)
	if c.Resp != nil && c.Resp.Header != nil {
		h = c.Resp.Header.Clone()
	}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	c.Resp = &Response{Status: status, Header: h, Body: body}
	c.aborted = true
}

// AbortJSON short-circuits with a JSON body.
func (c *Context) AbortJSON(status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		c.Abort(status, "text/plain; charset=utf-8", []byte(`{"error":"internal"}`))
		return
	}
	c.Abort(status, "application/json; charset=utf-8", b)
}

// Aborted reports whether a plugin already produced the response.
func (c *Context) Aborted() bool { return c.aborted }

// SetResponse replaces the response.
func (c *Context) SetResponse(resp *Response) { c.Resp = resp }

// ShortCircuit replaces the response and stops the pipeline.
func (c *Context) ShortCircuit(resp *Response) {
	c.Resp = resp
	c.aborted = true
}

// Header returns the response header, creating it if needed.
func (c *Context) ResponseHeader() http.Header {
	if c.Resp == nil {
		c.Resp = &Response{Header: make(http.Header)}
	}
	if c.Resp.Header == nil {
		c.Resp.Header = make(http.Header)
	}
	return c.Resp.Header
}

// Instance is a configured plugin.
type Instance interface {
	Name() string
	Priority() int
}

// RequestHook runs before the request is forwarded.
type RequestHook interface {
	OnRequest(*Context) error
}

// ResponseHook runs after the upstream response is received and before it is
// written to the client.
type ResponseHook interface {
	OnResponse(*Context) error
}

// ErrorHook runs when the upstream fails.
type ErrorHook interface {
	OnError(*Context, error)
}

// BufferedResponse marks a ResponseHook that must inspect the complete body.
// The proxy buffers the upstream response before calling those hooks.
type BufferedResponse interface {
	BuffersResponse()
}

// Env is shared by plugin factories during a configuration build.
type Env struct {
	Redis          *redis.Client
	RedisPrefix    string
	Metrics        *metrics.Metrics
	Logger         *slog.Logger
	Consumers      *Consumers
	Config         *config.Config
	TrustedProxies []*net.IPNet
	Revocations    *RevocationStore
}

// Factory builds a plugin from raw configuration.
type Factory func(raw map[string]any, env *Env) (Instance, error)

var (
	registryMu sync.RWMutex
	factories  = map[string]Factory{}
)

// Register adds a plugin implementation. It is called from init functions.
func Register(name string, f Factory) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		panic("plugin: empty name")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := factories[name]; exists {
		panic("plugin: duplicate registration " + name)
	}
	factories[name] = f
}

// Build instantiates a plugin by name.
func Build(name string, raw map[string]any, env *Env) (Instance, error) {
	registryMu.RLock()
	f, ok := factories[strings.ToLower(name)]
	registryMu.RUnlock()
	if !ok {
		return nil, &UnknownPluginError{Name: name}
	}
	inst, err := f(raw, env)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, &UnknownPluginError{Name: name}
	}
	return inst, nil
}

// Available returns the registered plugin names.
func Available() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// UnknownPluginError reports a plugin name without implementation.
type UnknownPluginError struct{ Name string }

func (e *UnknownPluginError) Error() string { return "unknown plugin " + e.Name }

// Chain is an ordered list of plugin instances.
type Chain struct {
	items []Instance
}

// NewChain sorts instances by priority (ascending) and name.
func NewChain(items []Instance) *Chain {
	out := make([]Instance, len(items))
	copy(out, items)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority() != out[j].Priority() {
			return out[i].Priority() < out[j].Priority()
		}
		return out[i].Name() < out[j].Name()
	})
	return &Chain{items: out}
}

// Len returns the number of plugins.
func (c *Chain) Len() int {
	if c == nil {
		return 0
	}
	return len(c.items)
}

// Names returns the plugin names in execution order.
func (c *Chain) Names() []string {
	if c == nil {
		return nil
	}
	out := make([]string, 0, len(c.items))
	for _, item := range c.items {
		out = append(out, item.Name())
	}
	return out
}

// OnRequest executes request hooks in order.
func (c *Chain) OnRequest(ctx *Context) error {
	if c == nil {
		return nil
	}
	for _, item := range c.items {
		if ctx.Aborted() {
			return nil
		}
		if h, ok := item.(RequestHook); ok {
			if err := h.OnRequest(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// BuffersResponse reports whether any plugin needs the full response body.
func (c *Chain) BuffersResponse() bool {
	if c == nil {
		return false
	}
	for _, item := range c.items {
		if _, ok := item.(BufferedResponse); ok {
			return true
		}
	}
	return false
}

// OnResponse executes response hooks in order.
func (c *Chain) OnResponse(ctx *Context) error {
	if c == nil {
		return nil
	}
	var firstErr error
	for _, item := range c.items {
		if h, ok := item.(ResponseHook); ok {
			if err := h.OnResponse(ctx); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// OnError executes error hooks.
func (c *Chain) OnError(ctx *Context, err error) {
	if c == nil {
		return
	}
	for _, item := range c.items {
		if h, ok := item.(ErrorHook); ok {
			h.OnError(ctx, err)
		}
	}
}
