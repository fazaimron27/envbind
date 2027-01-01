package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/zalando/go-keyring"
)

const (
	keyBindingPrefix = "binding:"
	keyIndex         = "meta:index"
)

// keyringClient is the subset of go-keyring used by Keyring. Abstracting it
// lets tests inject failures.
type keyringClient interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

type osKeyring struct{}

func (osKeyring) Get(service, user string) (string, error) { return keyring.Get(service, user) }
func (osKeyring) Set(service, user, secret string) error   { return keyring.Set(service, user, secret) }
func (osKeyring) Delete(service, user string) error        { return keyring.Delete(service, user) }

// Keyring stores bindings in the OS keyring.
type Keyring struct {
	service  string
	client   keyringClient
	lockPath string
}

// NewKeyring returns a keyring-backed store for the given service name.
func NewKeyring(service string) *Keyring {
	if service == "" {
		service = "envbind"
	}
	return &Keyring{service: service, client: osKeyring{}, lockPath: lockPathFor(service)}
}

func newKeyringWithClient(service string, client keyringClient) *Keyring {
	return &Keyring{service: service, client: client}
}

func newKeyringWithLock(service string, client keyringClient, lockPath string) *Keyring {
	return &Keyring{service: service, client: client, lockPath: lockPath}
}

func (k *Keyring) withLock(ctx context.Context, fn func() error) error {
	return lockFile(ctx, k.lockPath, false, fn)
}

func (k *Keyring) withReadLock(ctx context.Context, fn func() error) error {
	return lockFile(ctx, k.lockPath, true, fn)
}

func (k *Keyring) List(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var names []string
	err := k.withReadLock(ctx, func() error {
		var err error
		names, err = k.readIndex()
		return err
	})
	return names, err
}

func (k *Keyring) Load(ctx context.Context, name string) (binding.Binding, error) {
	if err := ctx.Err(); err != nil {
		return binding.Binding{}, err
	}
	var b binding.Binding
	err := k.withReadLock(ctx, func() error {
		var err error
		b, err = k.load(name)
		return err
	})
	return b, err
}

func (k *Keyring) load(name string) (binding.Binding, error) {
	raw, err := k.client.Get(k.service, keyBindingPrefix+name)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return binding.Binding{}, ErrNotFound
		}
		return binding.Binding{}, fmt.Errorf("keyring get %q: %w", name, err)
	}
	var b binding.Binding
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return binding.Binding{}, fmt.Errorf("decode binding %q: %w", name, err)
	}
	if b.Keys == nil {
		b.Keys = map[string]string{}
	}
	if err := binding.Validate(b); err != nil {
		return binding.Binding{}, fmt.Errorf("invalid binding %q in keyring: %w", name, err)
	}
	if b.Name != name {
		return binding.Binding{}, fmt.Errorf("binding %q in keyring has mismatched name %q", name, b.Name)
	}
	return b, nil
}

// Save writes the binding, then updates the index. Any failure after the
// binding write restores the previous value (or removes a new binding), so a
// failed save leaves the vault unchanged.
func (k *Keyring) Save(ctx context.Context, b binding.Binding) (retErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	return k.withLock(ctx, func() error { return k.saveLocked(b) })
}

func (k *Keyring) saveLocked(b binding.Binding) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("encode binding %q: %w", b.Name, err)
	}
	key := keyBindingPrefix + b.Name
	oldRaw, oldErr := k.client.Get(k.service, key)
	existed := oldErr == nil
	if oldErr != nil && !errors.Is(oldErr, keyring.ErrNotFound) {
		return fmt.Errorf("keyring get %q: %w", b.Name, oldErr)
	}
	restore := func() error {
		if existed {
			return k.client.Set(k.service, key, oldRaw)
		}
		return k.client.Delete(k.service, key)
	}
	if err := k.client.Set(k.service, key, string(raw)); err != nil {
		return fmt.Errorf("keyring set %q: %w", b.Name, err)
	}
	names, err := k.readIndex()
	if err != nil {
		return errors.Join(err, restore())
	}
	if slices.Contains(names, b.Name) {
		return nil
	}
	names = append(names, b.Name)
	slices.Sort(names)
	if err := k.writeIndex(names); err != nil {
		return errors.Join(err, restore())
	}
	return nil
}

// Update atomically loads, mutates, and saves a binding under the exclusive lock.
func (k *Keyring) Update(ctx context.Context, name string, fn func(b *binding.Binding, existed bool) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := binding.ValidateName(name); err != nil {
		return err
	}
	return k.withLock(ctx, func() error {
		b, err := k.load(name)
		existed := true
		if err != nil {
			if !errors.Is(err, ErrNotFound) {
				return err
			}
			existed = false
			b = binding.Binding{Name: name, Keys: map[string]string{}}
		}
		if err := fn(&b, existed); err != nil {
			return err
		}
		b.Name = name
		if err := binding.Validate(b); err != nil {
			return err
		}
		return k.saveLocked(b)
	})
}

// Delete removes the name from the index, then deletes the binding. It works
// even if the binding's stored data is invalid or unlisted in the index.
func (k *Keyring) Delete(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return k.withLock(ctx, func() error { return k.deleteLocked(name) })
}

func (k *Keyring) deleteLocked(name string) error {
	key := keyBindingPrefix + name
	exists := true
	if _, err := k.client.Get(k.service, key); err != nil {
		if !errors.Is(err, keyring.ErrNotFound) {
			return fmt.Errorf("keyring get %q: %w", name, err)
		}
		exists = false
	}
	names, err := k.readIndex()
	if err != nil {
		return err
	}
	i := slices.Index(names, name)
	if !exists && i < 0 {
		return ErrNotFound
	}
	var oldNames []string
	if i >= 0 {
		oldNames = slices.Clone(names)
		next := slices.Delete(slices.Clone(names), i, i+1)
		if err := k.writeIndex(next); err != nil {
			return err
		}
	}
	if !exists {
		// Dangling index entry removed; nothing else to delete.
		return nil
	}
	if err := k.client.Delete(k.service, key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		var restoreErr error
		if i >= 0 {
			restoreErr = k.writeIndex(oldNames)
		}
		return errors.Join(fmt.Errorf("keyring delete %q: %w", name, err), restoreErr)
	}
	return nil
}

func (k *Keyring) readIndex() ([]string, error) {
	raw, err := k.client.Get(k.service, keyIndex)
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
	clean := names[:0]
	seen := map[string]bool{}
	for _, n := range names {
		if binding.ValidateName(n) != nil || seen[n] {
			continue
		}
		seen[n] = true
		clean = append(clean, n)
	}
	if clean == nil {
		clean = []string{}
	}
	return clean, nil
}

func (k *Keyring) writeIndex(names []string) error {
	raw, err := json.Marshal(names)
	if err != nil {
		return fmt.Errorf("encode keyring index: %w", err)
	}
	if err := k.client.Set(k.service, keyIndex, string(raw)); err != nil {
		return fmt.Errorf("keyring index: %w", err)
	}
	return nil
}
