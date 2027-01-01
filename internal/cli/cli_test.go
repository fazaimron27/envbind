package cli

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/fazaimron27/envbind/internal/config"
	"github.com/fazaimron27/envbind/internal/store"
)

func testDeps() (Deps, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	deps := Deps{
		Store:  store.NewMemory(),
		Getenv: func(string) string { return "" },
		Stdin:  strings.NewReader(""),
		Stdout: &stdout,
		Stderr: &stderr,
		Spawn:  func(*exec.Cmd) error { return nil },
		Config: config.Defaults(),
	}
	return deps, &stdout, &stderr
}

func TestRunHelp(t *testing.T) {
	deps, stdout, _ := testDeps()
	if code := Run([]string{"--help"}, deps); code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "Usage: envbind") {
		t.Fatalf("output = %q, want usage line", stdout.String())
	}
}

func TestRunUnknownCommand(t *testing.T) {
	deps, _, _ := testDeps()
	if code := Run([]string{"nope"}, deps); code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
}
