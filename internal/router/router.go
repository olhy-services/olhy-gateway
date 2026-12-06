// Package router provides the request matching engine. It matches on method,
// host (with wildcard support), path (exact, prefix or regex) and headers, and
// returns the upstream path with the matched prefix stripped when configured.
package router

import (
	"fmt"
	"net/http"
	stdpath "path"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Route is the routing subset of a configured route.
type Route struct {
	Name          string
	Hosts         []string
	Methods       []string
	Paths         []string
	Headers       map[string][]string
	StripPath     bool
	RegexPriority int
	Priority      int
}

// Request is the part of an HTTP request the matcher inspects.
type Request struct {
	Method string
	Host   string
	Path   string
	Header http.Header
}

// Match is the result of a successful route lookup.
type Match struct {
	Route       string
	Path        string // path to forward upstream, already stripped/rewritten
	MatchedPath string // the configured path pattern that matched
}

// Router is an immutable compiled routing table. It is safe for concurrent use.
type Router struct {
	routes     []compiledRoute
	headerFree bool
	cache      *matchCache
}

const (
	kindNone = iota
	kindRegex
	kindPrefix
	kindExact
)

type compiledRoute struct {
	in          Route
	hosts       []hostPattern
	methods     map[string]bool
	paths       []pathMatcher
	headers     []headerMatcher
	kind        int
	prefixLen   int
	headerCount int
	hostScore   int
}

type hostPattern struct {
	all    bool
	exact  string
	suffix string // for *.example.com, stores ".example.com"
}

type pathMatcher struct {
	kind   int
	raw    string
	prefix string
	re     *regexp.Regexp
}

type headerMatcher struct {
	name   string
	values []string
	res    []*regexp.Regexp
}

// New compiles the routes and sorts them from most to least specific.
func New(routes []Route) (*Router, error) {
	r := &Router{headerFree: true, cache: newMatchCache(4096)}
	for _, in := range routes {
		c, err := compile(in)
		if err != nil {
			return nil, err
		}
		if len(c.headers) > 0 {
			r.headerFree = false
		}
		r.routes = append(r.routes, c)
	}
	sort.SliceStable(r.routes, func(i, j int) bool {
		a, b := &r.routes[i], &r.routes[j]
		if a.in.Priority != b.in.Priority {
			return a.in.Priority > b.in.Priority
		}
		if a.kind != b.kind {
			return a.kind > b.kind
		}
		if a.headerCount != b.headerCount {
			return a.headerCount > b.headerCount
		}
		if a.hostScore != b.hostScore {
			return a.hostScore > b.hostScore
		}
		if a.prefixLen != b.prefixLen {
			return a.prefixLen > b.prefixLen
		}
		if a.in.RegexPriority != b.in.RegexPriority {
			return a.in.RegexPriority > b.in.RegexPriority
		}
		return a.in.Name < b.in.Name
	})
	if !r.headerFree {
		r.cache = nil
	}
	return r, nil
}

// Routes returns the number of compiled routes.
func (r *Router) Len() int { return len(r.routes) }

// cleanRequestPath normalizes dot-segments ('.' and '..') before route
// matching and upstream forwarding so traversal sequences cannot bypass
// prefix-scoped authentication plugins.
func cleanRequestPath(raw string) string {
	if raw == "" {
		return "/"
	}
	hasTrailingSlash := len(raw) > 1 && strings.HasSuffix(raw, "/")
	cleaned := stdpath.Clean("/" + strings.TrimPrefix(raw, "/"))
	if hasTrailingSlash && cleaned != "/" && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned
}

// Match finds the most specific route for a request.
func (r *Router) Match(req Request) (Match, bool) {
	host := normalizeHost(req.Host)
	normalizedPath := cleanRequestPath(req.Path)
	key := ""
	if r.cache != nil {
		key = req.Method + "\x00" + host + "\x00" + normalizedPath
		if m, ok := r.cache.get(key); ok {
			return m, true
		}
	}
	for i := range r.routes {
		c := &r.routes[i]
		if !c.matchHost(host) {
			continue
		}
		if len(c.methods) > 0 && !c.methods[strings.ToUpper(req.Method)] {
			continue
		}
		if !c.matchHeaders(req.Header) {
			continue
		}
		upstreamPath, pattern, ok := c.matchPath(normalizedPath)
		if !ok {
			continue
		}
		m := Match{Route: c.in.Name, Path: upstreamPath, MatchedPath: pattern}
		if r.cache != nil {
			r.cache.set(key, m)
		}
		return m, true
	}
	return Match{}, false
}

func compile(in Route) (compiledRoute, error) {
	c := compiledRoute{in: in, methods: map[string]bool{}}
	for _, m := range in.Methods {
		c.methods[strings.ToUpper(m)] = true
	}
	for _, h := range in.Hosts {
		p, err := compileHost(h)
		if err != nil {
			return c, fmt.Errorf("route %q: %w", in.Name, err)
		}
		c.hosts = append(c.hosts, p)
		if p.all {
			c.hostScore = max(c.hostScore, 1)
		} else if p.exact != "" {
			c.hostScore = max(c.hostScore, 3)
		} else {
			c.hostScore = max(c.hostScore, 2)
		}
	}
	for name, values := range in.Headers {
		if name == "" || len(values) == 0 {
			return c, fmt.Errorf("route %q: invalid header matcher", in.Name)
		}
		hm := headerMatcher{name: http.CanonicalHeaderKey(name)}
		for _, v := range values {
			if strings.HasPrefix(v, "~") {
				re, err := regexp.Compile("^(?:" + strings.TrimPrefix(v, "~") + ")")
				if err != nil {
					return c, fmt.Errorf("route %q: header %s regex: %w", in.Name, name, err)
				}
				hm.res = append(hm.res, re)
				hm.values = append(hm.values, "")
			} else {
				hm.values = append(hm.values, v)
				hm.res = append(hm.res, nil)
			}
		}
		c.headers = append(c.headers, hm)
	}
	c.headerCount = len(c.headers)
	for _, p := range in.Paths {
		pm, err := compilePath(p)
		if err != nil {
			return c, fmt.Errorf("route %q: %w", in.Name, err)
		}
		c.paths = append(c.paths, pm)
		if pm.kind > c.kind {
			c.kind = pm.kind
		}
		if pm.kind == kindPrefix && len(pm.prefix) > c.prefixLen {
			c.prefixLen = len(pm.prefix)
		}
	}
	return c, nil
}

func compileHost(h string) (hostPattern, error) {
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "*" {
		return hostPattern{all: true}, nil
	}
	if strings.HasPrefix(h, "*.") {
		base := strings.TrimPrefix(h, "*.")
		if base == "" {
			return hostPattern{}, fmt.Errorf("invalid host %q", h)
		}
		return hostPattern{suffix: "." + base}, nil
	}
	if h == "" || strings.ContainsAny(h, "/ ") {
		return hostPattern{}, fmt.Errorf("invalid host %q", h)
	}
	return hostPattern{exact: h}, nil
}

func compilePath(p string) (pathMatcher, error) {
	switch {
	case strings.HasPrefix(p, "~"):
		re, err := regexp.Compile("^(?:" + strings.TrimPrefix(p, "~") + ")")
		if err != nil {
			return pathMatcher{}, fmt.Errorf("invalid regex path %q: %w", p, err)
		}
		return pathMatcher{kind: kindRegex, raw: p, re: re}, nil
	case strings.HasPrefix(p, "="):
		return pathMatcher{kind: kindExact, raw: p, prefix: strings.TrimPrefix(p, "=")}, nil
	case strings.HasPrefix(p, "/"):
		prefix := p
		if len(prefix) > 1 {
			prefix = strings.TrimSuffix(prefix, "/")
		}
		return pathMatcher{kind: kindPrefix, raw: p, prefix: prefix}, nil
	default:
		return pathMatcher{}, fmt.Errorf("path %q must start with /, = or ~", p)
	}
}

func (c *compiledRoute) matchHost(host string) bool {
	if len(c.hosts) == 0 {
		return true
	}
	for _, p := range c.hosts {
		if p.all {
			return true
		}
		if p.exact != "" && p.exact == host {
			return true
		}
		if p.suffix != "" && strings.HasSuffix(host, p.suffix) && len(host) > len(p.suffix) {
			return true
		}
	}
	return false
}

func (c *compiledRoute) matchHeaders(h http.Header) bool {
	for _, m := range c.headers {
		vals := h.Values(m.name)
		if len(vals) == 0 {
			return false
		}
		matched := false
		for i := range m.values {
			if m.res[i] != nil {
				for _, v := range vals {
					if m.res[i].MatchString(v) {
						matched = true
						break
					}
				}
			} else {
				for _, v := range vals {
					if v == m.values[i] {
						matched = true
						break
					}
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (c *compiledRoute) matchPath(path string) (string, string, bool) {
	if len(c.paths) == 0 {
		return path, "", true
	}
	for _, p := range c.paths {
		switch p.kind {
		case kindExact:
			if path == p.prefix {
				if c.in.StripPath {
					return "/", p.raw, true
				}
				return path, p.raw, true
			}
		case kindPrefix:
			if p.prefix == "/" || path == p.prefix || strings.HasPrefix(path, p.prefix+"/") {
				if !c.in.StripPath || p.prefix == "/" {
					return path, p.raw, true
				}
				rest := path[len(p.prefix):]
				if rest == "" {
					rest = "/"
				} else if rest[0] != '/' {
					rest = "/" + rest
				}
				return rest, p.raw, true
			}
		case kindRegex:
			loc := p.re.FindStringIndex(path)
			if loc == nil {
				continue
			}
			if !c.in.StripPath {
				return path, p.raw, true
			}
			rest := path[loc[1]:]
			if rest == "" {
				rest = "/"
			} else if rest[0] != '/' {
				rest = "/" + rest
			}
			return rest, p.raw, true
		}
	}
	return "", "", false
}

func normalizeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "[") {
		if i := strings.Index(h, "]"); i > 0 {
			return h[1:i]
		}
	}
	if i := strings.LastIndex(h, ":"); i > 0 && strings.Count(h, ":") == 1 {
		port := h[i+1:]
		digits := port != ""
		for _, r := range port {
			if r < '0' || r > '9' {
				digits = false
				break
			}
		}
		if digits {
			return h[:i]
		}
	}
	return h
}

type matchCache struct {
	mu    sync.RWMutex
	max   int
	items map[string]Match
}

func newMatchCache(max int) *matchCache {
	return &matchCache{max: max, items: make(map[string]Match, max)}
}

func (c *matchCache) get(key string) (Match, bool) {
	c.mu.RLock()
	m, ok := c.items[key]
	c.mu.RUnlock()
	return m, ok
}

func (c *matchCache) set(key string, m Match) {
	c.mu.Lock()
	if len(c.items) >= c.max {
		c.items = make(map[string]Match, c.max)
	}
	c.items[key] = m
	c.mu.Unlock()
}
