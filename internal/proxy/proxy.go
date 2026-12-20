// Package proxy implements the data plane HTTP handler.
package proxy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	stdpath "path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/balancer"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
	"github.com/olhy-services/olhy-gateway/internal/router"
	rt "github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

// Proxy is the gateway request handler.
type Proxy struct {
	Runtime   *rt.Manager
	Metrics   *metrics.Metrics
	Telemetry *telemetry.Store
	Logger    *slog.Logger
	Version   string
	inFlight  atomic.Int64
}

// New creates a proxy handler.
func New(manager *rt.Manager, m *metrics.Metrics, tel *telemetry.Store, log *slog.Logger, version string) *Proxy {
	if log == nil {
		log = slog.Default()
	}
	return &Proxy{Runtime: manager, Metrics: m, Telemetry: tel, Logger: log, Version: version}
}

// ServeHTTP implements http.Handler.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	snap := p.Runtime.Acquire()
	if snap == nil {
		writeError(w, nil, http.StatusServiceUnavailable, "gateway is starting")
		return
	}
	defer snap.Release()

	rec := &recorder{ResponseWriter: w, status: http.StatusOK}
	start := time.Now()

	if p.Metrics != nil {
		p.Metrics.InFlight.Inc()
		defer p.Metrics.InFlight.Dec()
	}
	limit := snap.Config.Gateway.MaxInFlight
	if limit > 0 {
		current := p.inFlight.Add(1)
		defer p.inFlight.Add(-1)
		if current > int64(limit) {
			p.reject(snap, rec, r, start, http.StatusServiceUnavailable, "gateway is at capacity")
			return
		}
	}

	clientIP := resolveClientIP(r, snap.TrustedProxies)
	match, ok := snap.Router.Match(router.Request{
		Method: r.Method,
		Host:   r.Host,
		Path:   r.URL.Path,
		Header: r.Header,
	})
	if !ok {
		p.reject(snap, rec, r, start, http.StatusNotFound, "no route matched")
		return
	}
	route := snap.Routes[match.Route]
	if route == nil {
		p.reject(snap, rec, r, start, http.StatusNotFound, "no route matched")
		return
	}

	// Strip client-supplied consumer identity headers before auth plugins run so
	// unauthenticated routes never forward spoofed consumer headers upstream.
	r.Header.Del("X-Consumer-Username")
	r.Header.Del("X-Consumer-Custom-Id")
	r.Header.Del("X-Consumer-Id")

	ctx := plugin.NewContext(rec, r, route.Config.Name, route.Service.Config.Name, route.Service.Upstream, "", clientIP)
	ctx.Start = start

	// Request hooks.
	if err := route.Chain.OnRequest(ctx); err != nil {
		p.pluginFailure(snap, ctx, rec, err, start)
		return
	}
	// An aborted request must not run consumer-scoped plugins: the consumer
	// chain is only legitimate after route authentication succeeded.
	if ctx.Aborted() {
		p.finishPluginResponse(snap, ctx, route, nil, rec, start)
		return
	}
	var consumerChain *plugin.Chain
	if ctx.Consumer != nil {
		consumerChain = snap.ConsumerChains[ctx.Consumer.Username]
		if consumerChain != nil {
			if err := consumerChain.OnRequest(ctx); err != nil {
				p.pluginFailure(snap, ctx, rec, err, start)
				return
			}
		}
	}
	if ctx.Aborted() {
		p.finishPluginResponse(snap, ctx, route, consumerChain, rec, start)
		return
	}

	// Request body is buffered once so retries and signing plugins work.
	body, err := readRequestBody(r, snap.Config.Gateway.MaxRequestBytes)
	if err != nil {
		p.reject(snap, rec, r, start, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}

	service := route.Service
	req := balancer.Request{ClientIP: clientIP, Header: r.Header, Path: r.URL.Path}
	retries := service.Retries
	if retries < 0 {
		retries = 0
	}
	if !retryableMethod(r.Method) {
		retries = 0
	}
	attempts := retries + 1

	bufferResponse := route.Chain.BuffersResponse() || (consumerChain != nil && consumerChain.BuffersResponse())
	upgrade := isUpgrade(r)

	var (
		resp    *http.Response
		node    *balancer.Node
		lastErr error
		held    *balancer.Node
		attempt int
	)
	for attempt = 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-r.Context().Done():
				p.reject(snap, rec, r, start, http.StatusBadGateway, "client cancelled")
				return
			case <-time.After(time.Duration(attempt) * 25 * time.Millisecond):
			}
			if held != nil {
				held.Release()
				held = nil
			}
		}
		node = service.Group.Pick(req)
		if node == nil {
			p.reject(snap, rec, r, start, http.StatusServiceUnavailable, "no healthy upstream target")
			return
		}
		node.Acquire()
		held = node
		ctx.Target = node.Raw

		outReq, buildErr := p.outgoingRequest(r, snap, route, service, match.Path, node, body, clientIP)
		if buildErr != nil {
			lastErr = buildErr
			break
		}
		resp, lastErr = service.Transport.RoundTrip(outReq)
		if lastErr == nil {
			if attempt+1 < attempts && retryStatus(resp.StatusCode) {
				service.Group.Report(node, true, resp.StatusCode)
				drainAndClose(resp.Body)
				held.Release()
				held = nil
				continue
			}
			break
		}
		service.Group.Report(node, true, 0)
		if p.Metrics != nil {
			p.Metrics.UpstreamErrors.With(route.Config.Name, service.Config.Name, "transport").Inc()
		}
		held.Release()
		held = nil
	}
	if lastErr != nil || resp == nil {
		if held != nil {
			held.Release()
		}
		p.upstreamFailure(snap, ctx, route, consumerChain, rec, lastErr, start)
		return
	}
	if held != nil {
		defer held.Release()
	}
	if p.Metrics != nil {
		p.Metrics.HealthyTargets.With(service.Group.Name).Set(int64(service.Group.HealthyCount()))
	}

	if upgrade && resp.StatusCode == http.StatusSwitchingProtocols {
		p.finishUpgrade(snap, ctx, route, consumerChain, rec, resp, start, held)
		return
	}

	header := resp.Header.Clone()
	removeHopByHop(header)
	streaming := !bufferResponse
	ctx.Resp = &plugin.Response{Status: resp.StatusCode, Header: header, Streaming: streaming}

	if streaming {
		if err := route.Chain.OnResponse(ctx); err != nil {
			_ = resp.Body.Close()
			p.pluginFailure(snap, ctx, rec, err, start)
			return
		}
		if consumerChain != nil {
			if err := consumerChain.OnResponse(ctx); err != nil {
				_ = resp.Body.Close()
				p.pluginFailure(snap, ctx, rec, err, start)
				return
			}
		}
		defer resp.Body.Close()
		service.Group.Report(node, false, resp.StatusCode)
		p.writeStreaming(snap, ctx, rec, resp, start, route)
		return
	}

	maxBuffer := snap.Config.Gateway.MaxBodyBytes
	if maxBuffer <= 0 {
		maxBuffer = 10 << 20
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBuffer+1))
	_ = resp.Body.Close()
	if readErr != nil {
		service.Group.Report(node, true, resp.StatusCode)
		p.upstreamFailure(snap, ctx, route, consumerChain, rec, readErr, start)
		return
	}
	if int64(len(data)) > maxBuffer {
		service.Group.Report(node, false, resp.StatusCode)
		p.reject(snap, rec, r, start, http.StatusBadGateway, "upstream response is too large for the configured plugins")
		return
	}
	ctx.Resp.Body = data
	ctx.Resp.Streaming = false
	service.Group.Report(node, false, resp.StatusCode)

	if err := route.Chain.OnResponse(ctx); err != nil {
		p.pluginFailure(snap, ctx, rec, err, start)
		return
	}
	if consumerChain != nil {
		if err := consumerChain.OnResponse(ctx); err != nil {
			p.pluginFailure(snap, ctx, rec, err, start)
			return
		}
	}
	p.writeBuffered(snap, ctx, rec, r, start, route)
}

func (p *Proxy) outgoingRequest(r *http.Request, snap *rt.Snapshot, route *rt.Route, service *rt.Service, path string, node *balancer.Node, body []byte, clientIP string) (*http.Request, error) {
	u := &url.URL{
		Scheme:   node.URL.Scheme,
		Host:     node.URL.Host,
		Path:     joinPath(node.URL.Path, service.BasePath, path),
		RawQuery: joinQuery(node.URL.RawQuery, r.URL.RawQuery),
	}
	out := r.Clone(r.Context())
	out.URL = u
	out.RequestURI = ""
	out.Host = node.URL.Host
	if route.PreserveHost {
		out.Host = r.Host
	}
	out.Body = io.NopCloser(bytes.NewReader(body))
	out.ContentLength = int64(len(body))
	out.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	out.Header = r.Header.Clone()
	out.Header.Del("Content-Length")
	if !isUpgrade(r) {
		removeHopByHop(out.Header)
	}
	setForwardedHeaders(out, r, node, clientIP)
	return out, nil
}

func (p *Proxy) writeStreaming(snap *rt.Snapshot, ctx *plugin.Context, rec *recorder, resp *http.Response, start time.Time, route *rt.Route) {
	p.applyResponseHeaders(snap, ctx, rec)
	copyHeaders(rec.Header(), ctx.Resp.Header)
	status := ctx.Resp.Status
	rec.WriteHeader(status)
	p.flush(rec)
	if resp.Body != nil {
		_, _ = io.Copy(rec, resp.Body)
	}
	p.observe(snap, ctx, rec, route, start, status, "")
}

func (p *Proxy) writeBuffered(snap *rt.Snapshot, ctx *plugin.Context, rec *recorder, r *http.Request, start time.Time, route *rt.Route) {
	status := ctx.Resp.Status
	body := ctx.Resp.Body
	if status == http.StatusNoContent || status == http.StatusNotModified {
		body = nil
		ctx.Resp.Header.Del("Content-Length")
	} else {
		ctx.Resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	ctx.Resp.Header.Del("Transfer-Encoding")
	p.applyResponseHeaders(snap, ctx, rec)
	copyHeaders(rec.Header(), ctx.Resp.Header)
	rec.WriteHeader(status)
	if r.Method != http.MethodHead && len(body) > 0 {
		_, _ = rec.Write(body)
	}
	p.observe(snap, ctx, rec, route, start, status, "")
}

func (p *Proxy) finishPluginResponse(snap *rt.Snapshot, ctx *plugin.Context, route *rt.Route, consumerChain *plugin.Chain, rec *recorder, start time.Time) {
	if ctx.Resp == nil {
		ctx.Resp = &plugin.Response{Status: http.StatusInternalServerError, Header: make(http.Header), Body: []byte(`{"message":"plugin aborted without a response"}`)}
	}
	if err := route.Chain.OnResponse(ctx); err != nil {
		p.Logger.Error("plugin response hook failed", "route", ctx.Route, "error", err)
	}
	if consumerChain != nil {
		if err := consumerChain.OnResponse(ctx); err != nil {
			p.Logger.Error("consumer plugin response hook failed", "route", ctx.Route, "error", err)
		}
	}
	status := ctx.Resp.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status == http.StatusNoContent || status == http.StatusNotModified {
		ctx.Resp.Body = nil
		ctx.Resp.Header.Del("Content-Length")
	} else {
		ctx.Resp.Header.Set("Content-Length", strconv.Itoa(len(ctx.Resp.Body)))
	}
	ctx.Resp.Header.Del("Transfer-Encoding")
	p.applyResponseHeaders(snap, ctx, rec)
	copyHeaders(rec.Header(), ctx.Resp.Header)
	rec.WriteHeader(status)
	if ctx.R.Method != http.MethodHead && len(ctx.Resp.Body) > 0 {
		_, _ = rec.Write(ctx.Resp.Body)
	}
	p.observe(snap, ctx, rec, route, start, status, "")
}

func (p *Proxy) finishUpgrade(snap *rt.Snapshot, ctx *plugin.Context, route *rt.Route, consumerChain *plugin.Chain, rec *recorder, resp *http.Response, start time.Time, node *balancer.Node) {
	header := resp.Header.Clone()
	ctx.Resp = &plugin.Response{Status: resp.StatusCode, Header: header, Streaming: true}
	if err := route.Chain.OnResponse(ctx); err != nil {
		_ = resp.Body.Close()
		p.pluginFailure(snap, ctx, rec, err, start)
		return
	}
	if consumerChain != nil {
		_ = consumerChain.OnResponse(ctx)
	}
	hj, ok := rec.ResponseWriter.(http.Hijacker)
	if !ok {
		_ = resp.Body.Close()
		p.reject(snap, rec, ctx.R, start, http.StatusBadGateway, "websocket is not supported by this listener")
		return
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		_ = resp.Body.Close()
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Time{})
	rw, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		_ = resp.Body.Close()
		return
	}
	defer rw.Close()

	if _, err := conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\n")); err != nil {
		return
	}
	if err := header.Write(conn); err != nil {
		return
	}
	if _, err := conn.Write([]byte("\r\n")); err != nil {
		return
	}
	p.observe(snap, ctx, rec, route, start, resp.StatusCode, "")

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(rw, brw)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, rw)
		done <- struct{}{}
	}()
	<-done
}

func (p *Proxy) applyResponseHeaders(snap *rt.Snapshot, ctx *plugin.Context, rec *recorder) {
	if snap.Config.Gateway.ServerHeader != "" {
		ctx.Resp.Header.Set("Server", snap.Config.Gateway.ServerHeader)
	}
	if ctx.ID != "" && snap.Config.Gateway.RequestIDHeader != "" {
		ctx.Resp.Header.Set(snap.Config.Gateway.RequestIDHeader, ctx.ID)
	}
	if ctx.TraceID != "" {
		ctx.Resp.Header.Set("X-Trace-Id", ctx.TraceID)
	}
}

func (p *Proxy) pluginFailure(snap *rt.Snapshot, ctx *plugin.Context, rec *recorder, err error, start time.Time) {
	if p.Metrics != nil {
		p.Metrics.UpstreamErrors.With(ctx.Route, ctx.Service, "plugin").Inc()
	}
	p.Logger.Error("plugin failed", "route", ctx.Route, "error", err)
	ctx.Err = err
	if ctx.Resp == nil || ctx.Resp.Status < 400 {
		ctx.Resp = &plugin.Response{
			Status: http.StatusInternalServerError,
			Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}},
			Body:   jsonBody("plugin failed to process the request"),
		}
	}
	route := snap.Routes[ctx.Route]
	if route != nil {
		route.Chain.OnError(ctx, err)
	}
	p.finishPluginResponse(snap, ctx, routeOrDefault(route, ctx), nil, rec, start)
}

func routeOrDefault(route *rt.Route, ctx *plugin.Context) *rt.Route {
	if route != nil {
		return route
	}
	return &rt.Route{Config: config.Route{Name: ctx.Route}, Service: &rt.Service{Config: &config.Service{Name: ctx.Service}}}
}

func (p *Proxy) upstreamFailure(snap *rt.Snapshot, ctx *plugin.Context, route *rt.Route, consumerChain *plugin.Chain, rec *recorder, err error, start time.Time) {
	ctx.Err = err
	if p.Metrics != nil {
		p.Metrics.UpstreamErrors.With(ctx.Route, ctx.Service, "transport").Inc()
	}
	route.Chain.OnError(ctx, err)
	if consumerChain != nil {
		consumerChain.OnError(ctx, err)
	}
	if ctx.Resp == nil {
		ctx.Resp = &plugin.Response{
			Status: http.StatusBadGateway,
			Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}},
			Body:   jsonBody("upstream request failed"),
		}
	}
	p.finishPluginResponse(snap, ctx, route, consumerChain, rec, start)
}

func (p *Proxy) reject(snap *rt.Snapshot, rec *recorder, r *http.Request, start time.Time, status int, message string) {
	h := make(http.Header)
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(jsonBody(message))))
	if snap != nil && snap.Config.Gateway.ServerHeader != "" {
		h.Set("Server", snap.Config.Gateway.ServerHeader)
	}
	if snap != nil && r != nil {
		if id := r.Header.Get(snap.Config.Gateway.RequestIDHeader); id != "" {
			h.Set(snap.Config.Gateway.RequestIDHeader, id)
		}
	}
	copyHeaders(rec.Header(), h)
	rec.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_, _ = rec.Write(jsonBody(message))
	}
	ctx := plugin.NewContext(rec, r, "", "", "", "", "")
	p.observe(snap, ctx, rec, nil, start, status, message)
}

func (p *Proxy) observe(snap *rt.Snapshot, ctx *plugin.Context, rec *recorder, route *rt.Route, start time.Time, status int, message string) {
	duration := time.Since(start)
	if p.Metrics != nil {
		routeName, serviceName := ctx.Route, ctx.Service
		if routeName == "" {
			routeName = "unmatched"
		}
		if serviceName == "" {
			serviceName = "unmatched"
		}
		p.Metrics.Requests.With(routeName, serviceName, ctx.R.Method, strconv.Itoa(status)).Inc()
		p.Metrics.Duration.With(routeName, serviceName).Observe(duration.Seconds())
		if rec.bytes > 0 {
			p.Metrics.ResponseBytes.With(routeName, serviceName).Add(uint64(rec.bytes))
		}
	}

	if snap != nil && snap.Config.Gateway.AccessLog != nil && !*snap.Config.Gateway.AccessLog {
		return
	}
	attrs := []any{
		"method", ctx.R.Method,
		"path", maskedPath(ctx.R.URL),
		"status", status,
		"duration_ms", float64(duration.Microseconds()) / 1000,
		"bytes", rec.bytes,
		"route", ctx.Route,
		"service", ctx.Service,
		"target", ctx.Target,
		"client", ctx.ClientIP(),
		"request_id", ctx.ID,
		"trace_id", ctx.TraceID,
		"span_id", ctx.SpanID,
	}
	if ctx.Consumer != nil {
		attrs = append(attrs, "consumer", ctx.Consumer.Username)
	}
	if status >= 500 {
		p.Logger.Warn("request failed", attrs...)
	} else {
		p.Logger.Info("request", attrs...)
	}

	if p.Telemetry != nil && (status >= 500 || (status >= 400 && snap != nil && snap.Config.Telemetry.Capture4xx)) {
		entry := telemetry.Entry{
			Status:     status,
			Method:     ctx.R.Method,
			Path:       maskedPath(ctx.R.URL),
			Route:      ctx.Route,
			Service:    ctx.Service,
			Upstream:   ctx.Upstream,
			Target:     ctx.Target,
			ClientIP:   ctx.ClientIP(),
			RequestID:  ctx.ID,
			TraceID:    ctx.TraceID,
			SpanID:     ctx.SpanID,
			UserAgent:  ctx.R.UserAgent(),
			Message:    message,
			DurationMS: float64(duration.Microseconds()) / 1000,
			Bytes:      rec.bytes,
			Headers:    flattenHeaders(ctx.R.Header),
		}
		if ctx.Consumer != nil {
			entry.Consumer = ctx.Consumer.Username
		}
		if ctx.Err != nil {
			entry.Error = ctx.Err.Error()
		}
		p.Telemetry.Capture(entry)
	}
}

// recorder tracks status and bytes written to the client.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	wrote  bool
}

func (w *recorder) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *recorder) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	// #nosec G705 -- transparent reverse proxy forwards upstream bytes verbatim.
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *recorder) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("hijacking not supported")
	}
	w.wrote = true
	return h.Hijack()
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *recorder) ReadFrom(r io.Reader) (int64, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err := rf.ReadFrom(r)
		w.bytes += n
		return n, err
	}
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += n
	return n, err
}

func (p *Proxy) flush(w http.ResponseWriter) {
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func readRequestBody(r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	defer r.Body.Close()
	if limit <= 0 {
		limit = 10 << 20
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("body exceeds %d bytes", limit)
	}
	return data, nil
}

func retryableMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

func retryStatus(code int) bool {
	switch code {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func drainAndClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64<<10))
	_ = body.Close()
}

func isUpgrade(r *http.Request) bool {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	for _, v := range r.Header.Values("Connection") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "upgrade") {
				return true
			}
		}
	}
	return false
}

func removeHopByHop(h http.Header) {
	for _, name := range h.Values("Connection") {
		for _, part := range strings.Split(name, ",") {
			if key := strings.TrimSpace(part); key != "" {
				h.Del(key)
			}
		}
	}
	for _, name := range []string{
		"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		h.Del(name)
	}
}

func copyHeaders(dst, src http.Header) {
	for name, values := range src {
		dst.Del(name)
		for _, v := range values {
			dst.Add(name, v)
		}
	}
}

func setForwardedHeaders(out, in *http.Request, node *balancer.Node, clientIP string) {
	// Never forward a client-supplied chain: only the address already resolved
	// from the trusted proxy boundary (or the socket peer) is trustworthy.
	out.Header.Set("X-Forwarded-For", clientIP)
	out.Header.Del("Forwarded")
	scheme := "http"
	if in.TLS != nil {
		scheme = "https"
	}
	out.Header.Set("X-Forwarded-Proto", scheme)
	out.Header.Set("X-Forwarded-Host", in.Host)
	if port := requestPort(in); port != "" {
		out.Header.Set("X-Forwarded-Port", port)
	}
	out.Header.Set("X-Real-IP", clientIP)
	out.Header.Set("X-Forwarded-Server", node.URL.Hostname())
}

func requestPort(r *http.Request) string {
	if _, port, err := net.SplitHostPort(r.Host); err == nil {
		return port
	}
	if r.URL.Port() != "" {
		return r.URL.Port()
	}
	if r.TLS != nil {
		return "443"
	}
	return "80"
}

func resolveClientIP(r *http.Request, trusted []*net.IPNet) string {
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remote = host
	}
	remoteIP := net.ParseIP(remote)
	if remoteIP == nil || !isTrusted(remoteIP, trusted) {
		return remote
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if host, _, err := net.SplitHostPort(candidate); err == nil {
				candidate = host
			}
			ip := net.ParseIP(candidate)
			if ip == nil {
				continue
			}
			if isTrusted(ip, trusted) {
				continue
			}
			return candidate
		}
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		if ip := net.ParseIP(xr); ip != nil && !isTrusted(ip, trusted) {
			return xr
		}
	}
	return remote
}

func isTrusted(ip net.IP, trusted []*net.IPNet) bool {
	for _, n := range trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func joinPath(parts ...string) string {
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(part)
			continue
		}
		existing := b.String()
		switch {
		case strings.HasSuffix(existing, "/") && strings.HasPrefix(part, "/"):
			b.WriteString(part[1:])
		case !strings.HasSuffix(existing, "/") && !strings.HasPrefix(part, "/"):
			b.WriteString("/")
			b.WriteString(part)
		default:
			b.WriteString(part)
		}
	}
	out := b.String()
	if out == "" {
		return "/"
	}
	hasTrailingSlash := len(out) > 1 && strings.HasSuffix(out, "/")
	cleaned := stdpath.Clean("/" + strings.TrimPrefix(out, "/"))
	if hasTrailingSlash && cleaned != "/" && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned
}

func joinQuery(base, incoming string) string {
	switch {
	case base == "":
		return incoming
	case incoming == "":
		return base
	default:
		return base + "&" + incoming
	}
}

func flattenHeaders(h http.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	for name, values := range h {
		if len(values) == 0 {
			continue
		}
		if telemetry.IsSecretHeader(name) {
			out[name] = "[redacted]"
			continue
		}
		out[name] = strings.Join(values, ", ")
	}
	return out
}

func maskedPath(u *url.URL) string {
	if u == nil {
		return ""
	}
	if u.RawQuery == "" {
		return u.Path
	}
	return u.Path + "?" + telemetry.RedactQuery(u.RawQuery)
}

func jsonBody(message string) []byte {
	b, err := json.Marshal(map[string]string{"message": message})
	if err != nil {
		return []byte(`{"message":"internal error"}`)
	}
	return b
}

func writeError(w http.ResponseWriter, r *http.Request, status int, message string) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(jsonBody(message))))
	w.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_, _ = w.Write(jsonBody(message))
	}
}
