package plugin

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// String reads a string config value.
func String(raw map[string]any, key, def string) string {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return def
		}
		return t
	default:
		return fmt.Sprint(t)
	}
}

// Int reads an integer config value.
func Int(raw map[string]any, key string, def int) int {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		n, err := strconv.Atoi(t)
		if err == nil {
			return n
		}
	}
	return def
}

// Float reads a float config value.
func Float(raw map[string]any, key string, def float64) float64 {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		n, err := strconv.ParseFloat(t, 64)
		if err == nil {
			return n
		}
	}
	return def
}

// Bool reads a boolean config value.
func Bool(raw map[string]any, key string, def bool) bool {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true") || t == "1"
	case int:
		return t != 0
	case float64:
		return t != 0
	}
	return def
}

// Duration reads a duration (string or seconds).
func Duration(raw map[string]any, key string, def time.Duration) time.Duration {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case string:
		d, err := time.ParseDuration(t)
		if err == nil {
			return d
		}
	case int:
		return time.Duration(t) * time.Second
	case int64:
		return time.Duration(t) * time.Second
	case float64:
		return time.Duration(t * float64(time.Second))
	}
	return def
}

// StringSlice reads a list of strings.
func StringSlice(raw map[string]any, key string, def []string) []string {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s, ok := item.(string); ok {
				out = append(out, s)
			} else if item != nil {
				out = append(out, fmt.Sprint(item))
			}
		}
		return out
	case string:
		if strings.TrimSpace(t) == "" {
			return def
		}
		parts := strings.Split(t, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			out = append(out, strings.TrimSpace(p))
		}
		return out
	}
	return def
}

// IntSlice reads a list of integers.
func IntSlice(raw map[string]any, key string, def []int) []int {
	v, ok := raw[key]
	if !ok || v == nil {
		return def
	}
	var items []any
	switch t := v.(type) {
	case []int:
		return t
	case []any:
		items = t
	default:
		return def
	}
	out := make([]int, 0, len(items))
	for _, item := range items {
		switch n := item.(type) {
		case int:
			out = append(out, n)
		case int64:
			out = append(out, int(n))
		case float64:
			out = append(out, int(n))
		case string:
			if parsed, err := strconv.Atoi(n); err == nil {
				out = append(out, parsed)
			}
		}
	}
	return out
}

// StringMap reads a map of string values.
func StringMap(raw map[string]any, key string) map[string]string {
	v, ok := raw[key]
	if !ok {
		return nil
	}
	out := map[string]string{}
	switch t := v.(type) {
	case map[string]string:
		return t
	case map[string]any:
		for k, item := range t {
			out[k] = fmt.Sprint(item)
		}
	case map[any]any:
		for k, item := range t {
			out[fmt.Sprint(k)] = fmt.Sprint(item)
		}
	}
	return out
}

// Has reports whether a key is present.
func Has(raw map[string]any, key string) bool {
	_, ok := raw[key]
	return ok
}
