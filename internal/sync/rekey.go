package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/fazaimron27/envbind/internal/turso"
)

func baseOptsValid(opts Options) error {
	if opts.Store == nil || opts.Remote == nil {
		return errors.New("sync: store and remote are required")
	}
	if len([]rune(opts.Passphrase)) < 12 {
		return errors.New("sync: passphrase must be at least 12 characters")
	}
	if opts.StatePath == "" {
		return errors.New("sync: state path is required")
	}
	return nil
}

// Purge deletes remote tombstones and updates the signed manifest. It returns
// the number of purged rows.
func Purge(ctx context.Context, opts Options) (int64, error) {
	if err := baseOptsValid(opts); err != nil {
		return 0, err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	salt, paramsJSON, initialized, err := opts.Remote.ReadKDF(ctx)
	if err != nil {
		return 0, err
	}
	if !initialized {
		return 0, errors.New("sync: remote is not initialized")
	}
	params, err := ParseKDFParams(paramsJSON)
	if err != nil {
		return 0, err
	}
	keys, err := DeriveKeysWith(opts.Passphrase, salt, params)
	if err != nil {
		return 0, err
	}
	kdfDigest := keys.KDFDigest(salt, params)
	st, err := loadState(opts.StatePath, keys)
	if err != nil {
		return 0, fmt.Errorf("load sync state: %w", err)
	}
	rows, err := opts.Remote.FetchRows(ctx)
	if err != nil {
		return 0, err
	}
	mf, err := verifyManifest(ctx, opts.Remote, keys, rows, st.Version, len(st.Rows) > 0, kdfDigest)
	if err != nil {
		return 0, err
	}
	tombs := 0
	remaining := make([]turso.Row, 0, len(rows))
	for _, r := range rows {
		if r.Deleted {
			tombs++
		} else {
			remaining = append(remaining, r)
		}
	}
	if tombs == 0 {
		if v := max(st.Version, mf.Version); v != st.Version {
			st.Version = v
			if err := saveState(opts.StatePath, st, keys); err != nil {
				return 0, err
			}
		}
		return 0, nil
	}
	version := max(st.Version, mf.Version) + 1
	_, raw, err := buildManifest(keys, remaining, version, now().UnixMilli(), kdfDigest)
	if err != nil {
		return 0, err
	}
	if err := opts.Remote.Commit(ctx, nil, nil, true, raw, mf.Version); err != nil {
		return 0, fmt.Errorf("purge tombstones: %w", err)
	}
	st.Version = version
	if err := saveState(opts.StatePath, st, keys); err != nil {
		return 0, err
	}
	return int64(tombs), nil
}

// Rekey re-encrypts every remote row for a new passphrase using the same KDF
// salt/parameters. Local keyring data is untouched.
func Rekey(ctx context.Context, opts Options, newPassphrase string) (int, error) {
	if err := baseOptsValid(opts); err != nil {
		return 0, err
	}
	if len([]rune(newPassphrase)) < 12 {
		return 0, errors.New("sync: new passphrase must be at least 12 characters")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	salt, paramsJSON, initialized, err := opts.Remote.ReadKDF(ctx)
	if err != nil {
		return 0, err
	}
	if !initialized {
		return 0, errors.New("sync: remote is not initialized")
	}
	params, err := ParseKDFParams(paramsJSON)
	if err != nil {
		return 0, err
	}
	oldKeys, err := DeriveKeysWith(opts.Passphrase, salt, params)
	if err != nil {
		return 0, err
	}
	newKeys, err := DeriveKeysWith(newPassphrase, salt, params)
	if err != nil {
		return 0, err
	}
	if bytes.Equal(oldKeys.Enc, newKeys.Enc) {
		return 0, errors.New("sync: new passphrase must differ from the current passphrase")
	}
	oldDigest := oldKeys.KDFDigest(salt, params)
	st, err := loadState(opts.StatePath, oldKeys)
	if err != nil {
		return 0, fmt.Errorf("load sync state: %w", err)
	}
	rows, err := opts.Remote.FetchRows(ctx)
	if err != nil {
		return 0, err
	}
	mf, err := verifyManifest(ctx, opts.Remote, oldKeys, rows, st.Version, len(st.Rows) > 0, oldDigest)
	if err != nil {
		return 0, err
	}
	newRows := make([]turso.Row, 0, len(rows))
	oldIDs := make([]string, 0, len(rows))
	nextState := syncState{Rows: map[string]stateRow{}}
	for _, rr := range rows {
		info, err := decryptRow(oldKeys, rr)
		if err != nil {
			return 0, fmt.Errorf("remote row %s: %w", rr.ID, err)
		}
		value := info.value
		if rr.Deleted {
			value = ""
		}
		newID := newKeys.RowID(info.binding, info.key)
		payload, err := json.Marshal(record{Binding: info.binding, Key: info.key, Value: value, Deleted: rr.Deleted})
		if err != nil {
			return 0, err
		}
		aad := RowAAD(newID, rr.Deleted, rr.UpdatedAt, rr.DeviceID)
		env, err := newKeys.EncryptPayload(aad, payload)
		if err != nil {
			return 0, err
		}
		newRows = append(newRows, turso.Row{
			ID: newID, Payload: env, UpdatedAt: rr.UpdatedAt, DeviceID: rr.DeviceID, Deleted: rr.Deleted,
		})
		if newID != rr.ID {
			oldIDs = append(oldIDs, rr.ID)
		}
		if !rr.Deleted {
			nextState.Rows[newID] = stateRow{Hash: newKeys.ValueHash(value), Binding: info.binding, Key: info.key}
		}
	}
	version := max(st.Version, mf.Version) + 1
	_, raw, err := buildManifest(newKeys, newRows, version, now().UnixMilli(), newKeys.KDFDigest(salt, params))
	if err != nil {
		return 0, err
	}
	if err := opts.Remote.Commit(ctx, newRows, oldIDs, false, raw, mf.Version); err != nil {
		return 0, fmt.Errorf("rekey commit: %w", err)
	}
	nextState.Version = version
	if err := saveState(opts.StatePath, nextState, newKeys); err != nil {
		return 0, err
	}
	return len(newRows), nil
}
