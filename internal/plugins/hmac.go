package plugins

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("hmac-auth", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		p := &hmacAuth{
			base:        base{name: "hmac-auth", priority: 33},
			mode:        strings.ToLower(plugin.String(raw, "mode", "verify")),
			header:      plugin.String(raw, "header", "X-Gateway-Signature"),
			keyHeader:   plugin.String(raw, "key_header", "X-Gateway-Key-Id"),
			tsHeader:    plugin.String(raw, "timestamp_header", "X-Gateway-Timestamp"),
			clockSkew:   plugin.Duration(raw, "clock_skew", 5*time.Minute),
			signBody:    plugin.Bool(raw, "sign_body", false),
			maxBody:     plugin.Int(raw, "max_body", 2<<20),
			keyID:       plugin.String(raw, "key_id", ""),
			secret:      plugin.String(raw, "secret", ""),
			requireCons: plugin.Bool(raw, "require_consumer", false),
			env:         env,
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
	mode        string
	header      string
	keyHeader   string
	tsHeader    string
	clockSkew   time.Duration
	signBody    bool
	maxBody     int
	keyID       string
	secret      string
	requireCons bool
	env         *plugin.Env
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
	sig := strings.TrimSpace(ctx.R.Header.Get(p.header))
	sig = strings.TrimPrefix(sig, "sha256=")
	if keyID == "" || ts == "" || sig == "" {
		return errConfig("hmac-auth", "missing signature headers")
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
	expected := sign(p.secretFor(consumerSecret), canonical(ctx.R, ts, body))
	got, err := hex.DecodeString(sig)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(expected, got) != 1 {
		return errConfig("hmac-auth", "signature mismatch")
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
	body, err := readBody(ctx, p.signBody, p.maxBody)
	if err != nil {
		return err
	}
	mac := sign([]byte(p.secret), canonical(ctx.R, ts, body))
	ctx.R.Header.Set(p.keyHeader, p.keyID)
	ctx.R.Header.Set(p.tsHeader, ts)
	ctx.R.Header.Set(p.header, "sha256="+hex.EncodeToString(mac))
	return nil
}

func (p *hmacAuth) secretFor(value string) []byte { return []byte(value) }

func (p *hmacAuth) OnResponse(ctx *plugin.Context) error {
	consumerResponseHeaders(ctx)
	return nil
}

func canonical(r *http.Request, ts string, body []byte) []byte {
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
