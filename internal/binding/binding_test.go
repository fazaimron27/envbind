package binding

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	valid := []string{"dev", "Prod_2", "a.b-c", strings.Repeat("a", 64)}
	for _, n := range valid {
		if err := Validate(Binding{Name: n}); err != nil {
			t.Errorf("%q: unexpected error %v", n, err)
		}
	}
	invalid := []string{"", "-dev", "a b", "a/b", strings.Repeat("a", 65)}
	for _, n := range invalid {
		if err := Validate(Binding{Name: n}); !errors.Is(err, ErrInvalidName) {
			t.Errorf("%q: err = %v, want ErrInvalidName", n, err)
		}
	}
}

func TestValidateKeys(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want error
	}{
		{"ok", map[string]string{"API_KEY": "v=1 x", "LOWER_2": "line1\nline2"}, nil},
		{"bad key starts digit", map[string]string{"1KEY": "v"}, ErrInvalidKey},
		{"bad key dash", map[string]string{"A-B": "v"}, ErrInvalidKey},
		{"nul value", map[string]string{"KEY": "a\x00b"}, ErrInvalidValue},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Validate(Binding{Name: "dev", Keys: c.vars})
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
	if err := Validate(Binding{Name: "dev", Keys: many}); !errors.Is(err, ErrTooManyKeys) {
		t.Fatalf("err = %v, want ErrTooManyKeys", err)
	}
	if err := Validate(Binding{Name: "dev", Keys: map[string]string{"K": strings.Repeat("a", 8193)}}); !errors.Is(err, ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
}

func FuzzValidateValue(f *testing.F) {
	f.Add("plain")
	f.Add("a=b c'd\"")
	f.Add("line1\nline2")
	f.Fuzz(func(t *testing.T, v string) {
		err := Validate(Binding{Name: "fuzz", Keys: map[string]string{"K": v}})
		wantInvalid := strings.ContainsRune(v, 0) || len(v) > 8192
		if wantInvalid && !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("value invalid want ErrInvalidValue, got %v", err)
		}
		if !wantInvalid && err != nil {
			t.Fatalf("value valid, got %v", err)
		}
	})
}

func TestValidateKeyLengthCap(t *testing.T) {
	if err := ValidateKey(strings.Repeat("A", 129)); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("err = %v, want ErrInvalidKey", err)
	}
	if err := ValidateKey(strings.Repeat("A", 128)); err != nil {
		t.Fatalf("128-byte key rejected: %v", err)
	}
}

func TestValidateValueErrorsDistinct(t *testing.T) {
	if err := ValidateValue("a\x00b"); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("NUL err = %v", err)
	}
	if err := ValidateValue(strings.Repeat("a", 8193)); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("length err = %v", err)
	}
}
