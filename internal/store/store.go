package store

import (
	"context"
	"errors"

	"github.com/fazaimron27/envbind/internal/binding"
)

// ErrNotFound is returned when a binding does not exist.
var ErrNotFound = errors.New("binding not found")

// Store persists named bindings.
type Store interface {
	List(ctx context.Context) ([]string, error)
	Load(ctx context.Context, name string) (binding.Binding, error)
	Save(ctx context.Context, b binding.Binding) error
	// Update atomically loads (or creates when existed is false), mutates, and
	// saves a binding under one lock. fn returning an error aborts without saving.
	Update(ctx context.Context, name string, fn func(b *binding.Binding, existed bool) error) error
	Delete(ctx context.Context, name string) error
}
