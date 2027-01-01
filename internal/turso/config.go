// Package turso implements a minimal Hrana HTTP client for storing envbind
// sync rows in a Turso/libSQL database.
package turso

import (
	"errors"
	"fmt"
	neturl "net/url"
	"strings"
)

// Config holds the Turso connection settings.
type Config struct {
	URL       string
	AuthToken string
}

// ResolveConfig reads TURSO_DATABASE_URL and TURSO_AUTH_TOKEN from getenv.
// libsql:// URLs are normalized to https://.
func ResolveConfig(getenv func(string) string) (Config, error) {
	url := strings.TrimSpace(getenv("TURSO_DATABASE_URL"))
	token := strings.TrimSpace(getenv("TURSO_AUTH_TOKEN"))
	if url == "" {
		return Config{}, errors.New("TURSO_DATABASE_URL is not set")
	}
	if token == "" {
		return Config{}, errors.New("TURSO_AUTH_TOKEN is not set")
	}
	if strings.HasPrefix(url, "libsql://") {
		url = "https://" + strings.TrimPrefix(url, "libsql://")
	}
	u, err := neturl.Parse(url)
	if err != nil || u.Host == "" {
		return Config{}, fmt.Errorf("invalid TURSO_DATABASE_URL %q", url)
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := strings.ToLower(u.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return Config{}, errors.New("TURSO_DATABASE_URL must use https:// or libsql:// (http is allowed only for localhost)")
		}
	default:
		return Config{}, fmt.Errorf("TURSO_DATABASE_URL has unsupported scheme %q; use https:// or libsql://", u.Scheme)
	}
	return Config{URL: url, AuthToken: token}, nil
}
