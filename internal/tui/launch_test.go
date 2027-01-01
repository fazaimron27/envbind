package tui

import (
	"os"
	"slices"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
)

func TestLaunchCmdInjectsEnv(t *testing.T) {
	shell := "/bin/sh"
	if _, err := os.Stat(shell); err != nil {
		t.Skip("no /bin/sh")
	}
	cmd, err := launchCmd(shell, binding.Binding{Name: "dev", Keys: map[string]string{"TOKEN": "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != shell || !slices.Contains(cmd.Args, "-i") {
		t.Fatalf("path=%q args=%v", cmd.Path, cmd.Args)
	}
	if !slices.Contains(cmd.Env, "TOKEN=x") {
		t.Fatalf("env missing TOKEN")
	}
	for _, a := range cmd.Args {
		if a == "x" {
			t.Fatalf("secret leaked into argv: %v", cmd.Args)
		}
	}
}

func TestLaunchCmdFish(t *testing.T) {
	if _, err := os.Stat("/usr/bin/fish"); err != nil {
		t.Skip("no fish")
	}
	cmd, err := launchCmd("/usr/bin/fish", binding.Binding{Name: "dev", Keys: map[string]string{"TOKEN": "y"}})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != "/usr/bin/fish" || !slices.Contains(cmd.Args, "-i") || !slices.Contains(cmd.Env, "TOKEN=y") {
		t.Fatalf("path=%q args=%v", cmd.Path, cmd.Args)
	}
}

func TestLaunchCmdInvalidShell(t *testing.T) {
	if _, err := launchCmd("/nonexistent/shell", binding.Binding{Name: "dev"}); err == nil {
		t.Fatal("want error for missing shell")
	}
}

func TestDetailEnterLaunches(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter returned nil cmd, want ExecProcess cmd")
	}
}

func TestDeployUsesConfiguredShell(t *testing.T) {
	if _, err := os.Stat("/usr/bin/fish"); err != nil {
		t.Skip("no fish")
	}
	m := NewWithShell(store.NewMemory(), "/usr/bin/fish")
	m.screen = screenDetail
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter returned nil cmd")
	}
	if got := m.resolvedShell(); got != "/usr/bin/fish" {
		t.Fatalf("resolved shell = %q, want /usr/bin/fish", got)
	}
}
