package store

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/fazaimron27/envbind/internal/binding"
)

// Memory is an in-memory Store for tests and ephemeral use.
type Memory struct {
	mu   sync.Mutex
	data map[string]binding.Binding
}

func NewMemory() *Memory {
	return &Memory{data: map[string]binding.Binding{}}
}

func (m *Memory) List(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.data)), nil
}

func (m *Memory) Load(ctx context.Context, name string) (binding.Binding, error) {
	if err := ctx.Err(); err != nil {
		return binding.Binding{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[name]
	if !ok {
		return binding.Binding{}, ErrNotFound
	}
	return clone(b), nil
}

func (m *Memory) Save(ctx context.Context, b binding.Binding) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := binding.Validate(b); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[b.Name] = clone(b)
	return nil
}

func (m *Memory) Update(ctx context.Context, name string, fn func(b *binding.Binding, existed bool) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := binding.ValidateName(name); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, existed := m.data[name]
	b = clone(b)
	if !existed {
		b = binding.Binding{Name: name, Keys: map[string]string{}}
	}
	if err := fn(&b, existed); err != nil {
		return err
	}
	b.Name = name
	if err := binding.Validate(b); err != nil {
		return err
	}
	m.data[name] = clone(b)
	return nil
}

func (m *Memory) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.data[name]; !ok {
		return ErrNotFound
	}
	delete(m.data, name)
	return nil
}

func clone(b binding.Binding) binding.Binding {
	out := binding.Binding{Name: b.Name, Keys: maps.Clone(b.Keys)}
	if out.Keys == nil {
		out.Keys = map[string]string{}
	}
	return out
}
