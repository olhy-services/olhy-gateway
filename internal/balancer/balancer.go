// Package balancer implements upstream target selection and passive health
// tracking. It supports round robin, smooth weighted round robin, least
// connections, random and consistent hashing (rendezvous).
package balancer

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

// Options controls a target group.
type Options struct {
	FailOpen bool
	Passive  *config.PassiveHealth
}

// Node is a single upstream target and its live state.
type Node struct {
	URL    *url.URL
	Raw    string
	Weight int

	healthy      atomic.Bool
	active       atomic.Int64
	failures     atomic.Int32
	successes    atomic.Int32
	ejectedUntil atomic.Int64 // unix nanoseconds
	smooth       int
}

// Group is an immutable set of nodes plus mutable counters.
type Group struct {
	Name      string
	Algorithm string
	HashOn    string
	FailOpen  bool
	Passive   *config.PassiveHealth
	Nodes     []*Node

	mu      sync.Mutex
	counter uint64
}

// Request carries the inputs used by hash based algorithms.
type Request struct {
	ClientIP string
	Header   http.Header
	Path     string
}

// New builds a group from configured targets.
func New(name, algorithm, hashOn string, targets []config.Target, opts Options) (*Group, error) {
	if algorithm == "" {
		algorithm = "round_robin"
	}
	g := &Group{Name: name, Algorithm: algorithm, HashOn: hashOn, FailOpen: opts.FailOpen, Passive: opts.Passive}
	for _, t := range targets {
		u, err := url.Parse(t.URL)
		if err != nil {
			return nil, fmt.Errorf("upstream %q: invalid target %q: %w", name, t.URL, err)
		}
		if u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("upstream %q: target %q needs scheme and host", name, t.URL)
		}
		w := t.Weight
		if w <= 0 {
			w = 100
		}
		n := &Node{URL: u, Raw: t.URL, Weight: w}
		n.healthy.Store(true)
		g.Nodes = append(g.Nodes, n)
	}
	if len(g.Nodes) == 0 {
		return nil, fmt.Errorf("upstream %q has no targets", name)
	}
	return g, nil
}

// Pick selects the next target for a request. It returns nil when every target
// is unhealthy and fail_open is disabled.
func (g *Group) Pick(req Request) *Node {
	now := time.Now()
	eligible := make([]*Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if n.eligible(now) {
			eligible = append(eligible, n)
		}
	}
	if len(eligible) == 0 {
		if !g.FailOpen {
			return nil
		}
		eligible = g.Nodes
	}
	if len(eligible) == 0 {
		return nil
	}

	switch g.Algorithm {
	case "least_connections":
		return g.pickLeast(eligible)
	case "random":
		// #nosec G404 -- target selection does not require cryptographic randomness.
		return eligible[rand.IntN(len(eligible))]
	case "consistent_hash", "ip_hash":
		return g.pickHash(eligible, req)
	case "weighted_round_robin":
		return g.pickWeighted(eligible)
	default:
		idx := atomic.AddUint64(&g.counter, 1) - 1
		return eligible[idx%uint64(len(eligible))]
	}
}

func (g *Group) pickLeast(eligible []*Node) *Node {
	best := eligible[0]
	bestActive := best.active.Load()
	for _, n := range eligible[1:] {
		if a := n.active.Load(); a < bestActive {
			best, bestActive = n, a
		}
	}
	return best
}

func (g *Group) pickWeighted(eligible []*Node) *Node {
	g.mu.Lock()
	defer g.mu.Unlock()
	total := 0
	var best *Node
	for _, n := range eligible {
		n.smooth += n.Weight
		total += n.Weight
		if best == nil || n.smooth > best.smooth {
			best = n
		}
	}
	if best != nil {
		best.smooth -= total
	}
	return best
}

func (g *Group) pickHash(eligible []*Node, req Request) *Node {
	key := g.hashKey(req)
	key = joinKey(g.HashOn, key)
	var best *Node
	var bestScore uint64
	for _, n := range eligible {
		h := fnv.New64a()
		_, _ = h.Write([]byte(key))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(n.Raw))
		score := h.Sum64()
		if best == nil || score > bestScore {
			best, bestScore = n, score
		}
	}
	return best
}

func (g *Group) hashKey(req Request) string {
	switch {
	case strings.HasPrefix(g.HashOn, "header:"):
		name := strings.TrimPrefix(g.HashOn, "header:")
		if v := req.Header.Get(name); v != "" {
			return v
		}
	case strings.HasPrefix(g.HashOn, "cookie:"):
		name := strings.TrimPrefix(g.HashOn, "cookie:")
		if req.Header != nil {
			for _, line := range req.Header.Values("Cookie") {
				if i := strings.Index(line, name+"="); i >= 0 {
					rest := line[i+len(name)+1:]
					if j := strings.IndexByte(rest, ';'); j >= 0 {
						rest = rest[:j]
					}
					return rest
				}
			}
		}
	case g.HashOn == "path":
		return req.Path
	}
	if req.ClientIP != "" {
		return req.ClientIP
	}
	return req.Path
}

func joinKey(hashOn, key string) string {
	if hashOn == "" {
		return key
	}
	return hashOn + "\x00" + key
}

// Acquire marks a node as serving a request.
func (n *Node) Acquire() { n.active.Add(1) }

// Release marks a request as finished.
func (n *Node) Release() { n.active.Add(-1) }

// Report feeds passive health checks with the outcome of a request.
func (g *Group) Report(n *Node, failed bool, status int) {
	if n == nil || g.Passive == nil {
		return
	}
	failure := failed || statusIn(g.Passive.StatusCodes, status)
	if !failure {
		n.failures.Store(0)
		n.successes.Add(1)
		return
	}
	f := n.failures.Add(1)
	n.successes.Store(0)
	threshold := g.Passive.UnhealthyThreshold
	if threshold <= 0 {
		threshold = 5
	}
	if int(f) >= threshold {
		timeout := g.Passive.Timeout.D()
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		n.ejectedUntil.Store(time.Now().Add(timeout).UnixNano())
		n.failures.Store(0)
	}
}

func statusIn(list []int, status int) bool {
	if status == 0 {
		return false
	}
	if len(list) == 0 {
		return status >= 500
	}
	for _, s := range list {
		if s == status {
			return true
		}
	}
	return false
}

// SetHealthy is used by active health checks.
func (g *Group) SetHealthy(rawURL string, healthy bool) {
	for _, n := range g.Nodes {
		if n.Raw == rawURL {
			n.healthy.Store(healthy)
			if healthy {
				n.failures.Store(0)
				n.ejectedUntil.Store(0)
			}
			return
		}
	}
}

// NodeStatus is a point-in-time view used by the admin API.
type NodeStatus struct {
	URL      string `json:"url"`
	Healthy  bool   `json:"healthy"`
	Active   int64  `json:"active_connections"`
	Failures int32  `json:"consecutive_failures"`
	Ejected  bool   `json:"ejected"`
	Weight   int    `json:"weight"`
}

// Status returns the live state of every target.
func (g *Group) Status() []NodeStatus {
	now := time.Now().UnixNano()
	out := make([]NodeStatus, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, NodeStatus{
			URL:      n.Raw,
			Healthy:  n.eligibleAt(now) && n.healthy.Load(),
			Active:   n.active.Load(),
			Failures: n.failures.Load(),
			Ejected:  n.ejectedUntil.Load() > now,
			Weight:   n.Weight,
		})
	}
	return out
}

// HealthyCount returns how many targets are currently eligible.
func (g *Group) HealthyCount() int {
	now := time.Now().UnixNano()
	count := 0
	for _, n := range g.Nodes {
		if n.healthy.Load() && n.ejectedUntil.Load() <= now {
			count++
		}
	}
	return count
}

func (n *Node) eligible(now time.Time) bool {
	return n.eligibleAt(now.UnixNano()) && n.healthy.Load()
}

func (n *Node) eligibleAt(nowNano int64) bool {
	return n.ejectedUntil.Load() <= nowNano
}
