package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("request-validation", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		schema, ok := raw["schema"].(map[string]any)
		if !ok || len(schema) == 0 {
			return nil, errConfig("request-validation", "schema object is required")
		}
		if err := checkSchema(schema); err != nil {
			return nil, errConfig("request-validation", err.Error())
		}
		return &requestValidation{
			base:     base{name: "request-validation", priority: 45},
			schema:   schema,
			maxBody:  plugin.Int(raw, "max_body", 1<<20),
			compiled: map[string]*regexp.Regexp{},
		}, nil
	})
}

type requestValidation struct {
	base
	schema   map[string]any
	maxBody  int
	mu       sync.Mutex
	compiled map[string]*regexp.Regexp
}

func (p *requestValidation) OnRequest(ctx *plugin.Context) error {
	if ctx.R.Body == nil {
		return p.reject(ctx, []string{"request body is required"})
	}
	if p.maxBody <= 0 {
		p.maxBody = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(ctx.R.Body, int64(p.maxBody)+1))
	if err != nil {
		return p.reject(ctx, []string{"could not read request body"})
	}
	if len(data) > p.maxBody {
		ctx.AbortJSON(http.StatusRequestEntityTooLarge, map[string]string{"message": "request body too large"})
		return nil
	}
	_ = ctx.R.Body.Close()
	ctx.R.Body = io.NopCloser(bytes.NewReader(data))
	ctx.R.ContentLength = int64(len(data))
	if len(bytes.TrimSpace(data)) == 0 {
		return p.reject(ctx, []string{"$: request body must be valid JSON"})
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return p.reject(ctx, []string{"$: invalid JSON: " + err.Error()})
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return p.reject(ctx, []string{"$: body must contain a single JSON value"})
	}
	var errs []string
	p.validate(doc, p.schema, "$", &errs)
	if len(errs) > 0 {
		if len(errs) > 10 {
			errs = append(errs[:10], "additional validation errors omitted")
		}
		return p.reject(ctx, errs)
	}
	return nil
}

func (p *requestValidation) reject(ctx *plugin.Context, errs []string) error {
	ctx.AbortJSON(http.StatusBadRequest, map[string]any{
		"message": "request validation failed",
		"errors":  errs,
	})
	return nil
}

func (p *requestValidation) regexpFor(path, pattern string) (*regexp.Regexp, error) {
	key := path + "\x00" + pattern
	p.mu.Lock()
	defer p.mu.Unlock()
	if re := p.compiled[key]; re != nil {
		return re, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	p.compiled[key] = re
	return re, nil
}

func (p *requestValidation) validate(value any, schema map[string]any, path string, errs *[]string) {
	if len(*errs) > 10 {
		return
	}
	if nullable, _ := schema["nullable"].(bool); nullable && value == nil {
		return
	}
	if typeRule, ok := schema["type"]; ok && !matchesType(value, typeRule) {
		*errs = append(*errs, fmt.Sprintf("%s: expected type %s", path, describeTypes(typeRule)))
		return
	}
	if enums, ok := schema["enum"].([]any); ok {
		found := false
		for _, candidate := range enums {
			if jsonEqual(value, candidate) {
				found = true
				break
			}
		}
		if !found {
			*errs = append(*errs, path+": value is not one of the allowed enum values")
		}
	}
	switch v := value.(type) {
	case map[string]any:
		if required, ok := schema["required"].([]any); ok {
			for _, item := range required {
				key, ok := item.(string)
				if !ok {
					continue
				}
				if _, exists := v[key]; !exists {
					*errs = append(*errs, fmt.Sprintf("%s.%s: is required", path, key))
				}
			}
		}
		props, _ := schema["properties"].(map[string]any)
		if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
			for key := range v {
				if _, defined := props[key]; !defined {
					*errs = append(*errs, fmt.Sprintf("%s.%s: additional property is not allowed", path, key))
				}
			}
		}
		for key, child := range v {
			if childSchema, ok := props[key].(map[string]any); ok {
				p.validate(child, childSchema, path+"."+key, errs)
			}
		}
	case []any:
		if minItems := intOf(schema["minItems"]); minItems > 0 && len(v) < minItems {
			*errs = append(*errs, fmt.Sprintf("%s: must have at least %d items", path, minItems))
		}
		if maxItems := intOf(schema["maxItems"]); maxItems > 0 && len(v) > maxItems {
			*errs = append(*errs, fmt.Sprintf("%s: must have at most %d items", path, maxItems))
		}
		if itemSchema, ok := schema["items"].(map[string]any); ok {
			for i, child := range v {
				p.validate(child, itemSchema, fmt.Sprintf("%s[%d]", path, i), errs)
			}
		}
	case string:
		if minLen := intOf(schema["minLength"]); minLen > 0 && len([]rune(v)) < minLen {
			*errs = append(*errs, fmt.Sprintf("%s: must be at least %d characters", path, minLen))
		}
		if maxLen := intOf(schema["maxLength"]); maxLen > 0 && len([]rune(v)) > maxLen {
			*errs = append(*errs, fmt.Sprintf("%s: must be at most %d characters", path, maxLen))
		}
		if pattern, ok := schema["pattern"].(string); ok && pattern != "" {
			if re, err := p.regexpFor(path, pattern); err == nil && !re.MatchString(v) {
				*errs = append(*errs, path+": does not match the required pattern")
			}
		}
	case json.Number:
		f, err := v.Float64()
		if err == nil {
			if min, ok := floatOf(schema["minimum"]); ok && f < min {
				*errs = append(*errs, fmt.Sprintf("%s: must be >= %g", path, min))
			}
			if max, ok := floatOf(schema["maximum"]); ok && f > max {
				*errs = append(*errs, fmt.Sprintf("%s: must be <= %g", path, max))
			}
		}
	}
}

func matchesType(value any, rule any) bool {
	switch t := rule.(type) {
	case string:
		return matchesOneType(value, t)
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok && matchesOneType(value, s) {
				return true
			}
		}
		return false
	}
	return true
}

func matchesOneType(value any, want string) bool {
	switch want {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && !math.IsInf(f, 0) && math.Trunc(f) == f
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

func describeTypes(rule any) string {
	switch t := rule.(type) {
	case string:
		return t
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " or ")
	}
	return "the declared type"
}

func jsonEqual(a, b any) bool {
	ra, errA := json.Marshal(a)
	rb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ra, rb)
}

func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func floatOf(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func checkSchema(schema map[string]any) error {
	if t, ok := schema["type"]; ok {
		switch tv := t.(type) {
		case string:
		case []any:
			for _, item := range tv {
				if _, ok := item.(string); !ok {
					return errors.New("schema.type entries must be strings")
				}
			}
		default:
			return errors.New("schema.type must be a string or list")
		}
	}
	if pattern, ok := schema["pattern"].(string); ok && pattern != "" {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("invalid schema pattern: %w", err)
		}
	}
	if props, ok := schema["properties"]; ok {
		pm, ok := props.(map[string]any)
		if !ok {
			return errors.New("schema.properties must be an object")
		}
		for name, child := range pm {
			cs, ok := child.(map[string]any)
			if !ok {
				return fmt.Errorf("schema property %q must be an object", name)
			}
			if err := checkSchema(cs); err != nil {
				return err
			}
		}
	}
	if items, ok := schema["items"]; ok {
		is, ok := items.(map[string]any)
		if !ok {
			return errors.New("schema.items must be an object")
		}
		return checkSchema(is)
	}
	return nil
}
