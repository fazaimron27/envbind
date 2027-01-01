package cli

import (
	"io"
	"os"
	"os/exec"

	"github.com/fazaimron27/envbind/internal/config"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/tui"
)

// Deps is the set of external dependencies for CLI commands.
type Deps struct {
	Store          store.Store
	TUI            func(store.Store) error
	Getenv         func(string) string
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Spawn          func(*exec.Cmd) error
	Config         config.Config
}

// DefaultDeps wires real OS dependencies, loading config from disk.
func DefaultDeps() (Deps, error) {
	cfg, _, err := config.Load(os.Getenv)
	if err != nil {
		return Deps{}, err
	}
	return Deps{
		Store:  store.NewKeyring(cfg.KeyringService),
		TUI:    func(s store.Store) error { return tui.RunWithShell(s, cfg.Shell) },
		Getenv: os.Getenv,
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Spawn:  func(c *exec.Cmd) error { return c.Run() },
		Config: cfg,
	}, nil
}
