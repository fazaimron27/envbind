// Package shell renders environment assignments as shell code for eval/source.
package shell

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fazaimron27/envbind/internal/profile"
)

// Dialect is a shell family with its own export syntax and quoting rules.
type Dialect int

const (
	POSIX Dialect = iota // bash, zsh, sh, dash, ksh
	Fish                 // fish
)

// Detect maps a shell path (for example /usr/bin/fish) to a dialect.
func Detect(shellPath string) (Dialect, error) {
	base := filepath.Base(strings.TrimSpace(shellPath))
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "bash", "zsh", "sh", "dash", "ksh", "ash":
		return POSIX, nil
	case "fish":
		return Fish, nil
	default:
		return 0, fmt.Errorf("unsupported shell %q: use bash, zsh, sh, or fish", shellPath)
	}
}

// QuotePOSIX wraps s in single quotes, escaping embedded single quotes.
func QuotePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// QuoteFish wraps s in single quotes. Inside fish single quotes only backslash
// and single quote are special.
func QuoteFish(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "'", `\'`)
	return "'" + s + "'"
}

// Render returns shell code that exports every variable in vars, sorted by key.
func Render(d Dialect, vars map[string]string) (string, error) {
	if err := profile.Validate(profile.Environment{Name: "export", Vars: vars}); err != nil {
		return "", err
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for _, k := range keys {
		if d == Fish {
			fmt.Fprintf(&b, "set -gx %s %s\n", k, QuoteFish(vars[k]))
		} else {
			fmt.Fprintf(&b, "export %s=%s\n", k, QuotePOSIX(vars[k]))
		}
	}
	return b.String(), nil
}
