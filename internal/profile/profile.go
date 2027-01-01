package profile

import (
	"errors"
	"fmt"
	"regexp"
)

var (
	ErrInvalidName  = errors.New("invalid environment name")
	ErrInvalidVar   = errors.New("invalid variable name")
	ErrInvalidValue = errors.New("invalid variable value")
	ErrTooManyVars  = errors.New("too many variables")
)

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	keyRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

const (
	maxVars       = 128
	maxValueBytes = 8192
)

// Environment is a named set of credential variables.
type Environment struct {
	Name string            `json:"name"`
	Vars map[string]string `json:"vars"`
}

// Validate checks the environment name, variable names, and values.
func Validate(e Environment) error {
	if !nameRe.MatchString(e.Name) {
		return fmt.Errorf("%w: %q", ErrInvalidName, e.Name)
	}
	if len(e.Vars) > maxVars {
		return fmt.Errorf("%w: %d", ErrTooManyVars, len(e.Vars))
	}
	for k, v := range e.Vars {
		if !keyRe.MatchString(k) {
			return fmt.Errorf("%w: %q", ErrInvalidVar, k)
		}
		if len(v) > maxValueBytes || containsNUL(v) {
			return fmt.Errorf("%w: %q", ErrInvalidValue, k)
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
