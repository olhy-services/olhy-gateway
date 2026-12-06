package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

// Hash returns the SHA-256 hex digest used for credentials at rest.
func Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// BasicEntry is a hashed basic auth credential.
type BasicEntry struct {
	Username     string
	PasswordHash string
	Consumer     *config.Consumer
}

// JWTEntry maps a JWT issuer/key to a consumer secret.
type JWTEntry struct {
	Secret   config.JWTSecret
	Consumer *config.Consumer
}

// HMACEntry maps a key id to a consumer signing secret.
type HMACEntry struct {
	Cred     config.HMACCred
	Consumer *config.Consumer
}

// Consumers indexes credentials for the auth plugins.
type Consumers struct {
	ByKey      map[string]*config.Consumer
	ByUsername map[string]*config.Consumer
	ByCustomID map[string]*config.Consumer
	Basic      map[string]BasicEntry
	JWT        map[string]JWTEntry
	HMAC       map[string]HMACEntry
}

// BuildConsumers indexes every consumer and rejects duplicate credentials.
func BuildConsumers(cfg *config.Config) (*Consumers, error) {
	c := &Consumers{
		ByKey:      map[string]*config.Consumer{},
		ByUsername: map[string]*config.Consumer{},
		ByCustomID: map[string]*config.Consumer{},
		Basic:      map[string]BasicEntry{},
		JWT:        map[string]JWTEntry{},
		HMAC:       map[string]HMACEntry{},
	}
	for i := range cfg.Consumers {
		consumer := &cfg.Consumers[i]
		c.ByUsername[consumer.Username] = consumer
		if consumer.CustomID != "" {
			if _, exists := c.ByCustomID[consumer.CustomID]; exists {
				return nil, fmt.Errorf("consumer %q: duplicate custom_id %q", consumer.Username, consumer.CustomID)
			}
			c.ByCustomID[consumer.CustomID] = consumer
		}
		for _, key := range consumer.KeyAuth {
			h := Hash(key)
			if _, exists := c.ByKey[h]; exists {
				return nil, fmt.Errorf("consumer %q: duplicate key_auth credential", consumer.Username)
			}
			c.ByKey[h] = consumer
		}
		for _, cred := range consumer.BasicAuth {
			if _, exists := c.Basic[cred.Username]; exists {
				return nil, fmt.Errorf("consumer %q: duplicate basic_auth username %q", consumer.Username, cred.Username)
			}
			c.Basic[cred.Username] = BasicEntry{
				Username:     cred.Username,
				PasswordHash: Hash(cred.Password),
				Consumer:     consumer,
			}
		}
		for _, secret := range consumer.JWT {
			key := secret.Key
			if key == "" {
				key = consumer.Username
			}
			if _, exists := c.JWT[key]; exists {
				return nil, fmt.Errorf("consumer %q: duplicate jwt key %q", consumer.Username, key)
			}
			c.JWT[key] = JWTEntry{Secret: secret, Consumer: consumer}
		}
		for _, cred := range consumer.HMAC {
			if _, exists := c.HMAC[cred.KeyID]; exists {
				return nil, fmt.Errorf("consumer %q: duplicate hmac key_id %q", consumer.Username, cred.KeyID)
			}
			c.HMAC[cred.KeyID] = HMACEntry{Cred: cred, Consumer: consumer}
		}
	}
	return c, nil
}

// ForSubject resolves a consumer by username or custom_id.
func (c *Consumers) ForSubject(sub string) *config.Consumer {
	if c == nil {
		return nil
	}
	if consumer, ok := c.ByUsername[sub]; ok {
		return consumer
	}
	return c.ByCustomID[sub]
}
