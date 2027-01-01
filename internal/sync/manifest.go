package sync

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/fazaimron27/envbind/internal/turso"
)

type manifest struct {
	Version   int64  `json:"version"`
	Root      string `json:"root"`
	KDF       string `json:"kdf"`
	UpdatedAt int64  `json:"updated_at"`
	Sig       string `json:"sig"`
}

type rowDigest struct {
	ID        string `json:"id"`
	Deleted   bool   `json:"deleted"`
	UpdatedAt int64  `json:"updated_at"`
	DeviceID  string `json:"device_id"`
	Payload   string `json:"payload_sha256"`
}

// ManifestRoot computes a keyed digest over a canonical JSON encoding of the
// full remote row set so rows cannot be added, removed, or altered undetected.
func (k Keys) ManifestRoot(rows []turso.Row) string {
	digests := make([]rowDigest, 0, len(rows))
	for _, r := range rows {
		sum := sha256.Sum256([]byte(r.Payload))
		digests = append(digests, rowDigest{
			ID: r.ID, Deleted: r.Deleted, UpdatedAt: r.UpdatedAt,
			DeviceID: r.DeviceID, Payload: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(digests, func(i, j int) bool { return digests[i].ID < digests[j].ID })
	canonical, _ := json.Marshal(digests)
	h := newMAC(k.Mac, "manifest-root")
	h.Write(canonical)
	return hex.EncodeToString(h.Sum(nil))
}

func (k Keys) signManifest(m manifest) string {
	return k.macHex("manifest", fmt.Sprintf("%d", m.Version), m.Root, m.KDF, fmt.Sprintf("%d", m.UpdatedAt))
}

func buildManifest(k Keys, rows []turso.Row, version, updatedAt int64, kdfDigest string) (manifest, string, error) {
	m := manifest{Version: version, Root: k.ManifestRoot(rows), KDF: kdfDigest, UpdatedAt: updatedAt}
	m.Sig = k.signManifest(m)
	raw, err := json.Marshal(m)
	if err != nil {
		return manifest{}, "", err
	}
	return m, string(raw), nil
}

// verifyManifest checks the remote manifest signature, KDF binding, row-set
// root, and monotonic version. A missing manifest is allowed only for a
// genuinely fresh remote with no prior local sync state.
func verifyManifest(ctx context.Context, remote Remote, keys Keys, rows []turso.Row, lastVersion int64, hasBase bool, kdfDigest string) (manifest, error) {
	raw, exists, err := remote.ReadManifest(ctx)
	if err != nil {
		return manifest{}, err
	}
	if !exists {
		if len(rows) > 0 || lastVersion > 0 || hasBase {
			return manifest{}, fmt.Errorf("sync: remote manifest missing after previous sync (possible tampering or rollback)")
		}
		return manifest{Version: 0}, nil
	}
	var m manifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return manifest{}, fmt.Errorf("sync: malformed remote manifest: %w", err)
	}
	if !hmac.Equal([]byte(keys.signManifest(m)), []byte(m.Sig)) {
		return manifest{}, fmt.Errorf("sync: remote manifest signature invalid")
	}
	if !hmac.Equal([]byte(m.KDF), []byte(kdfDigest)) {
		return manifest{}, fmt.Errorf("sync: remote KDF metadata does not match signed manifest")
	}
	if !hmac.Equal([]byte(keys.ManifestRoot(rows)), []byte(m.Root)) {
		return manifest{}, fmt.Errorf("sync: remote rows do not match signed manifest")
	}
	if m.Version < lastVersion {
		return manifest{}, fmt.Errorf("sync: remote rollback detected: manifest version %d < last seen %d", m.Version, lastVersion)
	}
	return m, nil
}
