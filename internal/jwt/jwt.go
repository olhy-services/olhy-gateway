// Package jwt implements JWT parsing and verification for the gateway using
// only the standard library. It supports HMAC, RSA and ECDSA signatures and
// JWKS key discovery.
package jwt

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrInvalid is returned for any token that cannot be trusted.
var ErrInvalid = errors.New("invalid token")

// Token is a decoded JWT.
type Token struct {
	Header map[string]any
	Claims map[string]any
	Raw    string
}

// Verifier verifies one key/algorithm pair.
type Verifier struct {
	Algorithm string
	Secret    []byte
	PublicKey crypto.PublicKey
	JWKS      *JWKS
}

// Options controls claim validation.
type Options struct {
	Leeway     time.Duration
	Issuer     string
	Audience   string
	RequireExp bool
}

// Parse decodes a token without verifying it. Only use it to select a key.
func Parse(raw string) (*Token, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: expected three parts", ErrInvalid)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: header encoding", ErrInvalid)
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: claims encoding", ErrInvalid)
	}
	var header, claims map[string]any
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, fmt.Errorf("%w: header json", ErrInvalid)
	}
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return nil, fmt.Errorf("%w: claims json", ErrInvalid)
	}
	return &Token{Header: header, Claims: claims, Raw: raw}, nil
}

// Verify decodes and verifies a token signature.
func (v *Verifier) Verify(raw string) (*Token, error) {
	t, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	alg, _ := t.Header["alg"].(string)
	if alg == "" || strings.EqualFold(alg, "none") {
		return nil, fmt.Errorf("%w: algorithm not allowed", ErrInvalid)
	}
	if v.Algorithm != "" && !strings.EqualFold(v.Algorithm, alg) {
		return nil, fmt.Errorf("%w: unexpected algorithm %s", ErrInvalid, alg)
	}
	parts := strings.Split(raw, ".")
	signingInput := []byte(parts[0] + "." + parts[1])
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: signature encoding", ErrInvalid)
	}

	if v.JWKS != nil {
		kid, _ := t.Header["kid"].(string)
		key, err := v.JWKS.Key(kid)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if err := verifySignature(alg, key, signingInput, sig); err != nil {
			return nil, err
		}
		return t, nil
	}
	if len(v.Secret) > 0 {
		if err := verifySignature(alg, v.Secret, signingInput, sig); err != nil {
			return nil, err
		}
		return t, nil
	}
	if v.PublicKey != nil {
		if err := verifySignature(alg, v.PublicKey, signingInput, sig); err != nil {
			return nil, err
		}
		return t, nil
	}
	return nil, fmt.Errorf("%w: no key configured", ErrInvalid)
}

func verifySignature(alg string, key any, signingInput, sig []byte) error {
	switch strings.ToUpper(alg) {
	case "HS256", "HS384", "HS512":
		secret, ok := key.([]byte)
		if !ok {
			return fmt.Errorf("%w: wrong key type for %s", ErrInvalid, alg)
		}
		var mac []byte
		switch strings.ToUpper(alg) {
		case "HS256":
			h := hmac.New(sha256.New, secret)
			_, _ = h.Write(signingInput)
			mac = h.Sum(nil)
		case "HS384":
			h := hmac.New(sha512.New384, secret)
			_, _ = h.Write(signingInput)
			mac = h.Sum(nil)
		case "HS512":
			h := hmac.New(sha512.New, secret)
			_, _ = h.Write(signingInput)
			mac = h.Sum(nil)
		}
		if !hmac.Equal(mac, sig) {
			return fmt.Errorf("%w: signature mismatch", ErrInvalid)
		}
		return nil
	case "RS256", "RS384", "RS512":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: wrong key type for %s", ErrInvalid, alg)
		}
		hash, hashed := hashFor(alg, signingInput)
		if err := rsa.VerifyPKCS1v15(pub, hash, hashed, sig); err != nil {
			return fmt.Errorf("%w: signature mismatch", ErrInvalid)
		}
		return nil
	case "ES256", "ES384", "ES512":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: wrong key type for %s", ErrInvalid, alg)
		}
		_, hashed := hashFor(alg, signingInput)
		if len(sig)%2 != 0 {
			return fmt.Errorf("%w: malformed ecdsa signature", ErrInvalid)
		}
		half := len(sig) / 2
		r := new(big.Int).SetBytes(sig[:half])
		s := new(big.Int).SetBytes(sig[half:])
		if !ecdsa.Verify(pub, hashed, r, s) {
			return fmt.Errorf("%w: signature mismatch", ErrInvalid)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported algorithm %s", ErrInvalid, alg)
	}
}

func hashFor(alg string, input []byte) (crypto.Hash, []byte) {
	switch strings.ToUpper(alg) {
	case "RS384", "ES384", "HS384":
		sum := sha512.Sum384(input)
		return crypto.SHA384, sum[:]
	case "RS512", "ES512", "HS512":
		sum := sha512.Sum512(input)
		return crypto.SHA512, sum[:]
	default:
		sum := sha256.Sum256(input)
		return crypto.SHA256, sum[:]
	}
}

// ValidateClaims checks the standard time and audience claims.
func ValidateClaims(t *Token, opts Options) error {
	now := time.Now()
	leeway := opts.Leeway
	if leeway < 0 {
		leeway = 0
	}
	if _, hasExp := t.Claims["exp"]; hasExp {
		exp, ok := NumericClaim(t.Claims, "exp")
		if !ok {
			return fmt.Errorf("%w: exp claim must be numeric", ErrInvalid)
		}
		if now.After(time.Unix(exp, 0).Add(leeway)) {
			return fmt.Errorf("%w: token expired", ErrInvalid)
		}
	} else if opts.RequireExp {
		return fmt.Errorf("%w: exp claim required", ErrInvalid)
	}
	if _, hasNbf := t.Claims["nbf"]; hasNbf {
		nbf, ok := NumericClaim(t.Claims, "nbf")
		if !ok {
			return fmt.Errorf("%w: nbf claim must be numeric", ErrInvalid)
		}
		if now.Add(leeway).Before(time.Unix(nbf, 0)) {
			return fmt.Errorf("%w: token not valid yet", ErrInvalid)
		}
	}
	if opts.Issuer != "" {
		if iss, _ := t.Claims["iss"].(string); iss != opts.Issuer {
			return fmt.Errorf("%w: unexpected issuer", ErrInvalid)
		}
	}
	if opts.Audience != "" && !audienceMatches(t.Claims["aud"], opts.Audience) {
		return fmt.Errorf("%w: unexpected audience", ErrInvalid)
	}
	return nil
}

// NumericClaim reads a numeric claim.
func NumericClaim(claims map[string]any, name string) (int64, bool) {
	switch v := claims[name].(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	}
	return 0, false
}

// StringClaim reads a string claim.
func StringClaim(claims map[string]any, name string) (string, bool) {
	v, ok := claims[name].(string)
	return v, ok
}

func audienceMatches(claim any, want string) bool {
	switch v := claim.(type) {
	case string:
		return v == want
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

// ParsePublicKey parses a PEM encoded RSA, ECDSA or certificate public key.
func ParsePublicKey(raw string) (crypto.PublicKey, error) {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	switch block.Type {
	case "CERTIFICATE":
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		return cert.PublicKey, nil
	case "RSA PUBLIC KEY":
		return x509.ParsePKCS1PublicKey(block.Bytes)
	default:
		return x509.ParsePKIXPublicKey(block.Bytes)
	}
}

// JWKS is a cached JSON Web Key Set.
type JWKS struct {
	URL    string
	Client *http.Client

	mu      sync.RWMutex
	keys    map[string]crypto.PublicKey
	fetched time.Time
}

// NewJWKS creates a key set client.
func NewJWKS(url string) *JWKS {
	return &JWKS{URL: url, Client: &http.Client{Timeout: 5 * time.Second}, keys: map[string]crypto.PublicKey{}}
}

// Key returns the key for kid, refreshing the set when it is missing or stale.
func (j *JWKS) Key(kid string) (crypto.PublicKey, error) {
	j.mu.RLock()
	key, ok := j.keys[kid]
	fresh := time.Since(j.fetched) < 5*time.Minute
	j.mu.RUnlock()
	if ok && fresh {
		return key, nil
	}
	if err := j.refresh(); err != nil {
		if ok {
			return key, nil
		}
		return nil, err
	}
	j.mu.RLock()
	defer j.mu.RUnlock()
	key, ok = j.keys[kid]
	if !ok {
		return nil, fmt.Errorf("kid %q not found", kid)
	}
	return key, nil
}

type jwkDocument struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
		Crv string `json:"crv"`
		X   string `json:"x"`
		Y   string `json:"y"`
	} `json:"keys"`
}

func (j *JWKS) refresh() error {
	resp, err := j.Client.Get(j.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("jwks: unexpected status %d", resp.StatusCode)
	}
	var doc jwkDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return err
	}
	keys := make(map[string]crypto.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		switch k.Kty {
		case "RSA":
			n, err := base64.RawURLEncoding.DecodeString(k.N)
			if err != nil {
				continue
			}
			e, err := base64.RawURLEncoding.DecodeString(k.E)
			if err != nil {
				continue
			}
			keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		case "EC":
			x, err := base64.RawURLEncoding.DecodeString(k.X)
			if err != nil {
				continue
			}
			y, err := base64.RawURLEncoding.DecodeString(k.Y)
			if err != nil {
				continue
			}
			var curve elliptic.Curve
			switch k.Crv {
			case "P-256":
				curve = elliptic.P256()
			case "P-384":
				curve = elliptic.P384()
			case "P-521":
				curve = elliptic.P521()
			default:
				continue
			}
			keys[k.Kid] = &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		}
	}
	j.mu.Lock()
	j.keys = keys
	j.fetched = time.Now()
	j.mu.Unlock()
	return nil
}
