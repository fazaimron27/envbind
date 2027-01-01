package inject

import (
	"slices"
	"strings"

	"github.com/fazaimron27/envbind/internal/binding"
)

// Build returns a copy of base with keys injected, overriding existing keys,
// with injected entries appended in sorted key order.
func Build(base []string, keys map[string]string) ([]string, error) {
	if err := binding.Validate(binding.Binding{Name: "x", Keys: keys}); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(base)+len(keys))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if _, overridden := keys[name]; overridden {
			continue
		}
		out = append(out, entry)
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	slices.Sort(sorted)
	for _, k := range sorted {
		out = append(out, k+"="+keys[k])
	}
	return out, nil
}
