package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/config"
	"github.com/fazaimron27/envbind/internal/inject"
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

func shellPath(deps Deps) string {
	return shell.ResolvePath(deps.Config.Shell, deps.Getenv("SHELL"))
}

func resolveName(deps Deps, given string) (string, error) {
	if given != "" {
		return given, nil
	}
	if d := deps.Config.DefaultBinding; d != "" {
		return d, nil
	}
	return "", errors.New("no binding name given and no default_binding set (try: envbind config set default_binding NAME)")
}

func loadBinding(deps Deps, name string) (binding.Binding, int) {
	ctx, cancel := store.WithTimeout()
	defer cancel()
	b, err := deps.Store.Load(ctx, name)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "load %q: %v\n", name, err)
		return binding.Binding{}, 1
	}
	return b, 0
}

func buildEnv(deps Deps, b binding.Binding) ([]string, int) {
	env, err := inject.Build(os.Environ(), b.Keys)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return nil, 1
	}
	return env, 0
}

func runWithEnv(deps Deps, cmd *exec.Cmd, env []string) int {
	cmd.Env = env
	cmd.Stdin = deps.Stdin
	cmd.Stdout = deps.Stdout
	cmd.Stderr = deps.Stderr
	if err := deps.Spawn(cmd); err != nil {
		return spawnErr(err, deps)
	}
	return 0
}

func cmdVault(args []string, deps Deps) int {
	if len(args) != 0 {
		fmt.Fprintln(deps.Stderr, "usage: envbind vault")
		return 2
	}
	ctx, cancel := store.WithTimeout()
	defer cancel()
	names, err := deps.Store.List(ctx)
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
	name := args[0]
	if err := binding.ValidateName(name); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	updates := make(map[string]string, len(args)-1)
	for _, pair := range args[1:] {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			fmt.Fprintf(deps.Stderr, "invalid assignment %q, want KEY=VALUE\n", pair)
			return 2
		}
		if err := binding.ValidateKey(k); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 2
		}
		if err := binding.ValidateValue(v); err != nil {
			fmt.Fprintf(deps.Stderr, "%v (key %q)\n", err, k)
			return 2
		}
		updates[k] = v
	}
	ctx, cancel := store.WithTimeout()
	defer cancel()
	if err := deps.Store.Update(ctx, name, func(b *binding.Binding, _ bool) error {
		if b.Keys == nil {
			b.Keys = map[string]string{}
		}
		for k, v := range updates {
			b.Keys[k] = v
		}
		return nil
	}); err != nil {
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
	if err := binding.ValidateKey(args[1]); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	ctx, cancel := store.WithTimeout()
	defer cancel()
	err := deps.Store.Update(ctx, args[0], func(b *binding.Binding, existed bool) error {
		if !existed {
			return store.ErrNotFound
		}
		if _, ok := b.Keys[args[1]]; !ok {
			return fmt.Errorf("key %q not found in %q", args[1], args[0])
		}
		delete(b.Keys, args[1])
		return nil
	})
	if err != nil {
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
	ctx, cancel := store.WithTimeout()
	defer cancel()
	if err := deps.Store.Delete(ctx, args[0]); err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	return 0
}

func cmdArm(args []string, deps Deps) int {
	var name, shellOverride string
	parseErr := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--shell":
			if i+1 >= len(args) {
				parseErr = "--shell needs a path"
				break
			}
			i++
			shellOverride = args[i]
			if shellOverride == "" {
				parseErr = "--shell needs a path"
			}
		case strings.HasPrefix(a, "--shell="):
			shellOverride = strings.TrimPrefix(a, "--shell=")
			if shellOverride == "" {
				parseErr = "--shell needs a path"
			}
		case a == "-h" || a == "--help":
			fmt.Fprintln(deps.Stderr, "usage: envbind arm [--shell PATH] [NAME]")
			return 2
		case strings.HasPrefix(a, "-"):
			parseErr = fmt.Sprintf("unknown flag %q", a)
		default:
			if name != "" {
				parseErr = "too many names"
				break
			}
			name = a
		}
		if parseErr != "" {
			break
		}
	}
	if parseErr != "" {
		fmt.Fprintf(deps.Stderr, "%s\nusage: envbind arm [--shell PATH] [NAME]\n", parseErr)
		return 2
	}
	resolved, err := resolveName(deps, name)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	b, code := loadBinding(deps, resolved)
	if code != 0 {
		return code
	}
	target := shell.ResolvePath(shellOverride, shellPath(deps))
	dialect, err := shell.Detect(target)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	out, err := shell.Render(dialect, b.Keys)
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
	b, code := loadBinding(deps, name)
	if code != 0 {
		return code
	}
	env, code := buildEnv(deps, b)
	if code != 0 {
		return code
	}
	target := shellPath(deps)
	resolved, err := exec.LookPath(target)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "shell %q: %v\n", target, err)
		return 1
	}
	return runWithEnv(deps, exec.Command(resolved, "-i"), env)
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
		if strings.HasPrefix(args[0], "-") {
			fmt.Fprintln(deps.Stderr, "usage: envbind exec [NAME] -- cmd [args...]")
			return 2
		}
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
	b, code := loadBinding(deps, name)
	if code != 0 {
		return code
	}
	env, code := buildEnv(deps, b)
	if code != 0 {
		return code
	}
	return runWithEnv(deps, exec.Command(cmdArgs[0], cmdArgs[1:]...), env)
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
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintf(deps.Stdout, "%s\n%s\n", path, data)
		return 0
	case "init":
		path, err := config.Path(deps.Getenv)
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		if err := config.SaveExclusive(path, config.Defaults()); err != nil {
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
		val, err := config.Field(cfg, args[1])
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 2
		}
		fmt.Fprintln(deps.Stdout, val)
		return 0
	default:
		fmt.Fprintf(deps.Stderr, "unknown config command %q (use show, init, set, get)\n", sub)
		return 2
	}
}

// cmdDirenv prints POSIX shell code for use in a direnv .envrc. direnv
// evaluates .envrc files with Bash, so the output ignores config.shell and
// $SHELL and always uses POSIX export syntax.
func cmdDirenv(args []string, deps Deps) int {
	if len(args) > 1 {
		fmt.Fprintln(deps.Stderr, "usage: envbind direnv [NAME]")
		return 2
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	if strings.HasPrefix(name, "-") {
		fmt.Fprintln(deps.Stderr, "usage: envbind direnv [NAME]")
		return 2
	}
	resolved, err := resolveName(deps, name)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	b, code := loadBinding(deps, resolved)
	if code != 0 {
		return code
	}
	out, err := shell.Render(shell.POSIX, b.Keys)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	fmt.Fprint(deps.Stdout, out)
	return 0
}
