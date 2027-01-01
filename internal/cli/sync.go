package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/fazaimron27/envbind/internal/sync"
	"github.com/fazaimron27/envbind/internal/turso"
	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const passphraseUser = "sync-passphrase"

func keyringService(deps Deps) string {
	if svc := deps.Config.KeyringService; svc != "" {
		return svc
	}
	return "envbind"
}

const syncTimeout = 60 * time.Second

func deviceID(deps Deps) string {
	if id := strings.TrimSpace(deps.Getenv("ENVBIND_DEVICE_ID")); id != "" {
		return id
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "unknown"
}

func promptSecret(deps Deps, label string) (string, error) {
	f, ok := deps.Stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", fmt.Errorf("%s not set and no terminal available to prompt", label)
	}
	fmt.Fprintf(deps.Stderr, "%s: ", label)
	b, err := term.ReadPassword(int(f.Fd()))
	fmt.Fprintln(deps.Stderr)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// syncPassphrase resolves the sync passphrase from ENVBIND_SYNC_KEY, the OS
// keyring, or (when allowPrompt) an interactive terminal prompt.
func syncPassphrase(deps Deps, allowPrompt bool) (string, error) {
	if p := deps.Getenv("ENVBIND_SYNC_KEY"); p != "" {
		return p, nil
	}
	if p, err := keyring.Get(keyringService(deps), passphraseUser); err == nil && p != "" {
		return p, nil
	}
	if allowPrompt {
		if p, err := promptSecret(deps, "Sync passphrase"); err == nil && p != "" {
			return p, nil
		}
	}
	return "", errors.New("sync passphrase not set: set ENVBIND_SYNC_KEY, run `envbind sync passphrase set`, or enter it at the prompt")
}

// syncOptions builds the shared sync options from deps and environment.
func syncOptions(deps Deps, allowPrompt bool) (sync.Options, error) {
	cfg, err := turso.ResolveConfig(deps.Getenv)
	if err != nil {
		return sync.Options{}, err
	}
	passphrase, err := syncPassphrase(deps, allowPrompt)
	if err != nil {
		return sync.Options{}, err
	}
	statePath, err := sync.DefaultStatePath(deps.Getenv, cfg.URL)
	if err != nil {
		return sync.Options{}, err
	}
	remote := deps.SyncRemote
	if remote == nil {
		remote = turso.NewClient(cfg)
	}
	return sync.Options{
		Store:      deps.Store,
		Remote:     remote,
		Passphrase: passphrase,
		DeviceID:   deviceID(deps),
		StatePath:  statePath,
	}, nil
}

func cmdSync(args []string, deps Deps) int {
	if len(args) > 0 {
		switch args[0] {
		case "passphrase":
			return cmdSyncPassphrase(args[1:], deps)
		case "rekey":
			return cmdSyncRekey(args[1:], deps)
		case "purge":
			return cmdSyncPurge(args[1:], deps)
		}
	}
	status := false
	preferLocal := false
	preferRemote := false
	for _, a := range args {
		switch a {
		case "status":
			status = true
		case "--prefer-local":
			preferLocal = true
		case "--prefer-remote":
			preferRemote = true
		case "-h", "--help":
			fmt.Fprintln(deps.Stderr, "usage: envbind sync [status] [--prefer-local|--prefer-remote]")
			return 2
		default:
			fmt.Fprintf(deps.Stderr, "unknown sync argument %q\nusage: envbind sync [status] [--prefer-local|--prefer-remote]\n", a)
			return 2
		}
	}
	if preferLocal && preferRemote {
		fmt.Fprintln(deps.Stderr, "--prefer-local and --prefer-remote are mutually exclusive")
		return 2
	}
	opts, err := syncOptions(deps, true)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	opts.PreferLocal = preferLocal
	opts.PreferRemote = preferRemote
	opts.DryRun = status
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	res, err := sync.Run(ctx, opts)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	if status {
		fmt.Fprintf(deps.Stdout, "local=%d remote=%d to_push=%d to_pull=%d unchanged=%d conflicts=%d initialized=%t\n",
			res.LocalRows, res.RemoteRows, res.Pushed, res.Pulled, res.Unchanged, len(res.Conflicts), res.RemoteInitialized)
		for _, c := range res.Conflicts {
			fmt.Fprintf(deps.Stdout, "conflict: %s\n", c)
		}
		return 0
	}
	fmt.Fprintf(deps.Stdout, "synced: pushed=%d pulled=%d unchanged=%d conflicts=%d\n",
		res.Pushed, res.Pulled, res.Unchanged, len(res.Conflicts))
	for _, c := range res.Conflicts {
		fmt.Fprintf(deps.Stderr, "conflict: %s\n", c)
	}
	if len(res.Conflicts) > 0 && !preferLocal && !preferRemote {
		fmt.Fprintln(deps.Stderr, "resolve conflicts by re-running with --prefer-local or --prefer-remote")
		return 1
	}
	return 0
}

func cmdSyncPassphrase(args []string, deps Deps) int {
	if len(args) != 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind sync passphrase set|clear")
		return 2
	}
	switch args[0] {
	case "set":
		p := deps.Getenv("ENVBIND_SYNC_KEY")
		if p == "" {
			var err error
			p, err = promptSecret(deps, "New sync passphrase")
			if err != nil {
				fmt.Fprintln(deps.Stderr, err)
				return 1
			}
		}
		if len([]rune(p)) < 12 {
			fmt.Fprintln(deps.Stderr, "sync passphrase must be at least 12 characters")
			return 1
		}
		if err := keyring.Set(keyringService(deps), passphraseUser, p); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintln(deps.Stdout, "sync passphrase stored in keyring")
		return 0
	case "clear":
		if err := keyring.Delete(keyringService(deps), passphraseUser); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintln(deps.Stdout, "sync passphrase removed from keyring")
		return 0
	default:
		fmt.Fprintln(deps.Stderr, "usage: envbind sync passphrase set|clear")
		return 2
	}
}

func cmdSyncRekey(args []string, deps Deps) int {
	if len(args) != 0 {
		fmt.Fprintln(deps.Stderr, "usage: envbind sync rekey")
		return 2
	}
	opts, err := syncOptions(deps, true)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	newPass := deps.Getenv("ENVBIND_SYNC_NEW_KEY")
	if newPass == "" {
		newPass, err = promptSecret(deps, "New sync passphrase")
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	n, err := sync.Rekey(ctx, opts, newPass)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	fmt.Fprintf(deps.Stdout, "rekeyed %d rows; use the new passphrase on other devices\n", n)
	return 0
}

func cmdSyncPurge(args []string, deps Deps) int {
	if len(args) != 0 {
		fmt.Fprintln(deps.Stderr, "usage: envbind sync purge")
		return 2
	}
	opts, err := syncOptions(deps, true)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	n, err := sync.Purge(ctx, opts)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	fmt.Fprintf(deps.Stdout, "purged %d tombstones\n", n)
	return 0
}
