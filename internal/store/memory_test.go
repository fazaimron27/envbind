package store

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/fazaimron27/envbind/internal/profile"
)

func TestMemoryCRUD(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	if list, err := m.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("empty list = %v, %v", list, err)
	}
	env := profile.Environment{Name: "dev", Vars: map[string]string{"B": "2", "A": "1"}}
	if err := m.Save(ctx, env); err != nil {
		t.Fatal(err)
	}
	got, err := m.Load(ctx, "dev")
	if err != nil || !reflect.DeepEqual(got, env) {
		t.Fatalf("load = %+v, %v", got, err)
	}
	if list, _ := m.List(ctx); !reflect.DeepEqual(list, []string{"dev"}) {
		t.Fatalf("list = %v", list)
	}
	env.Vars["A"] = "changed"
	if err := m.Save(ctx, env); err != nil {
		t.Fatal(err)
	}
	if list, _ := m.List(ctx); !reflect.DeepEqual(list, []string{"dev"}) {
		t.Fatalf("list after overwrite = %v", list)
	}
	if err := m.Delete(ctx, "dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Load(ctx, "dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestMemoryRejectsInvalid(t *testing.T) {
	m := NewMemory()
	if err := m.Save(context.Background(), profile.Environment{Name: "bad name"}); !errors.Is(err, profile.ErrInvalidName) {
		t.Fatalf("err = %v, want ErrInvalidName", err)
	}
	if err := m.Delete(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
