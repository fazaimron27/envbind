package cli

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/turso"
	"github.com/zalando/go-keyring"
)

type cliFakeRemote struct {
	rows     map[string]turso.Row
	manifest string
}

func (f *cliFakeRemote) EnsureSchema(context.Context) error { return nil }
func (f *cliFakeRemote) EnsureKDF(_ context.Context, defaultParams string) ([]byte, string, error) {
	return []byte("0123456789abcdef"), defaultParams, nil
}
func (f *cliFakeRemote) ReadKDF(context.Context) ([]byte, string, bool, error) {
	return []byte("0123456789abcdef"), "", true, nil
}
func (f *cliFakeRemote) FetchRows(context.Context) ([]turso.Row, error) {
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
func (f *cliFakeRemote) UpsertRows(_ context.Context, rows []turso.Row) error {
	if f.rows == nil {
		f.rows = map[string]turso.Row{}
	}
	for _, r := range rows {
		f.rows[r.ID] = r
	}
	return nil
}
func (f *cliFakeRemote) DeleteRows(_ context.Context, ids []string) error {
	for _, id := range ids {
		delete(f.rows, id)
	}
	return nil
}
func (f *cliFakeRemote) PurgeTombstones(context.Context) (int64, error) { return 0, nil }
func (f *cliFakeRemote) ReadManifest(context.Context) (string, bool, error) {
	return f.manifest, f.manifest != "", nil
}
func (f *cliFakeRemote) WriteManifest(_ context.Context, raw string) error {
	f.manifest = raw
	return nil
}
func (f *cliFakeRemote) Commit(_ context.Context, rows []turso.Row, deleteIDs []string, purge bool, manifestRaw string, expectedVersion int64) error {
	if f.rows == nil {
		f.rows = map[string]turso.Row{}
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
	return nil
}

func syncDeps(t *testing.T) (Deps, *cliFakeRemote) {
	t.Helper()
	deps, _, _ := testDeps()
	fake := &cliFakeRemote{rows: map[string]turso.Row{}}
	env := map[string]string{
		"TURSO_DATABASE_URL": "libsql://db.turso.io",
		"TURSO_AUTH_TOKEN":   "tok",
		"ENVBIND_SYNC_KEY":   "correct horse battery",
		"ENVBIND_DEVICE_ID":  "dev1",
		"XDG_CACHE_HOME":     t.TempDir(),
	}
	deps.Getenv = func(k string) string { return env[k] }
	deps.SyncRemote = fake
	if err := deps.Store.Save(context.Background(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}); err != nil {
		t.Fatal(err)
	}
	return deps, fake
}

func TestSyncCommandAndStatus(t *testing.T) {
	deps, fake := syncDeps(t)
	var stdout, stderr strings.Builder
	deps.Stdout, deps.Stderr = &stdout, &stderr
	if code := Run([]string{"sync"}, deps); code != 0 {
		t.Fatalf("sync code = %d stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "pushed=1") || len(fake.rows) != 1 {
		t.Fatalf("stdout = %q rows = %d", stdout.String(), len(fake.rows))
	}
	stdout.Reset()
	if code := Run([]string{"sync", "status"}, deps); code != 0 {
		t.Fatalf("status code = %d stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "local=1 remote=1") || !strings.Contains(stdout.String(), "unchanged=1") {
		t.Fatalf("status stdout = %q", stdout.String())
	}
}

func TestSyncConfigErrors(t *testing.T) {
	deps, _, _ := testDeps()
	deps.Stdout, deps.Stderr = &strings.Builder{}, &strings.Builder{}
	if code := Run([]string{"sync"}, deps); code != 1 {
		t.Fatalf("missing env code = %d, want 1", code)
	}
	env := map[string]string{
		"TURSO_DATABASE_URL": "https://db.turso.io",
		"TURSO_AUTH_TOKEN":   "tok",
		"XDG_CACHE_HOME":     t.TempDir(),
	}
	deps.Getenv = func(k string) string { return env[k] }
	if code := Run([]string{"sync"}, deps); code != 1 {
		t.Fatalf("missing passphrase code = %d, want 1", code)
	}
	if code := Run([]string{"sync", "--bogus"}, deps); code != 2 {
		t.Fatalf("bad arg code = %d, want 2", code)
	}
	if code := Run([]string{"sync", "--prefer-local", "--prefer-remote"}, deps); code != 2 {
		t.Fatalf("both flags code = %d, want 2", code)
	}
}

func (f *cliFakeRemote) PurgeCount() int64 { return 0 }

func TestSyncPassphraseSetClearAndKeyringFallback(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockRestore()
	deps, fake := syncDeps(t)
	var stdout, stderr strings.Builder
	deps.Stdout, deps.Stderr = &stdout, &stderr
	// Store passphrase in keyring via command.
	if code := Run([]string{"sync", "passphrase", "set"}, deps); code != 0 {
		t.Fatalf("set code=%d stderr=%q", code, stderr.String())
	}
	// Remove env var so sync must use the keyring-stored passphrase.
	env := map[string]string{
		"TURSO_DATABASE_URL": "libsql://db.turso.io",
		"TURSO_AUTH_TOKEN":   "tok",
		"ENVBIND_DEVICE_ID":  "dev1",
		"XDG_CACHE_HOME":     t.TempDir(),
	}
	deps.Getenv = func(k string) string { return env[k] }
	stdout.Reset()
	if code := Run([]string{"sync"}, deps); code != 0 {
		t.Fatalf("sync via keyring passphrase code=%d stderr=%q", code, stderr.String())
	}
	if len(fake.rows) != 1 {
		t.Fatalf("rows = %d", len(fake.rows))
	}
	if code := Run([]string{"sync", "passphrase", "clear"}, deps); code != 0 {
		t.Fatalf("clear code=%d stderr=%q", code, stderr.String())
	}
	if code := Run([]string{"sync", "status"}, deps); code != 1 {
		t.Fatalf("status after clear code=%d, want 1", code)
	}
}

func TestSyncRekeyAndPurgeCommands(t *testing.T) {
	deps, fake := syncDeps(t)
	var stdout, stderr strings.Builder
	deps.Stdout, deps.Stderr = &stdout, &stderr
	if code := Run([]string{"sync"}, deps); code != 0 {
		t.Fatalf("initial sync code=%d stderr=%q", code, stderr.String())
	}
	env := map[string]string{
		"TURSO_DATABASE_URL":   "libsql://db.turso.io",
		"TURSO_AUTH_TOKEN":     "tok",
		"ENVBIND_SYNC_KEY":     "correct horse battery",
		"ENVBIND_SYNC_NEW_KEY": "new correct horse battery",
		"ENVBIND_DEVICE_ID":    "dev1",
		"XDG_CACHE_HOME":       deps.Getenv("XDG_CACHE_HOME"),
	}
	deps.Getenv = func(k string) string { return env[k] }
	stdout.Reset()
	if code := Run([]string{"sync", "rekey"}, deps); code != 0 {
		t.Fatalf("rekey code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "rekeyed 1 rows") || len(fake.rows) != 1 {
		t.Fatalf("rekey stdout=%q rows=%d", stdout.String(), len(fake.rows))
	}
	// Tombstone purge command.
	_ = deps.Store.Update(context.Background(), "dev", func(b *binding.Binding, _ bool) error {
		delete(b.Keys, "A")
		return nil
	})
	env["ENVBIND_SYNC_KEY"] = env["ENVBIND_SYNC_NEW_KEY"]
	stdout.Reset()
	if code := Run([]string{"sync"}, deps); code != 0 {
		t.Fatalf("delete sync code=%d stderr=%q", code, stderr.String())
	}
	if code := Run([]string{"sync", "purge"}, deps); code != 0 {
		t.Fatalf("purge code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "purged") {
		t.Fatalf("purge stdout=%q", stdout.String())
	}
}
