package sync

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type stateRow struct {
	Hash    string `json:"hash"`
	Binding string `json:"binding"`
	Key     string `json:"key"`
}

type syncState struct {
	Rows    map[string]stateRow `json:"rows"`
	Version int64               `json:"version,omitempty"`
	Sig     string              `json:"sig,omitempty"`
}

func (k Keys) signState(st syncState) string {
	st.Sig = ""
	body, _ := json.Marshal(st)
	return k.macHex("state", string(body))
}

// DefaultStatePath returns a per-remote state file path under the user cache
// directory. It contains keyed hashes and names, never secret values.
func DefaultStatePath(getenv func(string) string, remoteURL string) (string, error) {
	dir := getenv("XDG_CACHE_HOME")
	if dir == "" {
		home := getenv("HOME")
		if home == "" {
			return "", errors.New("cannot locate cache dir: HOME is not set")
		}
		dir = filepath.Join(home, ".cache")
	}
	sum := sha256.Sum256([]byte(remoteURL))
	name := hex.EncodeToString(sum[:8]) + ".json"
	return filepath.Join(dir, "envbind", "sync", name), nil
}

func loadState(path string, keys Keys) (syncState, error) {
	st := syncState{Rows: map[string]stateRow{}}
	if path == "" {
		return st, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	if len(data) == 0 {
		return st, nil
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, err
	}
	if st.Rows == nil {
		st.Rows = map[string]stateRow{}
	}
	if st.Sig == "" {
		if len(st.Rows) > 0 || st.Version > 0 {
			return syncState{}, errors.New("sync: unsigned sync state file; delete it to resync")
		}
		return st, nil
	}
	if want := keys.signState(st); !hmac.Equal([]byte(want), []byte(st.Sig)) {
		return syncState{}, errors.New("sync: sync state file signature invalid (tampered or from another passphrase)")
	}
	return st, nil
}

func saveState(path string, st syncState, keys Keys) error {
	if path == "" {
		return errors.New("sync: state path is empty")
	}
	if st.Rows == nil {
		st.Rows = map[string]stateRow{}
	}
	st.Sig = keys.signState(st)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sync-state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}
