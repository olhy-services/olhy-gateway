package plugins

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("hmac-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &hmacAuth{
			base:         base{name: "hmac-auth", priority: 33},
			mode:         strings.ToLower(plugin.String(raw, "mode", "verify")),
			header:       plugin.String(raw, "header", "X-Gateway-Signature"),
			keyHeader:    plugin.String(raw, "key_header", "X-Gateway-Key-Id"),
			tsHeader:     plugin.String(raw, "timestamp_header", "X-Gateway-Timestamp"),
			nonceHeader:  plugin.String(raw, "nonce_header", "X-Gateway-Nonce"),
			requireNonce: plugin.Bool(raw, "require_nonce", true),
			clockSkew:    plugin.Duration(raw, "clock_skew", 5*time.Minute),
			signBody:     plugin.Bool(raw, "sign_body", false),
			maxBody:      plugin.Int(raw, "max_body", 2<<20),
			keyID:        plugin.String(raw, "key_id", ""),
			secret:       plugin.String(raw, "secret", ""),
			requireCons:  plugin.Bool(raw, "require_consumer", false),
			nonces:       map[string]time.Time{},
			env:          env,
		}
		switch p.mode {
		case "verify", "sign", "both":
		default:
			return nil, errConfig("hmac-auth", "mode must be verify, sign or both")
		}
		if p.mode == "sign" || p.mode == "both" {
			if p.keyID == "" || p.secret == "" {
				return nil, errConfig("hmac-auth", "key_id and secret are required for signing")
			}
		}
		return p, nil
	})
}

type hmacAuth struct {
	base
	mode         string
	header       string
	keyHeader    string
	tsHeader     string
	nonceHeader  string
	requireNonce bool
	clockSkew    time.Duration
	signBody     bool
	maxBody      int
	keyID        string
	secret       string
	requireCons  bool
	env          *plugin.Env

	nonceMu   sync.Mutex
	nonces    map[string]time.Time
	lastPrune time.Time
}

func (p *hmacAuth) OnRequest(ctx *plugin.Context) error {
	if p.mode == "verify" || p.mode == "both" {
		if err := p.verify(ctx); err != nil {
			ctx.AbortJSON(http.StatusUnauthorized, map[string]string{"message": "invalid request signature"})
			return nil
		}
	}
	if p.mode == "sign" || p.mode == "both" {
		if err := p.sign(ctx); err != nil {
			ctx.AbortJSON(http.StatusInternalServerError, map[string]string{"message": "could not sign request"})
			return nil
		}
	}
	return nil
}

func (p *hmacAuth) verify(ctx *plugin.Context) error {
	keyID := ctx.R.Header.Get(p.keyHeader)
	ts := ctx.R.Header.Get(p.tsHeader)
	nonce := strings.TrimSpace(ctx.R.Header.Get(p.nonceHeader))
	sig := strings.TrimSpace(ctx.R.Header.Get(p.header))
	sig = strings.TrimPrefix(sig, "sha256=")
	if keyID == "" || ts == "" || sig == "" || (p.requireNonce && nonce == "") {
		return errConfig("hmac-auth", "missing signature headers")
	}
	if nonce != "" && !validRequestID(nonce) {
		return errConfig("hmac-auth", "invalid nonce")
	}
	if !withinSkew(ts, p.clockSkew) {
		return errConfig("hmac-auth", "stale timestamp")
	}
	var consumerSecret string
	var consumerID string
	if p.env.Consumers != nil {
		if entry, ok := p.env.Consumers.HMAC[keyID]; ok {
			consumerSecret = entry.Cred.Secret
			consumerID = entry.Consumer.Username
		}
	}
	if consumerSecret == "" && p.secret != "" && p.keyID == keyID {
		consumerSecret = p.secret
	}
	if consumerSecret == "" {
		return errConfig("hmac-auth", "unknown key id")
	}
	body, err := readBody(ctx, p.signBody, p.maxBody)
	if err != nil {
		return err
	}
	expected := sign(p.secretFor(consumerSecret), canonical(ctx.R, ts, nonce, body))
	got, err := hex.DecodeString(sig)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(expected, got) != 1 {
		return errConfig("hmac-auth", "signature mismatch")
	}
	if nonce != "" && !p.rememberNonce(keyID+"\x00"+nonce) {
		return errConfig("hmac-auth", "replayed nonce")
	}
	// Bind the consumer only after the signature is verified constant-time.
	if consumerID != "" {
		if entry, ok := p.env.Consumers.ByUsername[consumerID]; ok {
			applyConsumer(ctx, entry)
		}
	} else if p.requireCons {
		return errConfig("hmac-auth", "signature is not bound to a consumer")
	}
	ctx.Vars["hmac_key_id"] = keyID
	return nil
}

func (p *hmacAuth) sign(ctx *plugin.Context) error {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := randomHex(16)
	body, err := readBody(ctx, p.signBody, p.maxBody)
	if err != nil {
		return err
	}
	mac := sign([]byte(p.secret), canonical(ctx.R, ts, nonce, body))
	ctx.R.Header.Set(p.keyHeader, p.keyID)
	ctx.R.Header.Set(p.tsHeader, ts)
	if p.nonceHeader != "" {
		ctx.R.Header.Set(p.nonceHeader, nonce)
	}
	ctx.R.Header.Set(p.header, "sha256="+hex.EncodeToString(mac))
	return nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

// rememberNonce records a nonce for the replay window. It returns false when
// the nonce was already seen inside the window.
func (p *hmacAuth) rememberNonce(key string) bool {
	now := time.Now()
	window := p.clockSkew
	if window <= 0 {
		window = 5 * time.Minute
	}
	p.nonceMu.Lock()
	defer p.nonceMu.Unlock()
	if p.nonces == nil {
		p.nonces = map[string]time.Time{}
	}
	if now.Sub(p.lastPrune) > window || len(p.nonces) > 10000 {
		for k, exp := range p.nonces {
			if !now.Before(exp) {
				delete(p.nonces, k)
			}
		}
		p.lastPrune = now
	}
	if exp, seen := p.nonces[key]; seen && now.Before(exp) {
		return false
	}
	p.nonces[key] = now.Add(window)
	return true
}

func (p *hmacAuth) secretFor(value string) []byte { return []byte(value) }

func (p *hmacAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}

func canonical(r *http.Request, ts, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	var b strings.Builder
	b.WriteString(r.Method)
	b.WriteByte('\n')
	b.WriteString(r.URL.EscapedPath())
	b.WriteByte('\n')
	b.WriteString(r.URL.RawQuery)
	b.WriteByte('\n')
	b.WriteString(ts)
	b.WriteByte('\n')
	if nonce != "" {
		b.WriteString(nonce)
		b.WriteByte('\n')
	}
	b.WriteString(hex.EncodeToString(sum[:]))
	return []byte(b.String())
}

func sign(secret, message []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(message)
	return mac.Sum(nil)
}

func withinSkew(raw string, skew time.Duration) bool {
	if skew <= 0 {
		skew = 5 * time.Minute
	}
	var when time.Time
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		when = time.Unix(n, 0)
	} else if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		when = parsed
	} else {
		return false
	}
	delta := time.Since(when)
	if delta < 0 {
		delta = -delta
	}
	return delta <= skew
}

func readBody(ctx *plugin.Context, buffer bool, maxBody int) ([]byte, error) {
	if !buffer || ctx.R.Body == nil {
		return nil, nil
	}
	if maxBody <= 0 {
		maxBody = 2 << 20
	}
	data, err := io.ReadAll(io.LimitReader(ctx.R.Body, int64(maxBody)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBody {
		ctx.AbortJSON(http.StatusRequestEntityTooLarge, map[string]string{"message": "request body too large to sign"})
		return nil, errConfig("hmac-auth", "body too large")
	}
	ctx.R.Body = io.NopCloser(bytes.NewReader(data))
	ctx.R.ContentLength = int64(len(data))
	return data, nil
}
