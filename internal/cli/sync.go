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
)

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

// syncOptions builds the shared sync options from deps and environment.
func syncOptions(deps Deps) (sync.Options, error) {
	cfg, err := turso.ResolveConfig(deps.Getenv)
	if err != nil {
		return sync.Options{}, err
	}
	passphrase := deps.Getenv("ENVBIND_SYNC_KEY")
	if passphrase == "" {
		return sync.Options{}, errors.New("ENVBIND_SYNC_KEY is not set")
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
	opts, err := syncOptions(deps)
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
