// Package dotenv parses and formats simple .env files for import/export interop.
package dotenv

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/fazaimron27/envbind/internal/shell"
)

// Parse reads KEY=VALUE lines. Supported: blank lines, # comments, optional
// "export " prefix, single/double quoted values, backslash escapes inside
// double quotes and unquoted values, and "=" inside values. Variable
// interpolation is not performed. Duplicate keys are an error.
func Parse(r io.Reader) (map[string]string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	out := map[string]string{}
	for i := 0; i < len(lines); i++ {
		startLine := i + 1
		logical := lines[i]
		trimmed := strings.TrimSpace(logical)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		for !quotesBalanced(logical) {
			i++
			if i >= len(lines) {
				return nil, fmt.Errorf("line %d: unterminated quoted value", startLine)
			}
			logical += "\n" + lines[i]
		}
		line := strings.TrimSpace(logical)
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		k, raw, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: missing '='", startLine)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("line %d: empty key", startLine)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", startLine, k)
		}
		v, err := parseValue(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", startLine, err)
		}
		out[k] = v
	}
	return out, nil
}

// quotesBalanced reports whether s ends outside single/double quotes. A '#'
// outside quotes preceded by whitespace starts a comment to end of line.
func quotesBalanced(s string) bool {
	const (
		unquoted = iota
		single
		double
	)
	state := unquoted
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch state {
		case unquoted:
			switch {
			case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t' || s[i-1] == '\n'):
				for i < len(s) && s[i] != '\n' {
					i++
				}
			case c == '\'':
				state = single
			case c == '"':
				state = double
			case c == '\\':
				i++
			}
		case single:
			if c == '\'' {
				state = unquoted
			}
		case double:
			if c == '\\' {
				i++
			} else if c == '"' {
				state = unquoted
			}
		}
	}
	return state == unquoted
}

func parseValue(raw string) (string, error) {
	var b strings.Builder
	const (
		unquoted = iota
		single
		double
		afterQuote
	)
	state := unquoted
	hadToken := false
	spaceAfterQuote := false
	writeEscape := func(i *int) {
		if *i+1 >= len(raw) {
			b.WriteByte('\\')
			return
		}
		*i++
		switch raw[*i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte(raw[*i])
		}
		hadToken = true
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch state {
		case unquoted:
			switch {
			case c == '#' && (i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t'):
				i = len(raw)
			case c == '\'':
				state = single
				hadToken = true
			case c == '"':
				state = double
				hadToken = true
			case c == '\\':
				writeEscape(&i)
			case c == ' ' || c == '\t':
				b.WriteByte(c)
			default:
				b.WriteByte(c)
				hadToken = true
			}
		case single:
			if c == '\'' {
				state = afterQuote
				spaceAfterQuote = false
				continue
			}
			b.WriteByte(c)
		case double:
			if c == '\\' {
				writeEscape(&i)
				continue
			}
			if c == '"' {
				state = afterQuote
				spaceAfterQuote = false
				continue
			}
			b.WriteByte(c)
		case afterQuote:
			switch {
			case c == ' ' || c == '\t':
				spaceAfterQuote = true
			case c == '#':
				i = len(raw)
			case spaceAfterQuote:
				return "", fmt.Errorf("trailing characters after quoted value")
			case c == '\'':
				state = single
				spaceAfterQuote = false
			case c == '"':
				state = double
				spaceAfterQuote = false
			case c == '\\':
				state = unquoted
				writeEscape(&i)
				state = afterQuote
			default:
				return "", fmt.Errorf("trailing characters after quoted value")
			}
		}
	}
	if state == single || state == double {
		return "", fmt.Errorf("unterminated quoted value")
	}
	v := b.String()
	if !hadToken {
		return strings.TrimSpace(raw), nil
	}
	return strings.TrimRight(v, " \t"), nil
}

// Format renders keys as POSIX export lines safe for eval/source, sorted.
func Format(keys map[string]string) string {
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, k := range names {
		fmt.Fprintf(&b, "export %s=%s\n", k, shell.QuotePOSIX(keys[k]))
	}
	return b.String()
}
