package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/fazaimron27/envbind/internal/profile"
	"github.com/zalando/go-keyring"
)

const (
	keyProfilePrefix = "profile:"
	keyIndex         = "meta:index"
)

// Keyring stores environments in the OS keyring.
type Keyring struct {
	service string
}

// NewKeyring returns a keyring-backed store for the given service name.
func NewKeyring(service string) *Keyring {
	if service == "" {
		service = "envbind"
	}
	return &Keyring{service: service}
}

func (k *Keyring) List(ctx context.Context) ([]string, error) {
	names, err := k.readIndex()
	if err != nil {
		return nil, err
	}
	return names, nil
}

func (k *Keyring) Load(ctx context.Context, name string) (profile.Environment, error) {
	raw, err := keyring.Get(k.service, keyProfilePrefix+name)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return profile.Environment{}, ErrNotFound
		}
		return profile.Environment{}, fmt.Errorf("keyring get %q: %w", name, err)
	}
	var env profile.Environment
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		return profile.Environment{}, fmt.Errorf("decode environment %q: %w", name, err)
	}
	if env.Vars == nil {
		env.Vars = map[string]string{}
	}
	return env, nil
}

func (k *Keyring) Save(ctx context.Context, env profile.Environment) error {
	if err := profile.Validate(env); err != nil {
		return err
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("encode environment %q: %w", env.Name, err)
	}
	if err := keyring.Set(k.service, keyProfilePrefix+env.Name, string(raw)); err != nil {
		return fmt.Errorf("keyring set %q: %w", env.Name, err)
	}
	names, err := k.readIndex()
	if err != nil {
		return err
	}
	if !slices.Contains(names, env.Name) {
		names = append(names, env.Name)
		slices.Sort(names)
		if err := k.writeIndex(names); err != nil {
			return err
		}
	}
	return nil
}

func (k *Keyring) Delete(ctx context.Context, name string) error {
	if _, err := k.Load(ctx, name); err != nil {
		return err
	}
	if err := keyring.Delete(k.service, keyProfilePrefix+name); err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("keyring delete %q: %w", name, err)
	}
	names, err := k.readIndex()
	if err != nil {
		return err
	}
	if i := slices.Index(names, name); i >= 0 {
		names = slices.Delete(names, i, i+1)
		return k.writeIndex(names)
	}
	return nil
}

func (k *Keyring) readIndex() ([]string, error) {
	raw, err := keyring.Get(k.service, keyIndex)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("keyring index: %w", err)
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil, fmt.Errorf("decode keyring index: %w", err)
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

func (k *Keyring) writeIndex(names []string) error {
	raw, err := json.Marshal(names)
	if err != nil {
		return fmt.Errorf("encode keyring index: %w", err)
	}
	if err := keyring.Set(k.service, keyIndex, string(raw)); err != nil {
		return fmt.Errorf("keyring index: %w", err)
	}
	return nil
}
