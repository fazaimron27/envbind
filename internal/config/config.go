// Package config loads and saves envbind's optional user configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fazaimron27/envbind/internal/profile"
)

// Config is the user-editable configuration. Zero values mean "use built-in".
type Config struct {
	DefaultEnvironment string `json:"default_environment"`
	Shell              string `json:"shell"`
	KeyringService     string `json:"keyring_service"`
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

// Validate checks field values against envbind's rules.
func Validate(c Config) error {
	if strings.TrimSpace(c.KeyringService) == "" {
		return errors.New("keyring_service must not be empty")
	}
	if c.DefaultEnvironment != "" {
		if err := profile.Validate(profile.Environment{Name: c.DefaultEnvironment}); err != nil {
			return fmt.Errorf("default_environment: %w", err)
		}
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
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Defaults(), path, fmt.Errorf("parse %s: %w", path, err)
	}
	if strings.TrimSpace(cfg.KeyringService) == "" {
		cfg.KeyringService = Defaults().KeyringService
	}
	if err := Validate(cfg); err != nil {
		return Defaults(), path, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, path, nil
}

// Save writes cfg as indented JSON with owner-only permissions.
func Save(path string, cfg Config) error {
	if err := Validate(cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

// FieldKeys lists the settable keys in display order.
var FieldKeys = []string{"default_environment", "shell", "keyring_service"}

// Set applies key=value to cfg, rejecting unknown keys and invalid values.
func Set(cfg *Config, key, value string) error {
	switch key {
	case "default_environment":
		cfg.DefaultEnvironment = value
	case "shell":
		cfg.Shell = value
	case "keyring_service":
		cfg.KeyringService = value
	default:
		return fmt.Errorf("unknown config key %q (valid: %s)", key, strings.Join(FieldKeys, ", "))
	}
	return Validate(*cfg)
}
