package store

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/fazaimron27/envbind/internal/profile"
)

// Memory is an in-memory Store for tests and ephemeral use.
type Memory struct {
	mu   sync.Mutex
	data map[string]profile.Environment
}

func NewMemory() *Memory {
	return &Memory{data: map[string]profile.Environment{}}
}

func (m *Memory) List(ctx context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.data)), nil
}

func (m *Memory) Load(ctx context.Context, name string) (profile.Environment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.data[name]
	if !ok {
		return profile.Environment{}, ErrNotFound
	}
	return clone(env), nil
}

func (m *Memory) Save(ctx context.Context, env profile.Environment) error {
	if err := profile.Validate(env); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[env.Name] = clone(env)
	return nil
}

func (m *Memory) Delete(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.data[name]; !ok {
		return ErrNotFound
	}
	delete(m.data, name)
	return nil
}

func clone(env profile.Environment) profile.Environment {
	out := profile.Environment{Name: env.Name, Vars: maps.Clone(env.Vars)}
	if out.Vars == nil {
		out.Vars = map[string]string{}
	}
	return out
}
