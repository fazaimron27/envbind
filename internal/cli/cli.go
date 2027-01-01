package cli

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strings"
)

var releaseTagRe = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// Version is set at build time via -ldflags. It defaults to "dev".
var Version = "dev"

func versionString() string {
	if Version != "" && Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		v := strings.TrimSpace(info.Main.Version)
		if releaseTagRe.MatchString(v) {
			return strings.TrimPrefix(v, "v")
		}
	}
	return "dev"
}

const usage = `Usage: envbind [command]

Commands:
  vault   List every stored binding
  stash   Add or overwrite keys on a binding
  drop    Remove a key from a binding
  burn    Delete a binding from the vault
  arm     Print shell code to bind keys in the current shell
  deploy  Open a shell already carrying a binding
  exec    Run one command carrying a binding
  config  Show or change defaults (default_binding, shell, keyring_service)
  direnv  Print POSIX shell code for use inside a direnv .envrc
  sync    Sync bindings with an encrypted Turso database
  import  Load keys from a .env file into a binding
  export  Print a binding as dotenv or JSON

NAME defaults to config default_binding when omitted.
Run "envbind" with no command to open the TUI.
Run "envbind --version" to print the version.
`

// Run dispatches CLI args and returns the process exit code.
func Run(args []string, deps Deps) int {
	if len(args) == 0 {
		if deps.TUI == nil {
			fmt.Fprintln(deps.Stderr, "TUI not available")
			return 1
		}
		if err := deps.TUI(deps.Store); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		return 0
	}
	switch args[0] {
	case "--help", "-h", "help":
		fmt.Fprint(deps.Stdout, usage)
		return 0
	case "--version", "-v", "version":
		fmt.Fprintf(deps.Stdout, "envbind %s\n", versionString())
		return 0
	case "vault":
		return cmdVault(args[1:], deps)
	case "stash":
		return cmdStash(args[1:], deps)
	case "drop":
		return cmdDrop(args[1:], deps)
	case "burn":
		return cmdBurn(args[1:], deps)
	case "arm":
		return cmdArm(args[1:], deps)
	case "deploy":
		return cmdDeploy(args[1:], deps)
	case "exec":
		return cmdExec(args[1:], deps)
	case "config":
		return cmdConfig(args[1:], deps)
	case "direnv":
		return cmdDirenv(args[1:], deps)
	case "sync":
		return cmdSync(args[1:], deps)
	case "import":
		return cmdImport(args[1:], deps)
	case "export":
		return cmdExport(args[1:], deps)
	default:
		fmt.Fprintf(deps.Stderr, "unknown command %q\n", args[0])
		return 2
	}
}
