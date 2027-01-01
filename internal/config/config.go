// Package config loads and saves envbind's optional user configuration.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fazaimron27/envbind/internal/binding"
)

// Config is the user-editable configuration. Zero values mean "use built-in".
type Config struct {
	DefaultBinding string `json:"default_binding"`
	Shell          string `json:"shell"`
	KeyringService string `json:"keyring_service"`
}

// Defaults returns the built-in configuration.
func Defaults() Config {
	return Config{KeyringService: "envbind"}
}

// Path returns the config file path. ENVBIND_CONFIG overrides the default
// $XDG_CONFIG_HOME/envbind/config.json (or ~/.config/envbind/config.json).
func Path(getenv func(string) string) (string, error) {
	if p := strings.TrimSpace(getenv("ENVBIND_CONFIG")); p != "" {
		return p, nil
	}
	dir := strings.TrimSpace(getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		home := strings.TrimSpace(getenv("HOME"))
		if home == "" {
			return "", errors.New("cannot locate config: HOME is not set")
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "envbind", "config.json"), nil
}

var serviceRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Validate checks field values against envbind's rules.
func Validate(c Config) error {
	if strings.TrimSpace(c.KeyringService) == "" {
		return errors.New("keyring_service must not be empty")
	}
	if !serviceRe.MatchString(c.KeyringService) {
		return fmt.Errorf("keyring_service %q must match [A-Za-z0-9][A-Za-z0-9._-]{0,63}", c.KeyringService)
	}
	if c.DefaultBinding != "" {
		if err := binding.ValidateName(c.DefaultBinding); err != nil {
			return fmt.Errorf("default_binding: %w", err)
		}
	}
	if strings.ContainsAny(c.Shell, "\x00\n\r") {
		return errors.New("shell must not contain NUL or newlines")
	}
	if c.Shell != "" && !filepath.IsAbs(c.Shell) {
		return fmt.Errorf("shell must be an absolute path: %q", c.Shell)
	}
	return nil
}

// Load reads the config file. A missing file returns Defaults and a nil error.
func Load(getenv func(string) string) (Config, string, error) {
	path, err := Path(getenv)
	if err != nil {
		return Defaults(), "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Defaults(), path, nil
		}
		return Defaults(), path, err
	}
	cfg := Defaults()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Defaults(), path, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Defaults(), path, fmt.Errorf("parse %s: trailing data", path)
	}
	if strings.TrimSpace(cfg.KeyringService) == "" {
		cfg.KeyringService = Defaults().KeyringService
	}
	if err := Validate(cfg); err != nil {
		return Defaults(), path, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, path, nil
}

// Save writes cfg as indented JSON atomically with owner-only permissions.
func Save(path string, cfg Config) error {
	return save(path, cfg, false)
}

// SaveExclusive writes cfg only if path does not already exist.
func SaveExclusive(path string, cfg Config) error {
	return save(path, cfg, true)
}

func save(path string, cfg Config, exclusive bool) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if exclusive {
		return writeExclusive(path, data)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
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

// fieldKeys lists the settable keys in display order.
var fieldKeys = []string{"default_binding", "shell", "keyring_service"}

// Field returns the value of a known config key.
func Field(c Config, key string) (string, error) {
	switch key {
	case "default_binding":
		return c.DefaultBinding, nil
	case "shell":
		return c.Shell, nil
	case "keyring_service":
		return c.KeyringService, nil
	default:
		return "", fmt.Errorf("unknown config key %q (valid: %s)", key, strings.Join(fieldKeys, ", "))
	}
}

// Set applies key=value to cfg, rejecting unknown keys and invalid values.
func Set(cfg *Config, key, value string) error {
	switch key {
	case "default_binding":
		cfg.DefaultBinding = value
	case "shell":
		cfg.Shell = value
	case "keyring_service":
		cfg.KeyringService = value
	default:
		return fmt.Errorf("unknown config key %q (valid: %s)", key, strings.Join(fieldKeys, ", "))
	}
	return Validate(*cfg)
}

func writeExclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("config already exists: %s", path)
		}
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}
