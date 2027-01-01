package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/fazaimron27/envbind/internal/config"
	"github.com/fazaimron27/envbind/internal/inject"
	"github.com/fazaimron27/envbind/internal/profile"
	"github.com/fazaimron27/envbind/internal/shell"
	"github.com/fazaimron27/envbind/internal/store"
)

type exitCoder interface{ ExitCode() int }

func spawnErr(err error, deps Deps) int {
	var ec exitCoder
	if errors.As(err, &ec) {
		return ec.ExitCode()
	}
	fmt.Fprintln(deps.Stderr, err)
	return 1
}

func newFlagSet(name string, deps Deps) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	return fs
}

func currentShell(deps Deps) string {
	if s := deps.Config.Shell; s != "" {
		return s
	}
	if s := deps.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}

func resolveName(deps Deps, given string) (string, error) {
	if given != "" {
		return given, nil
	}
	if d := deps.Config.DefaultEnvironment; d != "" {
		return d, nil
	}
	return "", errors.New("no environment name given and no default_environment set (try: envbind config set default_environment NAME)")
}

func cmdVault(args []string, deps Deps) int {
	if len(args) != 0 {
		fmt.Fprintln(deps.Stderr, "usage: envbind vault")
		return 2
	}
	names, err := deps.Store.List(context.Background())
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	for _, n := range names {
		fmt.Fprintln(deps.Stdout, n)
	}
	return 0
}

func cmdStash(args []string, deps Deps) int {
	if len(args) < 2 {
		fmt.Fprintln(deps.Stderr, "usage: envbind stash NAME KEY=VALUE...")
		return 2
	}
	ctx := context.Background()
	name := args[0]
	env, err := deps.Store.Load(ctx, name)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		env = profile.Environment{Name: name, Vars: map[string]string{}}
	}
	if env.Vars == nil {
		env.Vars = map[string]string{}
	}
	for _, pair := range args[1:] {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			fmt.Fprintf(deps.Stderr, "invalid assignment %q, want KEY=VALUE\n", pair)
			return 2
		}
		env.Vars[k] = v
	}
	if err := deps.Store.Save(ctx, env); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	return 0
}

func cmdDrop(args []string, deps Deps) int {
	if len(args) != 2 {
		fmt.Fprintln(deps.Stderr, "usage: envbind drop NAME KEY")
		return 2
	}
	ctx := context.Background()
	env, err := deps.Store.Load(ctx, args[0])
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	delete(env.Vars, args[1])
	if err := deps.Store.Save(ctx, env); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	return 0
}

func cmdBurn(args []string, deps Deps) int {
	if len(args) != 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind burn NAME")
		return 2
	}
	if err := deps.Store.Delete(context.Background(), args[0]); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	return 0
}

func cmdArm(args []string, deps Deps) int {
	fs := newFlagSet("arm", deps)
	shellPath := fs.String("shell", "", "target shell path (default: $SHELL)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind arm [--shell PATH] [NAME]")
		return 2
	}
	name, err := resolveName(deps, fs.Arg(0))
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	env, err := deps.Store.Load(context.Background(), name)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "load %q: %v\n", name, err)
		return 1
	}
	target := *shellPath
	if target == "" {
		target = currentShell(deps)
	}
	dialect, err := shell.Detect(target)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	out, err := shell.Render(dialect, env.Vars)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	fmt.Fprint(deps.Stdout, out)
	return 0
}

func cmdDeploy(args []string, deps Deps) int {
	if len(args) > 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind deploy [NAME]")
		return 2
	}
	name, err := resolveName(deps, firstOrEmpty(args))
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	env, err := deps.Store.Load(context.Background(), name)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "load %q: %v\n", name, err)
		return 1
	}
	envSlice, err := inject.Build(os.Environ(), env.Vars)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	cmd := exec.Command(currentShell(deps), "-i")
	cmd.Env = envSlice
	cmd.Stdin = deps.Stdin
	cmd.Stdout = deps.Stdout
	cmd.Stderr = deps.Stderr
	if err := deps.Spawn(cmd); err != nil {
		return spawnErr(err, deps)
	}
	return 0
}

func firstOrEmpty(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func cmdExec(args []string, deps Deps) int {
	if len(args) < 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind exec [NAME] -- cmd [args...]")
		return 2
	}
	given := ""
	cmdArgs := args
	if args[0] != "--" {
		given = args[0]
		cmdArgs = args[1:]
	}
	if len(cmdArgs) > 0 && cmdArgs[0] == "--" {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) == 0 {
		fmt.Fprintln(deps.Stderr, "usage: envbind exec [NAME] -- cmd [args...]")
		return 2
	}
	name, err := resolveName(deps, given)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	env, err := deps.Store.Load(context.Background(), name)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "load %q: %v\n", name, err)
		return 1
	}
	envSlice, err := inject.Build(os.Environ(), env.Vars)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Env = envSlice
	cmd.Stdin = deps.Stdin
	cmd.Stdout = deps.Stdout
	cmd.Stderr = deps.Stderr
	if err := deps.Spawn(cmd); err != nil {
		return spawnErr(err, deps)
	}
	return 0
}

func cmdConfig(args []string, deps Deps) int {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "", "show":
		cfg, path, err := config.Load(deps.Getenv)
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintf(deps.Stdout, "%s\n", path)
		out, _ := jsonMarshalIndent(cfg)
		fmt.Fprint(deps.Stdout, out)
		return 0
	case "init":
		path, err := config.Path(deps.Getenv)
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintf(deps.Stderr, "config already exists: %s\n", path)
			return 1
		}
		if err := config.Save(path, config.Defaults()); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintf(deps.Stdout, "wrote %s\n", path)
		return 0
	case "set":
		if len(args) != 3 {
			fmt.Fprintln(deps.Stderr, "usage: envbind config set KEY VALUE")
			return 2
		}
		cfg, path, err := config.Load(deps.Getenv)
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		if err := config.Set(&cfg, args[1], args[2]); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 2
		}
		if err := config.Save(path, cfg); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintf(deps.Stdout, "%s = %s\n", args[1], args[2])
		return 0
	case "get":
		if len(args) != 2 {
			fmt.Fprintln(deps.Stderr, "usage: envbind config get KEY")
			return 2
		}
		cfg, _, err := config.Load(deps.Getenv)
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		switch args[1] {
		case "default_environment":
			fmt.Fprintln(deps.Stdout, cfg.DefaultEnvironment)
		case "shell":
			fmt.Fprintln(deps.Stdout, cfg.Shell)
		case "keyring_service":
			fmt.Fprintln(deps.Stdout, cfg.KeyringService)
		default:
			fmt.Fprintf(deps.Stderr, "unknown config key %q\n", args[1])
			return 2
		}
		return 0
	default:
		fmt.Fprintf(deps.Stderr, "unknown config command %q (use show, init, set, get)\n", sub)
		return 2
	}
}

func jsonMarshalIndent(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}
