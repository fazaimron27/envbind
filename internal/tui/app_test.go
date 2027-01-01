package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/profile"
	"github.com/fazaimron27/envbind/internal/store"
)

func press(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func TestListLoadsEnvironments(t *testing.T) {
	m := New(store.NewMemory())
	if m.screen != screenList {
		t.Fatalf("initial screen = %v", m.screen)
	}
	next, _ := m.Update(loadedMsg{envs: []string{"dev", "prod"}})
	got := next.(Model)
	if len(got.envs) != 2 || got.envs[0] != "dev" {
		t.Fatalf("envs = %v", got.envs)
	}
}

func TestListEmptyStateView(t *testing.T) {
	m := New(store.NewMemory())
	m = m.withEnvs(nil)
	if !strings.Contains(viewText(m), "Vault is empty") {
		t.Fatalf("view = %q", viewText(m))
	}
}

func TestListNavigationAndQuit(t *testing.T) {
	m := New(store.NewMemory()).withEnvs([]string{"a", "b", "c"})
	next, _ := m.Update(press('j'))
	m = next.(Model)
	if m.cursor != 1 {
		t.Fatalf("cursor after j = %d, want 1", m.cursor)
	}
	next, _ = m.Update(press('k'))
	m = next.(Model)
	if m.cursor != 0 {
		t.Fatalf("cursor after k = %d, want 0", m.cursor)
	}
	_, cmd := m.Update(press('q'))
	if cmd == nil {
		t.Fatal("q returned nil cmd, want tea.Quit")
	}
}

func TestListNewOpensEdit(t *testing.T) {
	m := New(store.NewMemory()).withEnvs([]string{"a"})
	next, _ := m.Update(press('n'))
	if next.(Model).screen != screenEdit {
		t.Fatalf("screen = %v, want screenEdit", next.(Model).screen)
	}
}

func TestListDeleteAsksConfirm(t *testing.T) {
	m := New(store.NewMemory()).withEnvs([]string{"a"})
	next, _ := m.Update(press('d'))
	got := next.(Model)
	if got.screen != screenConfirm || got.pendingDelete != "a" {
		t.Fatalf("screen=%v pending=%q", got.screen, got.pendingDelete)
	}
}

func TestProgramQuits(t *testing.T) {
	in := bytes.NewBufferString("q")
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p := tea.NewProgram(New(store.NewMemory()),
		tea.WithInput(in),
		tea.WithOutput(&out),
		tea.WithWindowSize(120, 50),
		tea.WithContext(ctx),
	)
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
}

func ctrl(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}
}

func TestDetailMasksValuesAndReveals(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.current = profile.Environment{Name: "dev", Vars: map[string]string{"API_KEY": "secret"}}
	out := viewText(m)
	if !strings.Contains(out, "API_KEY") || strings.Contains(out, "secret") {
		t.Fatalf("view = %q", out)
	}
	next, _ := m.Update(press('r'))
	if !strings.Contains(viewText(next.(Model)), "secret") {
		t.Fatalf("after reveal = %q", viewText(next.(Model)))
	}
}

func TestDetailBackToEditOnE(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.current = profile.Environment{Name: "dev", Vars: map[string]string{"A": "1"}}
	next, _ := m.Update(press('e'))
	got := next.(Model)
	if got.screen != screenEdit || got.nameInput.Value() != "dev" {
		t.Fatalf("screen=%v name=%q", got.screen, got.nameInput.Value())
	}
}

func TestEditSaveValidatesAndPersists(t *testing.T) {
	s := store.NewMemory()
	m := New(s)
	m = m.resetEdit()
	m.screen = screenEdit
	m.nameInput.SetValue("dev")
	m = m.addRow()
	m.rows[0].key.SetValue("KEY")
	m.rows[0].value.SetValue("VALUE")
	next, cmd := m.Update(ctrl('s'))
	if cmd == nil {
		t.Fatalf("no save cmd, err=%v", next.(Model).err)
	}
	if _, ok := cmd().(savedMsg); !ok {
		t.Fatalf("cmd returned %T, want savedMsg", cmd())
	}
	env, err := s.Load(t.Context(), "dev")
	if err != nil || env.Vars["KEY"] != "VALUE" {
		t.Fatalf("stored = %+v, %v", env, err)
	}
}

func TestEditInvalidNameShowsError(t *testing.T) {
	s := store.NewMemory()
	m := New(s).resetEdit()
	m.screen = screenEdit
	m.nameInput.SetValue("bad name")
	m = m.addRow()
	m.rows[0].key.SetValue("KEY")
	m.rows[0].value.SetValue("VALUE")
	next, cmd := m.Update(ctrl('s'))
	if cmd != nil {
		t.Fatal("unexpected cmd for invalid name")
	}
	if next.(Model).err == nil || !strings.Contains(next.(Model).err.Error(), "invalid") {
		t.Fatalf("err = %v", next.(Model).err)
	}
	if list, _ := s.List(t.Context()); len(list) != 0 {
		t.Fatalf("store not empty: %v", list)
	}
}

func TestConfirmDeleteRemovesProfile(t *testing.T) {
	s := store.NewMemory()
	_ = s.Save(t.Context(), profile.Environment{Name: "dev"})
	m := New(s)
	m.screen = screenConfirm
	m.pendingDelete = "dev"
	_, cmd := m.Update(press('y'))
	if cmd == nil {
		t.Fatal("no delete cmd")
	}
	if _, ok := cmd().(deletedMsg); !ok {
		t.Fatal("want deletedMsg")
	}
	if list, _ := s.List(t.Context()); len(list) != 0 {
		t.Fatalf("store not empty: %v", list)
	}
}

func TestEditEscCancels(t *testing.T) {
	s := store.NewMemory()
	_ = s.Save(t.Context(), profile.Environment{Name: "dev", Vars: map[string]string{"A": "1"}})
	m := New(s)
	m.screen = screenDetail
	m.current = profile.Environment{Name: "dev", Vars: map[string]string{"A": "1"}}
	next, _ := m.Update(press('e'))
	m = next.(Model)
	m.nameInput.SetValue("changed")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if next.(Model).screen != screenDetail {
		t.Fatalf("screen = %v, want screenDetail", next.(Model).screen)
	}
	env, _ := s.Load(t.Context(), "dev")
	if env.Name != "dev" || env.Vars["A"] != "1" {
		t.Fatalf("store changed: %+v", env)
	}
}

func TestEditAcceptsPastedText(t *testing.T) {
	m := New(store.NewMemory()).resetEdit()
	m.screen = screenEdit
	next, _ := m.Update(tea.PasteMsg{Content: "staging"})
	m = next.(Model)
	if m.nameInput.Value() != "staging" {
		t.Fatalf("name = %q, want staging", m.nameInput.Value())
	}
	m = m.addRow()
	next, _ = m.Update(tea.PasteMsg{Content: "API_KEY"})
	m = next.(Model)
	if m.rows[0].key.Value() != "API_KEY" {
		t.Fatalf("key = %q, want API_KEY", m.rows[0].key.Value())
	}
	m.focusIdx = 2
	m.focusEditField()
	next, _ = m.Update(tea.PasteMsg{Content: "secret value"})
	m = next.(Model)
	if m.rows[0].value.Value() != "secret value" {
		t.Fatalf("value = %q, want secret value", m.rows[0].value.Value())
	}
}
