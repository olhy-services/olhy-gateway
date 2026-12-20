package plugins

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("request-id", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		return &requestID{
			base:        base{name: "request-id", priority: 1},
			header:      plugin.String(raw, "header", "X-Request-Id"),
			traceHeader: plugin.String(raw, "trace_header", "Traceparent"),
		}, nil
	})
}

type requestID struct {
	base
	header      string
	traceHeader string
}

func (p *requestID) OnRequest(ctx *plugin.Context) error {
	id := ctx.R.Header.Get(p.header)
	if !validRequestID(id) {
		id = randomID()
		ctx.R.Header.Set(p.header, id)
	}
	ctx.ID = id
	ctx.Vars["request_id"] = id

	traceID, flags, ok := parseTraceparent(ctx.R.Header.Get(p.traceHeader))
	if !ok {
		traceID = randomTraceID()
		flags = "01"
	}
	spanID := randomSpanID()
	ctx.TraceID = traceID
	ctx.SpanID = spanID
	ctx.Vars["trace_id"] = traceID
	ctx.Vars["span_id"] = spanID
	if p.traceHeader != "" {
		ctx.R.Header.Set(p.traceHeader, "00-"+traceID+"-"+spanID+"-"+flags)
	}
	return nil
}

// validRequestID accepts only short opaque tokens from clients so traces and
// logs cannot be poisoned with arbitrary long or control-rich values.
func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return true
}

func (p *requestID) OnResponse(ctx *plugin.Context) error {
	ctx.ResponseHeader().Set(p.header, ctx.ID)
	if ctx.TraceID != "" {
		ctx.ResponseHeader().Set("X-Trace-Id", ctx.TraceID)
	}
	return nil
}

func parseTraceparent(raw string) (traceID, flags string, ok bool) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 4 || parts[0] != "00" {
		return "", "", false
	}
	if len(parts[1]) != 32 || len(parts[2]) != 16 || len(parts[3]) != 2 {
		return "", "", false
	}
	if !isLowerHex(parts[1]) || !isLowerHex(parts[2]) || !isLowerHex(parts[3]) {
		return "", "", false
	}
	if parts[1] == strings.Repeat("0", 32) || parts[2] == strings.Repeat("0", 16) {
		return "", "", false
	}
	return parts[1], parts[3], true
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func randomTraceID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("1", 32)
	}
	return hex.EncodeToString(buf)
}

func randomSpanID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("1", 16)
	}
	return hex.EncodeToString(buf)
}
