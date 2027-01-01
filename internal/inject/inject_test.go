package inject

import (
	"errors"
	"reflect"
	"testing"

	"github.com/fazaimron27/envbind/internal/binding"
)

func TestBuildOverridesAndSorts(t *testing.T) {
	base := []string{"PATH=/bin", "B=old", "HOME=/home/x"}
	got, err := Build(base, map[string]string{"B": "new", "A": "a=b c'\"", "C": "line1\nline2"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"PATH=/bin", "HOME=/home/x", "A=a=b c'\"", "B=new", "C=line1\nline2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestBuildDoesNotMutateBase(t *testing.T) {
	base := []string{"A=1"}
	_, _ = Build(base, map[string]string{"A": "2"})
	if base[0] != "A=1" {
		t.Fatalf("base mutated: %v", base)
	}
}

func TestBuildRejectsInvalidKey(t *testing.T) {
	_, err := Build(nil, map[string]string{"bad-key": "v"})
	if !errors.Is(err, binding.ErrInvalidKey) {
		t.Fatalf("err = %v, want ErrInvalidKey", err)
	}
}
