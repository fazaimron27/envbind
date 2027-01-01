//go:build integration

package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/fazaimron27/envbind/internal/binding"
)

func TestLiveKeyring(t *testing.T) {
	if os.Getenv("ENVBIND_INTEGRATION_KEYRING") == "" {
		t.Skip("set ENVBIND_INTEGRATION_KEYRING=1 with an unlocked Secret Service/Keychain to run")
	}
	service := fmt.Sprintf("envbind-integration-%d-%d", os.Getpid(), time.Now().UnixNano())
	k := NewKeyring(service)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t.Cleanup(func() { _ = k.Delete(context.Background(), "dev") })

	if err := k.Save(ctx, binding.Binding{Name: "dev", Keys: map[string]string{"API_KEY": "1"}}); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := k.Load(ctx, "dev")
	if err != nil || got.Keys["API_KEY"] != "1" {
		t.Fatalf("load = %+v, %v", got, err)
	}
	names, err := k.List(ctx)
	if err != nil || len(names) != 1 || names[0] != "dev" {
		t.Fatalf("list = %v, %v", names, err)
	}
	if err := k.Update(ctx, "dev", func(b *binding.Binding, existed bool) error {
		if !existed {
			t.Fatal("expected existing binding")
		}
		b.Keys["B"] = "2"
		return nil
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = k.Load(ctx, "dev")
	if got.Keys["API_KEY"] != "1" || got.Keys["B"] != "2" {
		t.Fatalf("after update = %+v", got.Keys)
	}
	if err := k.Delete(ctx, "dev"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := k.Load(ctx, "dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load after delete = %v, want ErrNotFound", err)
	}
}
