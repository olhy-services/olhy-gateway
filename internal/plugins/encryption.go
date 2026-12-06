package plugins

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/olhy-services/olhy-gateway/internal/jwt"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func init() {
	plugin.Register("response-encryption", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		pemKey := plugin.String(raw, "public_key", "")
		if pemKey == "" {
			return nil, errConfig("response-encryption", "public_key is required")
		}
		parsed, err := jwt.ParsePublicKey(pemKey)
		if err != nil {
			return nil, errConfig("response-encryption", "invalid public_key: "+err.Error())
		}
		rsaKey, ok := parsed.(*rsa.PublicKey)
		if !ok {
			return nil, errConfig("response-encryption", "public_key must be RSA")
		}
		if rsaKey.N.BitLen() < 2048 {
			return nil, errConfig("response-encryption", "RSA key must be at least 2048 bits")
		}
		return &responseEncryption{
			base:         base{name: "response-encryption", priority: 92},
			key:          rsaKey,
			keyID:        plugin.String(raw, "key_id", ""),
			minLength:    plugin.Int(raw, "min_length", 0),
			contentTypes: plugin.StringSlice(raw, "content_types", []string{"application/json"}),
			prefix:       plugin.String(raw, "header_prefix", "X-Gateway-"),
		}, nil
	})
	plugin.Register("response-signature", func(raw map[string]any, env *plugin.Env) (plugin.Instance, error) {
		secret := plugin.String(raw, "secret", "")
		if secret == "" {
			return nil, errConfig("response-signature", "secret is required")
		}
		return &responseSignature{
			base:   base{name: "response-signature", priority: 94},
			secret: []byte(secret),
			header: plugin.String(raw, "header", "X-Gateway-Response-Signature"),
			tsHdr:  plugin.String(raw, "timestamp_header", "X-Gateway-Response-Timestamp"),
		}, nil
	})
}

type responseEncryption struct {
	base
	key          *rsa.PublicKey
	keyID        string
	minLength    int
	contentTypes []string
	prefix       string
}

type encryptionEnvelope struct {
	Alg          string `json:"alg"`
	KeyID        string `json:"key_id,omitempty"`
	EncryptedKey string `json:"encrypted_key"`
	IV           string `json:"iv"`
	Data         string `json:"data"`
}

// BuffersResponse tells the proxy to buffer and encrypt the response.
func (p *responseEncryption) BuffersResponse() {}

func (p *responseEncryption) OnResponse(ctx *plugin.Context) error {
	if ctx.Resp == nil || ctx.Resp.Streaming || len(ctx.Resp.Body) == 0 {
		return nil
	}
	if len(ctx.Resp.Body) < p.minLength {
		return nil
	}
	ct := ctx.Resp.Header.Get("Content-Type")
	if !p.allowedContentType(ct) {
		return nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	ciphertext := gcm.Seal(nil, nonce, ctx.Resp.Body, nil)
	encKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, p.key, key, nil)
	if err != nil {
		return err
	}
	envelope := encryptionEnvelope{
		Alg:          "RSA-OAEP-256+A256GCM",
		KeyID:        p.keyID,
		EncryptedKey: base64.RawURLEncoding.EncodeToString(encKey),
		IV:           base64.RawURLEncoding.EncodeToString(nonce),
		Data:         base64.RawURLEncoding.EncodeToString(ciphertext),
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	h := ctx.Resp.Header
	h.Del("Content-Encoding")
	h.Del("Content-MD5")
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set(p.prefix+"Encrypted", envelope.Alg)
	h.Set(p.prefix+"Encryption-Version", "1")
	if p.keyID != "" {
		h.Set(p.prefix+"Key-Id", p.keyID)
	}
	h.Set("Content-Length", itoa(len(body)))
	ctx.Resp.Body = body
	return nil
}

func (p *responseEncryption) allowedContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	for _, allowed := range p.contentTypes {
		if allowed == "*" || strings.EqualFold(allowed, ct) {
			return true
		}
		if strings.HasSuffix(allowed, "/*") {
			prefix := strings.TrimSuffix(allowed, "*")
			if strings.HasPrefix(ct, prefix) {
				return true
			}
		}
	}
	return false
}

type responseSignature struct {
	base
	secret []byte
	header string
	tsHdr  string
}

// BuffersResponse tells the proxy to buffer and sign the response.
func (p *responseSignature) BuffersResponse() {}

func (p *responseSignature) OnResponse(ctx *plugin.Context) error {
	if ctx.Resp == nil {
		return nil
	}
	ts := itoa64(nowUnix())
	mac := sign(p.secret, canonicalResponse(ctx.Resp.Status, ctx.Resp.Body, ts))
	ctx.Resp.Header.Set(p.header, "sha256="+hexString(mac))
	ctx.Resp.Header.Set(p.tsHdr, ts)
	return nil
}

func canonicalResponse(status int, body []byte, ts string) []byte {
	sum := sha256.Sum256(body)
	return []byte(itoa(status) + "\n" + ts + "\n" + hexString(sum[:]))
}
