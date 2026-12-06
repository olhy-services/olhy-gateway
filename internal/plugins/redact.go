package plugins

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("response-redact", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		fields := plugin.StringSlice(raw, "fields", nil)
		if len(fields) == 0 {
			return nil, errConfig("response-redact", "fields is required")
		}
		p := &responseRedact{
			base:         base{name: "response-redact", priority: 88},
			mode:         strings.ToLower(plugin.String(raw, "mode", "mask")),
			replacement:  plugin.String(raw, "replacement", "***"),
			contentTypes: plugin.StringSlice(raw, "content_types", []string{"application/json"}),
			maxBody:      plugin.Int(raw, "max_body", 4<<20),
			global:       map[string]bool{},
		}
		switch p.mode {
		case "mask", "remove", "hash":
		default:
			return nil, errConfig("response-redact", "mode must be mask, remove or hash")
		}
		for _, field := range fields {
			segs := parseFieldPath(field)
			if len(segs) == 0 {
				continue
			}
			if len(segs) == 1 && segs[0] != "*" {
				p.global[strings.ToLower(segs[0])] = true
				p.patterns = append(p.patterns, segs)
				continue
			}
			p.patterns = append(p.patterns, segs)
		}
		return p, nil
	})
}

type responseRedact struct {
	base
	mode         string
	replacement  string
	contentTypes []string
	maxBody      int
	patterns     [][]string
	global       map[string]bool
}

// BuffersResponse tells the proxy to buffer the JSON document before redaction.
func (p *responseRedact) BuffersResponse() {}

func (p *responseRedact) OnResponse(ctx *plugin.Context) error {
	if ctx.Resp == nil || ctx.Resp.Streaming || len(ctx.Resp.Body) == 0 {
		return nil
	}
	ct := baseContentType(ctx.Resp.Header.Get("Content-Type"))
	if !p.isJSON(ct) {
		return nil
	}
	if len(ctx.Resp.Body) > p.maxBody {
		ctx.Resp.Header.Set("X-Gateway-Redacted", "skipped")
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(ctx.Resp.Body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil
	}
	changed := p.process(&doc, nil)
	if !changed {
		return nil
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	ctx.Resp.Body = out
	ctx.Resp.Header.Set("Content-Length", itoa(len(out)))
	ctx.Resp.Header.Set("X-Gateway-Redacted", "true")
	return nil
}

func (p *responseRedact) process(node *any, path []string) bool {
	switch v := (*node).(type) {
	case map[string]any:
		changed := false
		for key, child := range v {
			cp := appendPath(path, key)
			if p.global[strings.ToLower(key)] || p.matchesPath(cp) {
				if p.redact(v, key, child) {
					changed = true
				}
				continue
			}
			if p.process(&child, cp) {
				v[key] = child
				changed = true
			}
		}
		return changed
	case []any:
		changed := false
		for i, child := range v {
			cp := appendPath(path, "*")
			if p.matchesPath(cp) {
				if p.mode == "remove" {
					v[i] = nil
				} else {
					v[i] = p.replacementValue(child)
				}
				changed = true
				continue
			}
			if p.process(&child, cp) {
				v[i] = child
				changed = true
			}
		}
		return changed
	default:
		return false
	}
}

func (p *responseRedact) redact(m map[string]any, key string, value any) bool {
	switch p.mode {
	case "remove":
		delete(m, key)
		return true
	case "hash":
		if s, ok := value.(string); ok {
			sum := sha256.Sum256([]byte(s))
			m[key] = hex.EncodeToString(sum[:])
			return true
		}
		b, _ := json.Marshal(value)
		sum := sha256.Sum256(b)
		m[key] = hex.EncodeToString(sum[:])
		return true
	default:
		m[key] = p.replacement
		return true
	}
}

func (p *responseRedact) replacementValue(value any) any {
	if p.mode == "hash" {
		b, _ := json.Marshal(value)
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}
	return p.replacement
}

func (p *responseRedact) matchesPath(path []string) bool {
	for _, pattern := range p.patterns {
		if len(pattern) != len(path) {
			continue
		}
		ok := true
		for i := range pattern {
			if pattern[i] == "*" {
				continue
			}
			if !strings.EqualFold(pattern[i], path[i]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (p *responseRedact) isJSON(ct string) bool {
	if ct == "" {
		return false
	}
	for _, allowed := range p.contentTypes {
		if allowed == "*" {
			return true
		}
		if strings.EqualFold(allowed, ct) {
			return true
		}
	}
	return strings.HasSuffix(ct, "+json")
}

func parseFieldPath(field string) []string {
	field = strings.TrimSpace(field)
	field = strings.TrimPrefix(field, "$.")
	field = strings.TrimPrefix(field, "$")
	field = strings.ReplaceAll(field, "[]", ".*")
	field = strings.Trim(field, ".")
	if field == "" {
		return nil
	}
	parts := strings.Split(field, ".")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func appendPath(path []string, item string) []string {
	out := make([]string, len(path)+1)
	copy(out, path)
	out[len(path)] = item
	return out
}

func baseContentType(ct string) string {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return ct
}
