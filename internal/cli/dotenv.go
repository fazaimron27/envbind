package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/dotenv"
	"github.com/fazaimron27/envbind/internal/store"
)

const maxDotenvFile = 1 << 20

func cmdImport(args []string, deps Deps) int {
	var file, name string
	parseErr := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--dotenv":
			if i+1 >= len(args) {
				parseErr = "--dotenv needs a file path"
				break
			}
			i++
			file = args[i]
		case strings.HasPrefix(a, "--dotenv="):
			file = strings.TrimPrefix(a, "--dotenv=")
		case a == "-h" || a == "--help":
			fmt.Fprintln(deps.Stderr, "usage: envbind import --dotenv FILE [NAME]")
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
	if parseErr == "" && file == "" {
		parseErr = "--dotenv FILE is required"
	}
	if parseErr != "" {
		fmt.Fprintf(deps.Stderr, "%s\nusage: envbind import --dotenv FILE [NAME]\n", parseErr)
		return 2
	}
	resolved, err := resolveName(deps, name)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 2
	}
	f, err := os.Open(file)
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > maxDotenvFile {
		fmt.Fprintf(deps.Stderr, "%s is too large (max %d bytes)\n", file, maxDotenvFile)
		return 1
	}
	parsed, err := dotenv.Parse(f)
	if err != nil {
		fmt.Fprintf(deps.Stderr, "%s: %v\n", file, err)
		return 1
	}
	if len(parsed) == 0 {
		fmt.Fprintln(deps.Stderr, "no keys found in file")
		return 1
	}
	for k, v := range parsed {
		if err := binding.ValidateKey(k); err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		if err := binding.ValidateValue(v); err != nil {
			fmt.Fprintf(deps.Stderr, "%v (key %q)\n", err, k)
			return 1
		}
	}
	ctx, cancel := store.WithTimeout()
	defer cancel()
	imported := 0
	err = deps.Store.Update(ctx, resolved, func(b *binding.Binding, _ bool) error {
		if b.Keys == nil {
			b.Keys = map[string]string{}
		}
		for k, v := range parsed {
			b.Keys[k] = v
			imported++
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(deps.Stderr, err)
		return 1
	}
	fmt.Fprintf(deps.Stdout, "imported %d keys into %s\n", imported, resolved)
	return 0
}

func cmdExport(args []string, deps Deps) int {
	format := "dotenv"
	var name string
	parseErr := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--format" || a == "-f":
			if i+1 >= len(args) {
				parseErr = "--format needs a value"
				break
			}
			i++
			format = args[i]
		case strings.HasPrefix(a, "--format="):
			format = strings.TrimPrefix(a, "--format=")
		case a == "-h" || a == "--help":
			fmt.Fprintln(deps.Stderr, "usage: envbind export [--format dotenv|json] [NAME]")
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
		fmt.Fprintf(deps.Stderr, "%s\nusage: envbind export [--format dotenv|json] [NAME]\n", parseErr)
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
	switch format {
	case "dotenv":
		fmt.Fprint(deps.Stdout, dotenv.Format(b.Keys))
	case "json":
		out, err := json.MarshalIndent(b.Keys, "", "  ")
		if err != nil {
			fmt.Fprintln(deps.Stderr, err)
			return 1
		}
		fmt.Fprintf(deps.Stdout, "%s\n", out)
	default:
		fmt.Fprintf(deps.Stderr, "unsupported format %q (use dotenv or json)\n", format)
		return 2
	}
	return 0
}

var _ = errors.New
