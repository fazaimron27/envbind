package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/zalando/go-keyring"
)

func TestKeyringCRUD(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockRestore()
	ctx := context.Background()
	k := NewKeyring("envbind-test")

	if list, err := k.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %v, %v", list, err)
	}
	env := binding.Binding{Name: "prod", Keys: map[string]string{"TOKEN": "t"}}
	if err := k.Save(ctx, env); err != nil {
		t.Fatal(err)
	}
	got, err := k.Load(ctx, "prod")
	if err != nil || !reflect.DeepEqual(got, env) {
		t.Fatalf("load = %+v, %v", got, err)
	}
	// overwrite keeps single index entry
	env.Keys["TOKEN"] = "t2"
	if err := k.Save(ctx, env); err != nil {
		t.Fatal(err)
	}
	if list, _ := k.List(ctx); !reflect.DeepEqual(list, []string{"prod"}) {
		t.Fatalf("list = %v", list)
	}
	if got, _ := k.Load(ctx, "prod"); got.Keys["TOKEN"] != "t2" {
		t.Fatalf("overwrite failed: %+v", got)
	}
	if err := k.Delete(ctx, "prod"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Load(ctx, "prod"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load after delete = %v, want ErrNotFound", err)
	}
	if _, err := k.Load(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing load = %v, want ErrNotFound", err)
	}
}
