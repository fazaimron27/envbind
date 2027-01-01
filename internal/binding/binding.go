// Package binding defines envbind's core data model: named key/value sets.
package binding

import (
	"errors"
	"fmt"
	"regexp"
)

var (
	ErrInvalidName  = errors.New("invalid binding name")
	ErrInvalidKey   = errors.New("invalid key name")
	ErrInvalidValue = errors.New("invalid key value")
	ErrTooManyKeys  = errors.New("too many keys")
)

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	keyRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

const (
	maxKeys       = 128
	maxKeyBytes   = 128
	maxValueBytes = 8192
)

// Binding is a named set of credential keys.
type Binding struct {
	Name string            `json:"name"`
	Keys map[string]string `json:"keys"`
}

// ValidateName checks a binding name.
func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	return nil
}

// ValidateKey checks a single key name.
func ValidateKey(k string) error {
	if len(k) > maxKeyBytes {
		return fmt.Errorf("%w: %q too long (%d > %d bytes)", ErrInvalidKey, k, len(k), maxKeyBytes)
	}
	if !keyRe.MatchString(k) {
		return fmt.Errorf("%w: %q", ErrInvalidKey, k)
	}
	return nil
}

// ValidateValue checks a single value.
func ValidateValue(v string) error {
	if containsNUL(v) {
		return fmt.Errorf("%w: contains NUL", ErrInvalidValue)
	}
	if len(v) > maxValueBytes {
		return fmt.Errorf("%w: value too long (%d > %d bytes)", ErrInvalidValue, len(v), maxValueBytes)
	}
	return nil
}

// Validate checks the binding name, key names, values, and key count.
func Validate(b Binding) error {
	if err := ValidateName(b.Name); err != nil {
		return err
	}
	if len(b.Keys) > maxKeys {
		return fmt.Errorf("%w: %d", ErrTooManyKeys, len(b.Keys))
	}
	for k, v := range b.Keys {
		if err := ValidateKey(k); err != nil {
			return err
		}
		if err := ValidateValue(v); err != nil {
			return fmt.Errorf("%w (key %q)", err, k)
		}
	}
	return nil
}

func containsNUL(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return true
		}
	}
	return false
}
