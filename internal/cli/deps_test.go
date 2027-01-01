package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultDepsLoadsConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"default_binding":"dev","shell":"/usr/bin/fish","keyring_service":"envbind-test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENVBIND_CONFIG", path)
	deps, err := DefaultDeps()
	if err != nil {
		t.Fatal(err)
	}
	if deps.Config.DefaultBinding != "dev" || deps.Config.Shell != "/usr/bin/fish" || deps.Config.KeyringService != "envbind-test" {
		t.Fatalf("config = %+v", deps.Config)
	}
	if deps.TUI == nil || deps.Store == nil {
		t.Fatal("missing deps")
	}
}

func TestDefaultDepsRejectsBadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENVBIND_CONFIG", path)
	if _, err := DefaultDeps(); err == nil {
		t.Fatal("want config parse error")
	}
}
