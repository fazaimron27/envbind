package cli

import (
	"context"
	"io"
	"os"
	"os/exec"

	"github.com/fazaimron27/envbind/internal/config"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/sync"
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
	SyncRemote     sync.Remote // nil uses the real Turso client
}

// DefaultDeps wires real OS dependencies, loading config from disk.
func DefaultDeps() (Deps, error) {
	cfg, _, err := config.Load(os.Getenv)
	if err != nil {
		return Deps{}, err
	}
	deps := Deps{
		Store:  store.NewKeyring(cfg.KeyringService),
		Getenv: os.Getenv,
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Spawn:  func(c *exec.Cmd) error { return c.Run() },
		Config: cfg,
	}
	deps.TUI = func(s store.Store) error {
		inner := deps
		inner.Store = s
		return tui.RunWithOptions(s, cfg.Shell, func(ctx context.Context, preferLocal, preferRemote bool) (sync.Result, error) {
			opts, err := syncOptions(inner, false)
			if err != nil {
				return sync.Result{}, err
			}
			opts.PreferLocal = preferLocal
			opts.PreferRemote = preferRemote
			return sync.Run(ctx, opts)
		})
	}
	return deps, nil
}
