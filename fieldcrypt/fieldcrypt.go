// Package fieldcrypt seals text columns at rest with AES-256-GCM keys from a keyring.
package fieldcrypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const (
	sealedPrefix = "enc1:"
	keyBytes     = 32
	devKeyLabel  = "go-kit fieldcrypt dev key, public, never used outside a dev profile"
	macKeyLabel  = "go-kit fieldcrypt keyed hash"
)

var (
	// ErrUnknownKey reports a sealed value whose key id the ring does not hold.
	ErrUnknownKey = errors.New("fieldcrypt: unknown key id")
	// ErrNotSealed reports a stored value that was never sealed.
	ErrNotSealed = errors.New("fieldcrypt: value is not sealed")
)

// Keyring seals with its current key and opens values sealed by any key it holds.
type Keyring struct {
	current string
	keys    map[string]cipher.AEAD
	macKey  []byte
}

// Parse reads "id:base64key,id:base64key" and the id that seals new values; its errors name the entry number only, never an id or a key.
func Parse(spec, current string) (*Keyring, error) {
	ring := &Keyring{current: strings.TrimSpace(current), keys: map[string]cipher.AEAD{}}
	for i, entry := range strings.Split(spec, ",") {
		id, encoded, ok := strings.Cut(strings.TrimSpace(entry), ":")
		if !ok || id == "" {
			return nil, fmt.Errorf("fieldcrypt: key entry %d is not id:base64key", i+1)
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(raw) != keyBytes {
			return nil, fmt.Errorf("fieldcrypt: key entry %d must hold %d base64 bytes", i+1, keyBytes)
		}
		if _, repeated := ring.keys[id]; repeated {
			return nil, fmt.Errorf("fieldcrypt: key entry %d repeats the id of an earlier entry", i+1)
		}
		aead, err := newAEAD(raw)
		if err != nil {
			return nil, err
		}
		ring.keys[id] = aead
		if id == ring.current {
			ring.macKey = keyedHash(raw, macKeyLabel, "")
		}
	}
	if _, ok := ring.keys[ring.current]; !ok {
		return nil, errors.New("fieldcrypt: the current key id is not in the ring")
	}
	return ring, nil
}

// Dev returns a fixed keyring anyone can rebuild from this source; use it only for local development.
func Dev() *Keyring {
	raw := sha256.Sum256([]byte(devKeyLabel))
	aead, _ := newAEAD(raw[:])
	return &Keyring{current: "dev", keys: map[string]cipher.AEAD{"dev": aead}, macKey: keyedHash(raw[:], macKeyLabel, "")}
}

// MAC returns the keyed hash of plain bound to context under the current key; key rotation changes it, so hash only short-lived values.
func (k *Keyring) MAC(plain, context string) string {
	return hex.EncodeToString(keyedHash(k.macKey, context, plain))
}

func keyedHash(key []byte, context, plain string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(context))
	h.Write([]byte{0})
	h.Write([]byte(plain))
	return h.Sum(nil)
}

// Seal encrypts plain bound to context (column and row), so the value opens only on that row.
func (k *Keyring) Seal(plain, context string) (string, error) {
	aead := k.keys[k.current]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("fieldcrypt: nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plain), []byte(context))
	return sealedPrefix + k.current + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a sealed value under context; an unsealed value comes back unchanged, so use OpenSealed for a column that was always sealed.
func (k *Keyring) Open(stored, context string) (string, error) {
	body, sealed := strings.CutPrefix(stored, sealedPrefix)
	if !sealed {
		return stored, nil
	}
	id, encoded, _ := strings.Cut(body, ":")
	aead, ok := k.keys[id]
	if !ok {
		return "", fmt.Errorf("%w %s", ErrUnknownKey, id)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) < aead.NonceSize() {
		return "", fmt.Errorf("fieldcrypt: malformed value under key %s", id)
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(context))
	if err != nil {
		return "", fmt.Errorf("fieldcrypt: open under key %s: %w", id, err)
	}
	return string(plain), nil
}

// OpenSealed decrypts a sealed value under context and refuses an unsealed one with ErrNotSealed.
func (k *Keyring) OpenSealed(stored, context string) (string, error) {
	if !strings.HasPrefix(stored, sealedPrefix) {
		return "", ErrNotSealed
	}
	return k.Open(stored, context)
}

// NeedsRotation reports whether stored is plaintext or sealed under a key other than the current one.
func (k *Keyring) NeedsRotation(stored string) bool {
	return !strings.HasPrefix(stored, sealedPrefix+k.current+":")
}

func newAEAD(raw []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, fmt.Errorf("fieldcrypt: cipher: %w", err)
	}
	return cipher.NewGCM(block)
}
