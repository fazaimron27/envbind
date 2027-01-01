package tui

import (
	"fmt"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/inject"
	"github.com/fazaimron27/envbind/internal/shell"
)

func launchCmd(shellPath string, b binding.Binding) (*exec.Cmd, error) {
	resolved, err := exec.LookPath(shellPath)
	if err != nil {
		return nil, fmt.Errorf("shell %q: %w", shellPath, err)
	}
	envSlice, err := inject.Build(os.Environ(), b.Keys)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(resolved, "-i")
	cmd.Env = envSlice
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd, nil
}

func (m Model) resolvedShell() string {
	return shell.ResolvePath(m.shellPath, os.Getenv("SHELL"))
}

func (m Model) launchCurrent() (tea.Model, tea.Cmd) {
	target := m.resolvedShell()
	cmd, err := launchCmd(target, m.current)
	if err != nil {
		m.err = err
		return m, nil
	}
	m.err = nil
	m.reveal = false
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return launchedMsg{err: err}
	})
}
