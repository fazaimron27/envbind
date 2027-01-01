package inject

import (
	"slices"
	"strings"

	"github.com/fazaimron27/envbind/internal/profile"
)

// Build returns a copy of base with vars injected, overriding existing keys,
// with injected entries appended in sorted key order.
func Build(base []string, vars map[string]string) ([]string, error) {
	if err := profile.Validate(profile.Environment{Name: "x", Vars: vars}); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(base)+len(vars))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if _, overridden := vars[name]; overridden {
			continue
		}
		out = append(out, entry)
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, k+"="+vars[k])
	}
	return out, nil
}
