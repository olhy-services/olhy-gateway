// Package plugins contains the built-in gateway plugins. Every plugin
// registers itself in init, so importing this package is enough to make the
// whole set available.
package plugins

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

type base struct {
	name     string
	priority int
}

func (b base) Name() string  { return b.name }
func (b base) Priority() int { return b.priority }

func randomID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "req-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buf[:])
}

func headerContainsToken(h string, token string) bool {
	for _, part := range strings.Split(h, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func ensureVary(h interface {
	Add(string, string)
	Values(string) []string
}, value string) {
	for _, existing := range h.Values("Vary") {
		for _, part := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

var _ plugin.Instance = base{}

func itoa(n int) string         { return strconv.Itoa(n) }
func itoa64(n int64) string     { return strconv.FormatInt(n, 10) }
func nowUnix() int64            { return time.Now().Unix() }
func hexString(b []byte) string { return hex.EncodeToString(b) }
