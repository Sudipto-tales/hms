// Package crypto encrypts secrets kept in the database: a fresh data key per value, wrapped by a
// master key that lives only in the environment (gap G9).
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

type Box struct {
	current string
	keys    map[string]cipher.AEAD
}

// New reads "id:base64key,id:base64key". The first key encrypts; the others only decrypt.
func New(spec string) (*Box, error) {
	b := &Box{keys: map[string]cipher.AEAD{}}
	for part := range strings.SplitSeq(spec, ",") {
		id, encoded, ok := strings.Cut(strings.TrimSpace(part), ":")
		key, err := base64.StdEncoding.DecodeString(encoded)
		// The message must not contain the value: it is a secret.
		if !ok || id == "" || err != nil || len(key) != 32 {
			return nil, errors.New("MASTER_KEYS must be id:base64 pairs of 32-byte keys")
		}
		if _, dup := b.keys[id]; dup {
			return nil, fmt.Errorf("MASTER_KEYS has the id %q twice", id)
		}
		if b.keys[id], err = gcm(key); err != nil {
			return nil, err
		}
		if b.current == "" {
			b.current = id
		}
	}
	return b, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

const wrappedLen = 12 + 32 + 16

// Seal ties the result to owner (a row id), so a secret copied to another row won't open.
func (b *Box) Seal(plain []byte, owner string) (sealed []byte, keyID string, err error) {
	dataKey := make([]byte, 32)
	if _, err := rand.Read(dataKey); err != nil {
		return nil, "", err
	}
	data, err := gcm(dataKey)
	if err != nil {
		return nil, "", err
	}
	sealed = b.keys[b.current].Seal(nil, nil, dataKey, []byte(owner))   //nolint:gosec // the cipher makes its own random nonce
	return data.Seal(sealed, nil, plain, []byte(owner)), b.current, nil //nolint:gosec // as above
}

func (b *Box) Open(sealed []byte, keyID, owner string) ([]byte, error) {
	master, ok := b.keys[keyID]
	if !ok {
		return nil, fmt.Errorf("no master key %q", keyID)
	}
	if len(sealed) < wrappedLen {
		return nil, errors.New("sealed value is too short")
	}
	dataKey, err := master.Open(nil, nil, sealed[:wrappedLen], []byte(owner))
	if err != nil {
		return nil, fmt.Errorf("unwrap data key: %w", err)
	}
	data, err := gcm(dataKey)
	if err != nil {
		return nil, err
	}
	return data.Open(nil, nil, sealed[wrappedLen:], []byte(owner))
}
