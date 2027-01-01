package store

import (
	"context"
	"errors"

	"github.com/fazaimron27/envbind/internal/profile"
)

// ErrNotFound is returned when an environment does not exist.
var ErrNotFound = errors.New("environment not found")

// Store persists named credential environments.
type Store interface {
	List(ctx context.Context) ([]string, error)
	Load(ctx context.Context, name string) (profile.Environment, error)
	Save(ctx context.Context, env profile.Environment) error
	Delete(ctx context.Context, name string) error
}
