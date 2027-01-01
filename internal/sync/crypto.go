// Package sync implements encrypted Turso synchronization for envbind bindings.
package sync

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	envelopePrefix = "envbind1:"
	nonceSize      = chacha20poly1305.NonceSizeX // 24 bytes
	tagSize        = 16
)

// ErrDecrypt is returned when an envelope is malformed or fails authentication.
var ErrDecrypt = errors.New("sync: decryption failed")

// Keys holds independent encryption and MAC subkeys derived from a passphrase.
type Keys struct {
	Enc []byte
	Mac []byte
}

// KDFParams describes the passphrase key derivation parameters. They are
// stored in remote metadata so all devices derive the same key and future
// parameter changes can be versioned.
type KDFParams struct {
	Version   int    `json:"version"`
	Algo      string `json:"algo"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
	KeyLen    uint32 `json:"keylen"`
}

// DefaultKDFParams returns the current KDF parameters (Argon2id, 64 MiB, 3 rounds).
func DefaultKDFParams() KDFParams {
	return KDFParams{Version: 1, Algo: "argon2id", Time: 3, MemoryKiB: 64 * 1024, Threads: 1, KeyLen: 32}
}

// DefaultKDFJSON serializes DefaultKDFParams for remote creation.
func DefaultKDFJSON() string {
	b, _ := json.Marshal(DefaultKDFParams())
	return string(b)
}

// Validate rejects KDF parameters other than the exact version-1 profile.
// Accepting remote-supplied weaker or heavier parameters would allow
// downgrade or resource-exhaustion attacks.
func (p KDFParams) Validate() error {
	d := DefaultKDFParams()
	if p != d {
		return fmt.Errorf("sync: unsupported KDF parameters %+v (want version 1 profile %+v)", p, d)
	}
	return nil
}

// ParseKDFParams parses stored KDF parameters. An empty string means defaults.
func ParseKDFParams(raw string) (KDFParams, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultKDFParams(), nil
	}
	var p KDFParams
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return KDFParams{}, fmt.Errorf("sync: parse KDF params: %w", err)
	}
	if err := p.Validate(); err != nil {
		return KDFParams{}, err
	}
	return p, nil
}

// DeriveKeys derives subkeys from a passphrase and vault salt with default
// Argon2id parameters.
func DeriveKeys(passphrase string, salt []byte) Keys {
	k, _ := DeriveKeysWith(passphrase, salt, DefaultKDFParams())
	return k
}

// DeriveKeysWith derives subkeys using explicit KDF parameters.
func DeriveKeysWith(passphrase string, salt []byte, p KDFParams) (Keys, error) {
	if err := p.Validate(); err != nil {
		return Keys{}, err
	}
	if len(salt) < 16 || len(salt) > 64 {
		return Keys{}, fmt.Errorf("sync: invalid KDF salt length %d", len(salt))
	}
	master := argon2.IDKey([]byte(passphrase), salt, p.Time, p.MemoryKiB, p.Threads, p.KeyLen)
	enc := hmacBytes(master, "envbind.sync/v1/enc")
	mac := hmacBytes(master, "envbind.sync/v1/mac")
	return Keys{Enc: enc, Mac: mac}, nil
}

func newMAC(key []byte, label string) hash.Hash {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(label))
	h.Write([]byte{0})
	return h
}

func hmacBytes(key []byte, label string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(label))
	return h.Sum(nil)
}

func (k Keys) macHex(parts ...string) string {
	h := hmac.New(sha256.New, k.Mac)
	for i, p := range parts {
		if i > 0 {
			h.Write([]byte{0})
		}
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// RowID is the deterministic keyring-independent identifier for a binding key.
func (k Keys) RowID(binding, key string) string { return k.macHex("id", binding, key) }

// ValueHash is a keyed hash of a secret value, safe to keep in local sync state.
func (k Keys) ValueHash(value string) string { return k.macHex("value", value) }

// RowAAD binds a ciphertext to the row id and its metadata (deleted flag,
// timestamp, device). Tampering with any of these fails authentication.
func RowAAD(id string, deleted bool, updatedAt int64, deviceID string) string {
	return fmt.Sprintf("envbind.sync/v1/row:%s:%t:%d:%s", id, deleted, updatedAt, deviceID)
}

// EncryptPayload seals payload with AES-256-GCM bound to aad.
// Output: "envbind1:" + base64(nonce || ciphertext || tag).
func (k Keys) EncryptPayload(aad string, payload []byte) (string, error) {
	if len(k.Enc) != chacha20poly1305.KeySize {
		return "", fmt.Errorf("sync: encryption key must be 32 bytes")
	}
	aead, err := chacha20poly1305.NewX(k.Enc)
	if err != nil {
		return "", fmt.Errorf("sync: cipher: %w", err)
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("sync: nonce: %w", err)
	}
	sealed := aead.Seal(nil, nonce, payload, []byte(aad))
	out := make([]byte, 0, nonceSize+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return envelopePrefix + base64.StdEncoding.EncodeToString(out), nil
}

// DecryptPayload opens an envelope produced by EncryptPayload.
func (k Keys) DecryptPayload(aad, envelope string) ([]byte, error) {
	if !strings.HasPrefix(envelope, envelopePrefix) {
		return nil, ErrDecrypt
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimPrefix(envelope, envelopePrefix))
	if err != nil || len(raw) < nonceSize+tagSize {
		return nil, ErrDecrypt
	}
	nonce := raw[:nonceSize]
	sealed := raw[nonceSize:]
	aead, err := chacha20poly1305.NewX(k.Enc)
	if err != nil {
		return nil, ErrDecrypt
	}
	plain, err := aead.Open(nil, nonce, sealed, []byte(aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// KDFDigest binds the remote KDF salt and parameters into the signed manifest.
func (k Keys) KDFDigest(salt []byte, p KDFParams) string {
	b, _ := json.Marshal(p)
	return k.macHex("kdf", hex.EncodeToString(salt), string(b))
}
