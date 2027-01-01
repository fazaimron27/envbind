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

func TestRunVersion(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	Version = "0.0.1"
	deps, stdout, _ := testDeps()
	if code := Run([]string{"--version"}, deps); code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if stdout.String() != "envbind 0.0.1\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	deps2, stdout2, _ := testDeps()
	if code := Run([]string{"version"}, deps2); code != 0 || stdout2.String() != "envbind 0.0.1\n" {
		t.Fatalf("version cmd: code=%d out=%q", code, stdout2.String())
	}
}

func TestRunVersionDefaultDev(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	Version = "dev"
	deps, stdout, _ := testDeps()
	if code := Run([]string{"--version"}, deps); code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if stdout.String() != "envbind dev\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
}
