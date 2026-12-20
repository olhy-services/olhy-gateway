// Package metrics implements a small, dependency free Prometheus registry and
// exposition endpoint.
package metrics

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/version"
)

// Metrics is the gateway's metric set.
type Metrics struct {
	Started time.Time

	Requests          *CounterVec
	Duration          *HistogramVec
	UpstreamDuration  *HistogramVec
	InFlight          *Gauge
	UpstreamErrors    *CounterVec
	Cache             *CounterVec
	RateLimited       *CounterVec
	CircuitOpen       *CounterVec
	ConfigReloads     *Counter
	ConfigErrors      *Counter
	UpstreamTargets   *GaugeVec
	HealthyTargets    *GaugeVec
	ResponseBytes     *CounterVec
	AdminAuthFailures *Counter
}

// New creates the metric set with standard buckets.
func New() *Metrics {
	buckets := []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	return &Metrics{
		Started:           time.Now(),
		Requests:          NewCounterVec("olhy_http_requests_total", "Total HTTP requests handled.", "route", "service", "method", "status"),
		Duration:          NewHistogramVec("olhy_http_request_duration_seconds", "Request duration in seconds.", buckets, "route", "service"),
		UpstreamDuration:  NewHistogramVec("olhy_upstream_duration_seconds", "Upstream response duration in seconds.", buckets, "route", "service"),
		InFlight:          NewGauge("olhy_http_in_flight_requests", "Requests currently being served."),
		UpstreamErrors:    NewCounterVec("olhy_upstream_errors_total", "Upstream transport failures.", "route", "service", "reason"),
		Cache:             NewCounterVec("olhy_cache_events_total", "Proxy cache events.", "result"),
		RateLimited:       NewCounterVec("olhy_rate_limited_total", "Requests rejected by rate limiting.", "route"),
		CircuitOpen:       NewCounterVec("olhy_circuit_open_total", "Requests rejected by an open circuit breaker.", "route"),
		ConfigReloads:     NewCounter("olhy_config_reloads_total", "Successful configuration swaps."),
		ConfigErrors:      NewCounter("olhy_config_errors_total", "Failed configuration swaps."),
		UpstreamTargets:   NewGaugeVec("olhy_upstream_targets", "Configured targets per upstream.", "upstream"),
		HealthyTargets:    NewGaugeVec("olhy_upstream_targets_healthy", "Healthy targets per upstream.", "upstream"),
		ResponseBytes:     NewCounterVec("olhy_http_response_bytes_total", "Response body bytes written.", "route", "service"),
		AdminAuthFailures: NewCounter("olhy_admin_auth_failures_total", "Failed control-plane authentication attempts."),
	}
}

// TotalRequests sums every request counter.
func (m *Metrics) TotalRequests() uint64 { return m.Requests.Total() }

// TotalErrors sums upstream transport failures.
func (m *Metrics) TotalErrors() uint64 { return m.UpstreamErrors.Total() }

// Handler serves the Prometheus text exposition.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		var b strings.Builder
		fmt.Fprintf(&b, "# HELP olhy_gateway_build_info Build information.\n")
		fmt.Fprintf(&b, "# TYPE olhy_gateway_build_info gauge\n")
		fmt.Fprintf(&b, "olhy_gateway_build_info{version=%q,commit=%q} 1\n", version.Version, version.Commit)
		fmt.Fprintf(&b, "# HELP olhy_gateway_uptime_seconds Process uptime.\n")
		fmt.Fprintf(&b, "# TYPE olhy_gateway_uptime_seconds gauge\n")
		fmt.Fprintf(&b, "olhy_gateway_uptime_seconds %.3f\n", time.Since(m.Started).Seconds())

		m.Requests.write(&b)
		m.Duration.write(&b)
		m.UpstreamDuration.write(&b)
		m.InFlight.write(&b)
		m.UpstreamErrors.write(&b)
		m.Cache.write(&b)
		m.RateLimited.write(&b)
		m.CircuitOpen.write(&b)
		m.ConfigReloads.write(&b)
		m.ConfigErrors.write(&b)
		m.UpstreamTargets.write(&b)
		m.HealthyTargets.write(&b)
		m.ResponseBytes.write(&b)
		m.AdminAuthFailures.write(&b)
		_, _ = w.Write([]byte(b.String()))
	})
}

// Counter is a monotonic counter.
type Counter struct {
	name, help string
	bits       atomic.Uint64
}

// NewCounter creates a standalone counter.
func NewCounter(name, help string) *Counter { return &Counter{name: name, help: help} }

// Inc increments by one.
func (c *Counter) Inc() { c.bits.Add(1) }

// Add increments by n.
func (c *Counter) Add(n uint64) { c.bits.Add(n) }

// Value returns the current value.
func (c *Counter) Value() uint64 { return c.bits.Load() }

func (c *Counter) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n%s %d\n", c.name, c.help, c.name, c.name, c.bits.Load())
}

// CounterVec is a labelled counter family.
type CounterVec struct {
	name, help string
	labels     []string
	mu         sync.RWMutex
	series     map[string]*counterSeries
}

type counterSeries struct {
	values  []string
	counter *Counter
}

// NewCounterVec creates a labelled counter family.
func NewCounterVec(name, help string, labels ...string) *CounterVec {
	return &CounterVec{name: name, help: help, labels: labels, series: map[string]*counterSeries{}}
}

// With returns the counter for a label set.
func (v *CounterVec) With(values ...string) *Counter {
	if len(values) != len(v.labels) {
		panic(fmt.Sprintf("metric %s: expected %d labels, got %d", v.name, len(v.labels), len(values)))
	}
	key := strings.Join(values, "\xff")
	v.mu.RLock()
	s := v.series[key]
	v.mu.RUnlock()
	if s != nil {
		return s.counter
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if s = v.series[key]; s != nil {
		return s.counter
	}
	s = &counterSeries{values: append([]string(nil), values...), counter: &Counter{name: v.name}}
	v.series[key] = s
	return s.counter
}

// Total sums every series.
func (v *CounterVec) Total() uint64 {
	v.mu.RLock()
	defer v.mu.RUnlock()
	var total uint64
	for _, s := range v.series {
		total += s.counter.Value()
	}
	return total
}

func (v *CounterVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s counter\n", v.name, v.help, v.name)
	v.mu.RLock()
	keys := make([]string, 0, len(v.series))
	for k := range v.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := v.series[k]
		fmt.Fprintf(b, "%s%s %d\n", v.name, v.formatLabels(s.values), s.counter.Value())
	}
	v.mu.RUnlock()
}

func (v *CounterVec) formatLabels(values []string) string {
	if len(values) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, name := range v.labels {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(name)
		b.WriteString("=\"")
		b.WriteString(escape(values[i]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

// Histogram is one distribution.
type Histogram struct {
	buckets []float64
	counts  []atomic.Uint64
	sum     atomic.Uint64
	count   atomic.Uint64
}

// NewHistogram creates a histogram with sorted upper bounds.
func NewHistogram(buckets []float64) *Histogram {
	return &Histogram{buckets: buckets, counts: make([]atomic.Uint64, len(buckets))}
}

// Observe records a value.
func (h *Histogram) Observe(v float64) {
	idx := sort.SearchFloat64s(h.buckets, v)
	if idx < len(h.counts) {
		h.counts[idx].Add(1)
	}
	h.count.Add(1)
	addFloat(&h.sum, v)
}

// HistogramVec is a labelled histogram family.
type HistogramVec struct {
	name, help string
	buckets    []float64
	labels     []string
	mu         sync.RWMutex
	series     map[string]*histSeries
}

type histSeries struct {
	values []string
	h      *Histogram
}

// NewHistogramVec creates a labelled histogram family.
func NewHistogramVec(name, help string, buckets []float64, labels ...string) *HistogramVec {
	return &HistogramVec{name: name, help: help, buckets: buckets, labels: labels, series: map[string]*histSeries{}}
}

// With returns the histogram for a label set.
func (v *HistogramVec) With(values ...string) *Histogram {
	if len(values) != len(v.labels) {
		panic(fmt.Sprintf("metric %s: expected %d labels, got %d", v.name, len(v.labels), len(values)))
	}
	key := strings.Join(values, "\xff")
	v.mu.RLock()
	s := v.series[key]
	v.mu.RUnlock()
	if s != nil {
		return s.h
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if s = v.series[key]; s != nil {
		return s.h
	}
	s = &histSeries{values: append([]string(nil), values...), h: NewHistogram(v.buckets)}
	v.series[key] = s
	return s.h
}

func (v *HistogramVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s histogram\n", v.name, v.help, v.name)
	v.mu.RLock()
	keys := make([]string, 0, len(v.series))
	for k := range v.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := v.series[k]
		labels := v.formatLabels(s.values)
		cumulative := uint64(0)
		for i, upper := range v.buckets {
			cumulative += s.h.counts[i].Load()
			fmt.Fprintf(b, "%s_bucket%s %d\n", v.name, withLabel(labels, "le", strconv.FormatFloat(upper, 'g', -1, 64)), cumulative)
		}
		fmt.Fprintf(b, "%s_bucket%s %d\n", v.name, withLabel(labels, "le", "+Inf"), s.h.count.Load())
		fmt.Fprintf(b, "%s_sum%s %s\n", v.name, labels, strconv.FormatFloat(math.Float64frombits(s.h.sum.Load()), 'g', -1, 64))
		fmt.Fprintf(b, "%s_count%s %d\n", v.name, labels, s.h.count.Load())
	}
	v.mu.RUnlock()
}

func (v *HistogramVec) formatLabels(values []string) string {
	if len(values) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, name := range v.labels {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(name)
		b.WriteString("=\"")
		b.WriteString(escape(values[i]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

func withLabel(labels, name, value string) string {
	if labels == "" {
		return "{" + name + "=\"" + value + "\"}"
	}
	return labels[:len(labels)-1] + "," + name + "=\"" + value + "\"}"
}

// Gauge is an instantaneous value.
type Gauge struct {
	name, help string
	v          atomic.Int64
}

// NewGauge creates a gauge.
func NewGauge(name, help string) *Gauge { return &Gauge{name: name, help: help} }

// Inc adds one.
func (g *Gauge) Inc() { g.v.Add(1) }

// Dec subtracts one.
func (g *Gauge) Dec() { g.v.Add(-1) }

// Set stores a value.
func (g *Gauge) Set(v int64) { g.v.Store(v) }

// Add adds n.
func (g *Gauge) Add(n int64) { g.v.Add(n) }

// Value returns the current value.
func (g *Gauge) Value() int64 { return g.v.Load() }

func (g *Gauge) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n%s %d\n", g.name, g.help, g.name, g.name, g.v.Load())
}

// GaugeVec is a labelled gauge family.
type GaugeVec struct {
	name, help string
	labels     []string
	mu         sync.RWMutex
	series     map[string]*gaugeSeries
}

type gaugeSeries struct {
	values []string
	g      *Gauge
}

// NewGaugeVec creates a labelled gauge family.
func NewGaugeVec(name, help string, labels ...string) *GaugeVec {
	return &GaugeVec{name: name, help: help, labels: labels, series: map[string]*gaugeSeries{}}
}

// With returns the gauge for a label set.
func (v *GaugeVec) With(values ...string) *Gauge { return v.with(values...) }

func (v *GaugeVec) with(values ...string) *Gauge {
	if len(values) != len(v.labels) {
		panic(fmt.Sprintf("metric %s: expected %d labels, got %d", v.name, len(v.labels), len(values)))
	}
	key := strings.Join(values, "\xff")
	v.mu.RLock()
	s := v.series[key]
	v.mu.RUnlock()
	if s != nil {
		return s.g
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if s = v.series[key]; s != nil {
		return s.g
	}
	s = &gaugeSeries{values: append([]string(nil), values...), g: NewGauge(v.name, v.help)}
	v.series[key] = s
	return s.g
}

func (v *GaugeVec) write(b *strings.Builder) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n", v.name, v.help, v.name)
	v.mu.RLock()
	keys := make([]string, 0, len(v.series))
	for k := range v.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := v.series[k]
		var lb strings.Builder
		lb.WriteByte('{')
		for i, name := range v.labels {
			if i > 0 {
				lb.WriteByte(',')
			}
			lb.WriteString(name)
			lb.WriteString("=\"")
			lb.WriteString(escape(s.values[i]))
			lb.WriteByte('"')
		}
		lb.WriteByte('}')
		fmt.Fprintf(b, "%s%s %d\n", v.name, lb.String(), s.g.Value())
	}
	v.mu.RUnlock()
}

func addFloat(u *atomic.Uint64, delta float64) {
	for {
		old := u.Load()
		next := math.Float64bits(math.Float64frombits(old) + delta)
		if u.CompareAndSwap(old, next) {
			return
		}
	}
}

func escape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return s
}
