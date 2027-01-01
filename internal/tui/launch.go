package tui

import (
	"fmt"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/inject"
	"github.com/fazaimron27/envbind/internal/profile"
)

func launchCmd(shell string, env profile.Environment) (*exec.Cmd, error) {
	resolved, err := exec.LookPath(shell)
	if err != nil {
		return nil, fmt.Errorf("shell %q: %w", shell, err)
	}
	envSlice, err := inject.Build(os.Environ(), env.Vars)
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

func (m Model) launchCurrent() (tea.Model, tea.Cmd) {
	shell := m.shellPath
	if shell == "" {
		shell = os.Getenv("SHELL")
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd, err := launchCmd(shell, m.current)
	if err != nil {
		m.err = err
		return m, nil
	}
	m.err = nil
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		return launchedMsg{err: err}
	})
}
