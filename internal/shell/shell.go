// Package shell renders binding keys as shell code for eval/source.
package shell

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fazaimron27/envbind/internal/binding"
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

// ResolvePath picks the shell executable: configured path, then $SHELL, then
// /bin/sh.
func ResolvePath(configured, envShell string) string {
	if s := strings.TrimSpace(configured); s != "" {
		return s
	}
	if s := strings.TrimSpace(envShell); s != "" {
		return s
	}
	return "/bin/sh"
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

// Render returns shell code that exports every key in keys, sorted by key.
func Render(d Dialect, keys map[string]string) (string, error) {
	if err := binding.Validate(binding.Binding{Name: "export", Keys: keys}); err != nil {
		return "", err
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	slices.Sort(sorted)
	var b strings.Builder
	for _, k := range sorted {
		if d == Fish {
			fmt.Fprintf(&b, "set -gx %s %s\n", k, QuoteFish(keys[k]))
		} else {
			fmt.Fprintf(&b, "export %s=%s\n", k, QuotePOSIX(keys[k]))
		}
	}
	return b.String(), nil
}
