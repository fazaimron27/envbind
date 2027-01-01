package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/turso"
)

const testPass = "correct horse battery staple"

type fakeRemote struct {
	salt        []byte
	params      string
	rows        map[string]turso.Row
	upserts     int
	schemaCalls int
	kdfCalls    int
	initialized bool // false simulates a fresh remote for read-only status
	noInit      bool
	manifest    string
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{salt: []byte("0123456789abcdef"), rows: map[string]turso.Row{}, initialized: true}
}

func (f *fakeRemote) EnsureSchema(context.Context) error { f.schemaCalls++; return nil }
func (f *fakeRemote) EnsureKDF(_ context.Context, defaultParams string) ([]byte, string, error) {
	f.kdfCalls++
	if f.params == "" {
		f.params = defaultParams
	}
	f.initialized = true
	return f.salt, f.params, nil
}
func (f *fakeRemote) ReadKDF(context.Context) ([]byte, string, bool, error) {
	if f.noInit {
		return nil, "", false, nil
	}
	return f.salt, f.params, true, nil
}
func (f *fakeRemote) FetchRows(context.Context) ([]turso.Row, error) {
	ids := make([]string, 0, len(f.rows))
	for id := range f.rows {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]turso.Row, 0, len(ids))
	for _, id := range ids {
		out = append(out, f.rows[id])
	}
	return out, nil
}
func (f *fakeRemote) UpsertRows(_ context.Context, rows []turso.Row) error {
	f.upserts++
	for _, r := range rows {
		f.rows[r.ID] = r
	}
	return nil
}
func (f *fakeRemote) DeleteRows(_ context.Context, ids []string) error {
	for _, id := range ids {
		delete(f.rows, id)
	}
	return nil
}
func (f *fakeRemote) PurgeTombstones(context.Context) (int64, error) {
	var n int64
	for id, r := range f.rows {
		if r.Deleted {
			delete(f.rows, id)
			n++
		}
	}
	return n, nil
}
func (f *fakeRemote) ReadManifest(context.Context) (string, bool, error) {
	return f.manifest, f.manifest != "", nil
}
func (f *fakeRemote) WriteManifest(_ context.Context, raw string) error {
	f.manifest = raw
	return nil
}
func (f *fakeRemote) Commit(_ context.Context, rows []turso.Row, deleteIDs []string, purge bool, manifestRaw string, expectedVersion int64) error {
	if f.manifest != "" {
		var m manifest
		if err := json.Unmarshal([]byte(f.manifest), &m); err == nil && m.Version != expectedVersion {
			return fmt.Errorf("commit conflict: remote version %d != expected %d", m.Version, expectedVersion)
		}
	} else if expectedVersion != 0 {
		return fmt.Errorf("commit conflict: no manifest, expected version %d", expectedVersion)
	}
	for _, r := range rows {
		f.rows[r.ID] = r
	}
	for _, id := range deleteIDs {
		delete(f.rows, id)
	}
	if purge {
		for id, r := range f.rows {
			if r.Deleted {
				delete(f.rows, id)
			}
		}
	}
	if manifestRaw != "" {
		f.manifest = manifestRaw
	}
	f.upserts++
	return nil
}

func run(t *testing.T, s store.Store, r Remote, statePath string, mutate ...func(*Options)) Result {
	t.Helper()
	opts := Options{
		Store: s, Remote: r, Passphrase: testPass, DeviceID: "dev1",
		StatePath: statePath, Now: func() time.Time { return time.Unix(1000, 0) },
	}
	for _, m := range mutate {
		m(&opts)
	}
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func seedSynced(t *testing.T, keys map[string]string) (*store.Memory, *store.Memory, *fakeRemote, string, string) {
	t.Helper()
	remote := newFakeRemote()
	a := store.NewMemory()
	if err := a.Save(context.Background(), binding.Binding{Name: "dev", Keys: keys}); err != nil {
		t.Fatal(err)
	}
	stateA := t.TempDir() + "/a.json"
	stateB := t.TempDir() + "/b.json"
	run(t, a, remote, stateA)
	b := store.NewMemory()
	run(t, b, remote, stateB)
	return a, b, remote, stateA, stateB
}

func remoteValues(t *testing.T, remote *fakeRemote) map[string]string {
	t.Helper()
	keys := DeriveKeys(testPass, remote.salt)
	out := map[string]string{}
	for _, row := range remote.rows {
		if row.Deleted {
			continue
		}
		info, err := decryptRow(keys, row)
		if err != nil {
			t.Fatal(err)
		}
		out[info.binding+"/"+info.key] = info.value
	}
	return out
}

func TestCryptoRoundTripAndTamper(t *testing.T) {
	salt := []byte("0123456789abcdef")
	keys := DeriveKeys("pass", salt)
	env, err := keys.EncryptPayload("row1", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(env, envelopePrefix) {
		t.Fatalf("envelope = %q", env)
	}
	aad := RowAAD("row1", false, 100, "dev1")
	env, err = keys.EncryptPayload(aad, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := keys.DecryptPayload(aad, env)
	if err != nil || string(plain) != "hello" {
		t.Fatalf("decrypt = %q, %v", plain, err)
	}
	if _, err := keys.DecryptPayload(RowAAD("row2", false, 100, "dev1"), env); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong id AAD err = %v", err)
	}
	if _, err := keys.DecryptPayload(RowAAD("row1", true, 100, "dev1"), env); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong deleted AAD err = %v", err)
	}
	if _, err := keys.DecryptPayload(RowAAD("row1", false, 101, "dev1"), env); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong timestamp AAD err = %v", err)
	}
	if _, err := keys.DecryptPayload(RowAAD("row1", false, 100, "dev2"), env); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong device AAD err = %v", err)
	}
	other := DeriveKeys("other", salt)
	if _, err := other.DecryptPayload(aad, env); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key err = %v", err)
	}
	// Flip a character in the base64 payload.
	b := []byte(env)
	if b[len(b)-1] == 'A' {
		b[len(b)-1] = 'B'
	} else {
		b[len(b)-1] = 'A'
	}
	if _, err := keys.DecryptPayload(aad, string(b)); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tamper err = %v", err)
	}
	if _, err := keys.DecryptPayload(aad, "plaintext"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("plaintext accepted: %v", err)
	}
}

func TestPushPullBetweenDevices(t *testing.T) {
	remote := newFakeRemote()
	a := store.NewMemory()
	if err := a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"API_KEY": "1", "DB": "x"}}); err != nil {
		t.Fatal(err)
	}
	stateA := t.TempDir() + "/a.json"
	res := run(t, a, remote, stateA)
	if res.Pushed != 2 || res.Pulled != 0 || len(remote.rows) != 2 {
		t.Fatalf("res=%+v rows=%d", res, len(remote.rows))
	}
	res = run(t, a, remote, stateA)
	if res.Pushed != 0 || res.Unchanged != 2 {
		t.Fatalf("second run = %+v", res)
	}
	b := store.NewMemory()
	stateB := t.TempDir() + "/b.json"
	res = run(t, b, remote, stateB)
	if res.Pulled != 2 || res.Pushed != 0 {
		t.Fatalf("pull res = %+v", res)
	}
	got, err := b.Load(context.Background(), "dev")
	if err != nil || got.Keys["API_KEY"] != "1" || got.Keys["DB"] != "x" {
		t.Fatalf("pulled = %+v, %v", got, err)
	}
}

func TestDeletionPropagatesBothWays(t *testing.T) {
	a, b, remote, stateA, stateB := seedSynced(t, map[string]string{"API_KEY": "1", "DB": "x"})
	ctx := context.Background()
	// B deletes one key locally.
	if err := b.Update(ctx, "dev", func(x *binding.Binding, _ bool) error {
		delete(x.Keys, "API_KEY")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	res := run(t, b, remote, stateB)
	if res.Pushed != 1 {
		t.Fatalf("delete push res = %+v", res)
	}
	deletedRows := 0
	for _, r := range remote.rows {
		if r.Deleted {
			deletedRows++
		}
	}
	if deletedRows != 1 {
		t.Fatalf("tombstones = %d", deletedRows)
	}
	res = run(t, a, remote, stateA)
	if res.Pulled != 1 {
		t.Fatalf("pull delete res = %+v", res)
	}
	got, _ := a.Load(ctx, "dev")
	if _, ok := got.Keys["API_KEY"]; ok || got.Keys["DB"] != "x" {
		t.Fatalf("A after delete = %+v", got.Keys)
	}

	// A deletes the last key; binding should disappear on B.
	if err := a.Update(ctx, "dev", func(x *binding.Binding, _ bool) error {
		delete(x.Keys, "DB")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	run(t, a, remote, stateA)
	run(t, b, remote, stateB)
	names, err := b.List(ctx)
	if err != nil || len(names) != 0 {
		t.Fatalf("B bindings = %v, %v", names, err)
	}
}

func TestConflictAbortsAndResolves(t *testing.T) {
	a, b, remote, stateA, stateB := seedSynced(t, map[string]string{"API_KEY": "1"})
	ctx := context.Background()
	_ = a.Update(ctx, "dev", func(x *binding.Binding, _ bool) error { x.Keys["API_KEY"] = "2"; return nil })
	if res := run(t, a, remote, stateA); res.Pushed != 1 {
		t.Fatalf("A push = %+v", res)
	}
	_ = b.Update(ctx, "dev", func(x *binding.Binding, _ bool) error { x.Keys["API_KEY"] = "3"; return nil })
	res := run(t, b, remote, stateB)
	if len(res.Conflicts) != 1 || res.Conflicts[0] != "dev/API_KEY" || res.Pushed != 0 || res.Pulled != 0 {
		t.Fatalf("conflict res = %+v", res)
	}
	if v := remoteValues(t, remote)["dev/API_KEY"]; v != "2" {
		t.Fatalf("remote changed during conflict: %q", v)
	}
	if got, _ := b.Load(ctx, "dev"); got.Keys["API_KEY"] != "3" {
		t.Fatalf("B local changed during conflict: %+v", got.Keys)
	}
	res = run(t, b, remote, stateB, func(o *Options) { o.PreferLocal = true })
	if len(res.Conflicts) != 1 || res.Pushed != 1 {
		t.Fatalf("prefer local res = %+v", res)
	}
	if v := remoteValues(t, remote)["dev/API_KEY"]; v != "3" {
		t.Fatalf("remote after prefer local = %q", v)
	}
	res = run(t, a, remote, stateA)
	if res.Pulled != 1 {
		t.Fatalf("A pull = %+v", res)
	}
	if got, _ := a.Load(ctx, "dev"); got.Keys["API_KEY"] != "3" {
		t.Fatalf("A value = %+v", got.Keys)
	}
}

func TestConflictPreferRemote(t *testing.T) {
	a, b, remote, stateA, stateB := seedSynced(t, map[string]string{"API_KEY": "1"})
	ctx := context.Background()
	_ = a.Update(ctx, "dev", func(x *binding.Binding, _ bool) error { x.Keys["API_KEY"] = "2"; return nil })
	run(t, a, remote, stateA)
	_ = b.Update(ctx, "dev", func(x *binding.Binding, _ bool) error { x.Keys["API_KEY"] = "3"; return nil })
	res := run(t, b, remote, stateB, func(o *Options) { o.PreferRemote = true })
	if len(res.Conflicts) != 1 || res.Pulled != 1 {
		t.Fatalf("res = %+v", res)
	}
	if got, _ := b.Load(ctx, "dev"); got.Keys["API_KEY"] != "2" {
		t.Fatalf("B value = %+v", got.Keys)
	}
}

func TestTamperedRemoteAbortsBeforeLocalChange(t *testing.T) {
	a := store.NewMemory()
	if err := a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); err != nil {
		t.Fatal(err)
	}
	remote := newFakeRemote()
	run(t, a, remote, t.TempDir()+"/a.json")
	for id, row := range remote.rows {
		row.Payload = row.Payload[:len(row.Payload)-2] + "AA"
		remote.rows[id] = row
	}
	b := store.NewMemory()
	_, err := Run(context.Background(), Options{
		Store: b, Remote: remote, Passphrase: testPass, DeviceID: "dev2",
		StatePath: t.TempDir() + "/b.json",
	})
	if err == nil {
		t.Fatal("want decryption error for tampered row")
	}
	if names, _ := b.List(context.Background()); len(names) != 0 {
		t.Fatalf("local store modified after tamper: %v", names)
	}
}

func TestDryRunMakesNoChanges(t *testing.T) {
	remote := newFakeRemote()
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	statePath := t.TempDir() + "/state.json"
	res := run(t, a, remote, statePath, func(o *Options) { o.DryRun = true })
	if res.Pushed != 1 || len(remote.rows) != 0 {
		t.Fatalf("dry run res=%+v rows=%d", res, len(remote.rows))
	}
	if remote.schemaCalls != 0 || remote.kdfCalls != 0 {
		t.Fatalf("dry run mutated remote schema/kdf: %d/%d", remote.schemaCalls, remote.kdfCalls)
	}
	if _, err := os.Stat(statePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state file written in dry run: %v", err)
	}
}

func TestStateFileContainsNoSecrets(t *testing.T) {
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "supersecretvalue"}})
	statePath := t.TempDir() + "/state.json"
	run(t, a, newFakeRemote(), statePath)
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "supersecretvalue") {
		t.Fatalf("state file contains secret: %s", data)
	}
	info, _ := os.Stat(statePath)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("state perms = %o", info.Mode().Perm())
	}
}

func TestOptionErrors(t *testing.T) {
	remote := newFakeRemote()
	s := store.NewMemory()
	if _, err := Run(context.Background(), Options{Store: s, Remote: remote, Passphrase: ""}); err == nil {
		t.Fatal("empty passphrase accepted")
	}
	if _, err := Run(context.Background(), Options{Store: s, Remote: remote, Passphrase: "x", PreferLocal: true, PreferRemote: true, StatePath: "/tmp/x"}); err == nil {
		t.Fatal("both prefer flags accepted")
	}
	if _, err := Run(context.Background(), Options{Store: s, Remote: remote, Passphrase: "x"}); err == nil {
		t.Fatal("missing state path accepted")
	}
}

func TestDryRunFreshRemoteReportsUninitializedWithoutWrites(t *testing.T) {
	remote := newFakeRemote()
	remote.noInit = true
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1", "B": "2"}})
	res := run(t, a, remote, t.TempDir()+"/s.json", func(o *Options) { o.DryRun = true })
	if res.RemoteInitialized || res.LocalRows != 2 || res.Pushed != 2 {
		t.Fatalf("res = %+v", res)
	}
	if remote.schemaCalls != 0 || remote.kdfCalls != 0 {
		t.Fatalf("fresh status wrote remote: %d/%d", remote.schemaCalls, remote.kdfCalls)
	}
}

func TestMetadataTamperRejected(t *testing.T) {
	remote := newFakeRemote()
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	run(t, a, remote, t.TempDir()+"/a.json")
	for id, row := range remote.rows {
		row.Deleted = true
		remote.rows[id] = row
	}
	b := store.NewMemory()
	_, err := Run(context.Background(), Options{
		Store: b, Remote: remote, Passphrase: testPass, DeviceID: "dev2",
		StatePath: t.TempDir() + "/b.json",
	})
	if err == nil {
		t.Fatal("want error after deleted flag tamper")
	}
}

func TestWeakPassphraseRejected(t *testing.T) {
	a := store.NewMemory()
	_, err := Run(context.Background(), Options{
		Store: a, Remote: newFakeRemote(), Passphrase: "short", DeviceID: "d", StatePath: t.TempDir() + "/s.json",
	})
	if err == nil || !strings.Contains(err.Error(), "at least 12") {
		t.Fatalf("err = %v", err)
	}
}

func TestPurgeTombstonesUpdatesManifest(t *testing.T) {
	a, b, remote, stateA, stateB := seedSynced(t, map[string]string{"A": "1", "B": "2"})
	ctx := context.Background()
	_ = b.Update(ctx, "dev", func(x *binding.Binding, _ bool) error { delete(x.Keys, "A"); return nil })
	run(t, b, remote, stateB)
	run(t, a, remote, stateA)
	purged, err := Purge(ctx, Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA})
	if err != nil || purged != 1 {
		t.Fatalf("purged=%d err=%v", purged, err)
	}
	for _, r := range remote.rows {
		if r.Deleted {
			t.Fatal("tombstone still present")
		}
	}
	// Another sync still works after purge and manifest update.
	if res := run(t, a, remote, stateA); len(res.Conflicts) != 0 {
		t.Fatalf("post-purge sync conflicts: %+v", res)
	}
}

func TestRekeyRewritesRowsAndState(t *testing.T) {
	a, b, remote, stateA, stateB := seedSynced(t, map[string]string{"A": "1", "B": "2"})
	ctx := context.Background()
	const newPass = "new correct horse battery staple"
	n, err := Rekey(ctx, Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}, newPass)
	if err != nil || n != 2 {
		t.Fatalf("rekey n=%d err=%v", n, err)
	}
	if len(remote.rows) != 2 {
		t.Fatalf("rows after rekey = %d, want 2", len(remote.rows))
	}
	// Device B switches to the new passphrase; its old state file is signed
	// with the old key, so remove it and resync from the signed remote.
	if err := os.Remove(stateB); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	optsB := Options{Store: b, Remote: remote, Passphrase: newPass, DeviceID: "dev2", StatePath: stateB}
	res, err := Run(ctx, optsB)
	if err != nil {
		t.Fatalf("sync after rekey: %v", err)
	}
	_ = res
	// Rekeying with the old passphrase must now fail to decrypt.
	if _, err := Rekey(ctx, Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}, "another long passphrase"); err == nil {
		t.Fatal("rekey with old passphrase succeeded")
	}
}

func TestManifestTamperAndRollback(t *testing.T) {
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	remote := newFakeRemote()
	stateA := t.TempDir() + "/a.json"
	run(t, a, remote, stateA)
	keys := DeriveKeys(testPass, remote.salt)
	st, err := loadState(stateA, keys)
	if err != nil || st.Version == 0 {
		t.Fatalf("state version missing: %+v %v", st, err)
	}
	// Tamper manifest signature.
	orig := remote.manifest
	remote.manifest = orig[:len(orig)-3] + "abc"
	if _, err := Run(context.Background(), Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	remote.manifest = orig
	// Rollback: lower manifest version below last seen state.
	rows := make([]turso.Row, 0, len(remote.rows))
	for _, r := range remote.rows {
		rows = append(rows, r)
	}
	params := DefaultKDFParams()
	_, raw, err := buildManifest(keys, rows, 0, 1, keys.KDFDigest(remote.salt, params))
	if err != nil {
		t.Fatal(err)
	}
	remote.manifest = raw
	if _, err := Run(context.Background(), Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}); err == nil || !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("rollback err = %v", err)
	}
	// Missing manifest with rows is rejected.
	remote.manifest = ""
	if _, err := Run(context.Background(), Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatalf("missing manifest err = %v", err)
	}
}

func TestMissingManifestAfterSyncDoesNotWipeLocal(t *testing.T) {
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "secret"}})
	remote := newFakeRemote()
	stateA := t.TempDir() + "/a.json"
	run(t, a, remote, stateA)
	// Attacker with DB write deletes all rows and the manifest.
	remote.rows = map[string]turso.Row{}
	remote.manifest = ""
	_, err := Run(context.Background(), Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA})
	if err == nil || !strings.Contains(err.Error(), "manifest missing") {
		t.Fatalf("err = %v, want manifest missing", err)
	}
	got, lerr := a.Load(context.Background(), "dev")
	if lerr != nil || got.Keys["A"] != "secret" {
		t.Fatalf("local data wiped: %+v %v", got, lerr)
	}
}

func TestStateFileTamperRejected(t *testing.T) {
	a := store.NewMemory()
	_ = a.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	remote := newFakeRemote()
	stateA := t.TempDir() + "/a.json"
	run(t, a, remote, stateA)
	data, _ := os.ReadFile(stateA)
	tampered := strings.Replace(string(data), `"version": 1`, `"version": 0`, 1)
	if tampered == string(data) {
		t.Fatalf("version not found in state: %s", data)
	}
	_ = os.WriteFile(stateA, []byte(tampered), 0o600)
	if _, err := Run(context.Background(), Options{Store: a, Remote: remote, Passphrase: testPass, DeviceID: "dev1", StatePath: stateA}); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("tampered state err = %v", err)
	}
}

func TestWeakKDFParamsRejected(t *testing.T) {
	for _, raw := range []string{
		`{"version":1,"algo":"argon2id","time":1,"memory_kib":65536,"threads":1,"keylen":32}`,
		`{"version":1,"algo":"argon2id","time":3,"memory_kib":1048576,"threads":8,"keylen":32}`,
		`{"version":2,"algo":"argon2id","time":3,"memory_kib":65536,"threads":1,"keylen":32}`,
	} {
		if _, err := ParseKDFParams(raw); err == nil {
			t.Errorf("ParseKDFParams(%s) accepted", raw)
		}
	}
	if _, err := DeriveKeysWith("correct horse battery staple", []byte("short"), DefaultKDFParams()); err == nil {
		t.Fatal("short salt accepted")
	}
}
