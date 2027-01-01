package profile

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	valid := []string{"dev", "Prod_2", "a.b-c", strings.Repeat("a", 64)}
	for _, n := range valid {
		if err := Validate(Environment{Name: n}); err != nil {
			t.Errorf("%q: unexpected error %v", n, err)
		}
	}
	invalid := []string{"", "-dev", "a b", "a/b", strings.Repeat("a", 65)}
	for _, n := range invalid {
		if err := Validate(Environment{Name: n}); !errors.Is(err, ErrInvalidName) {
			t.Errorf("%q: err = %v, want ErrInvalidName", n, err)
		}
	}
}

func TestValidateVars(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want error
	}{
		{"ok", map[string]string{"API_KEY": "v=1 x", "LOWER_2": "line1\nline2"}, nil},
		{"bad key starts digit", map[string]string{"1KEY": "v"}, ErrInvalidVar},
		{"bad key dash", map[string]string{"A-B": "v"}, ErrInvalidVar},
		{"nul value", map[string]string{"KEY": "a\x00b"}, ErrInvalidValue},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Validate(Environment{Name: "dev", Vars: c.vars})
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestValidateLimits(t *testing.T) {
	many := map[string]string{}
	for i := 0; i < 129; i++ {
		many["K"+strings.Repeat("x", i)+"A"] = "v"
	}
	if err := Validate(Environment{Name: "dev", Vars: many}); !errors.Is(err, ErrTooManyVars) {
		t.Fatalf("err = %v, want ErrTooManyVars", err)
	}
	if err := Validate(Environment{Name: "dev", Vars: map[string]string{"K": strings.Repeat("a", 8193)}}); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
}
