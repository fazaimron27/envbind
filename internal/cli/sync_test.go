package cli

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/turso"
)

type cliFakeRemote struct {
	rows map[string]turso.Row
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
