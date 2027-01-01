package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestPathXDGAndHome(t *testing.T) {
	p, err := Path(envFrom(map[string]string{"XDG_CONFIG_HOME": "/x/cfg"}))
	if err != nil || p != "/x/cfg/envbind/config.json" {
		t.Fatalf("path = %q, err = %v", p, err)
	}
	p, err = Path(envFrom(map[string]string{"HOME": "/home/u"}))
	if err != nil || p != "/home/u/.config/envbind/config.json" {
		t.Fatalf("path = %q, err = %v", p, err)
	}
	p, err = Path(envFrom(map[string]string{"ENVBIND_CONFIG": "/custom/c.json"}))
	if err != nil || p != "/custom/c.json" {
		t.Fatalf("override path = %q, err = %v", p, err)
	}
}

func TestLoadMissingReturnsDefaults(t *testing.T) {
	dir := t.TempDir()
	env := envFrom(map[string]string{"ENVBIND_CONFIG": filepath.Join(dir, "nope.json")})
	cfg, _, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg != Defaults() || cfg.KeyringService != "envbind" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestSaveLoadRoundTripAndSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	env := envFrom(map[string]string{"ENVBIND_CONFIG": path})
	cfg := Defaults()
	if err := Set(&cfg, "default_binding", "dev"); err != nil {
		t.Fatal(err)
	}
	if err := Set(&cfg, "shell", "/usr/bin/fish"); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm = %o, want 600", perm)
	}
	loaded, _, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	if loaded != cfg {
		t.Fatalf("loaded = %+v, want %+v", loaded, cfg)
	}
}

func TestSetRejectsUnknownAndInvalid(t *testing.T) {
	cfg := Defaults()
	if err := Set(&cfg, "nope", "x"); err == nil || !strings.Contains(err.Error(), "unknown config key") {
		t.Fatalf("err = %v", err)
	}
	if err := Set(&cfg, "default_binding", "bad name"); err == nil {
		t.Fatal("want error for invalid binding name")
	}
	if err := Set(&cfg, "keyring_service", ""); err == nil {
		t.Fatal("want error for empty keyring_service")
	}
	if err := Set(&cfg, "shell", "fish"); err == nil {
		t.Fatal("want error for relative shell path")
	}
}

func TestLoadRejectsBadJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(envFrom(map[string]string{"ENVBIND_CONFIG": path}))
	if err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"default_bindng":"dev"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(envFrom(map[string]string{"ENVBIND_CONFIG": path})); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("err = %v, want unknown field error", err)
	}
}

func TestSetRejectsInvalidKeyringService(t *testing.T) {
	cfg := Defaults()
	if err := Set(&cfg, "keyring_service", "../evil"); err == nil {
		t.Fatal("want error for path-like keyring_service")
	}
}
