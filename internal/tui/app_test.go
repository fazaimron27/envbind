package tui

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/sync"
)

func testBinding() binding.Binding {
	return binding.Binding{Name: "dev", Keys: map[string]string{"API_KEY": "secret"}}
}

func press(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func TestListLoadsBindings(t *testing.T) {
	m := New(store.NewMemory())
	if m.screen != screenList {
		t.Fatalf("initial screen = %v", m.screen)
	}
	next, _ := m.Update(loadedMsg{bindings: []string{"dev", "prod"}})
	got := next.(Model)
	if len(got.bindings) != 2 || got.bindings[0] != "dev" {
		t.Fatalf("envs = %v", got.bindings)
	}
}

func TestListEmptyStateView(t *testing.T) {
	m := New(store.NewMemory())
	m = m.withBindings(nil)
	if !strings.Contains(viewText(m), "Vault is empty") {
		t.Fatalf("view = %q", viewText(m))
	}
}

func TestListNavigationAndQuit(t *testing.T) {
	m := New(store.NewMemory()).withBindings([]string{"a", "b", "c"})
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
	m := New(store.NewMemory()).withBindings([]string{"a"})
	next, _ := m.Update(press('n'))
	if next.(Model).screen != screenEdit {
		t.Fatalf("screen = %v, want screenEdit", next.(Model).screen)
	}
}

func TestListDeleteAsksConfirm(t *testing.T) {
	m := New(store.NewMemory()).withBindings([]string{"a"})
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
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"API_KEY": "secret"}}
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
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}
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
	if err != nil || env.Keys["KEY"] != "VALUE" {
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
	_ = s.Save(t.Context(), binding.Binding{Name: "dev"})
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

func TestEditEscAsksBeforeDiscarding(t *testing.T) {
	s := store.NewMemory()
	_ = s.Save(t.Context(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	m := New(s)
	m.screen = screenDetail
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}
	next, _ := m.Update(press('e'))
	m = next.(Model)
	m.nameInput.SetValue("changed")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.screen != screenDiscard {
		t.Fatalf("screen = %v, want screenDiscard", m.screen)
	}
	next, _ = m.Update(press('n'))
	m = next.(Model)
	if m.screen != screenEdit || m.nameInput.Value() != "changed" {
		t.Fatalf("keep editing failed: screen=%v name=%q", m.screen, m.nameInput.Value())
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	next, _ = m.Update(press('y'))
	m = next.(Model)
	if m.screen != screenDetail {
		t.Fatalf("screen = %v, want screenDetail", m.screen)
	}
	stored, _ := s.Load(t.Context(), "dev")
	if stored.Name != "dev" || stored.Keys["A"] != "1" {
		t.Fatalf("store changed: %+v", stored)
	}
}

func TestEditUnchangedEscSkipsConfirm(t *testing.T) {
	s := store.NewMemory()
	_ = s.Save(t.Context(), binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}})
	m := New(s)
	m.screen = screenDetail
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"A": "1"}}
	next, _ := m.Update(press('e'))
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if next.(Model).screen != screenDetail {
		t.Fatalf("screen = %v, want screenDetail", next.(Model).screen)
	}
}

func TestDetailTruncatesLongNames(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.width, m.height = 40, 20
	m.current = binding.Binding{Name: "very-long-binding-name-that-does-not-fit-in-a-narrow-panel", Keys: map[string]string{"A": "1"}}
	out := viewText(m)
	if !strings.Contains(out, "…") {
		t.Fatalf("expected truncation ellipsis in %q", out)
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

func TestDetailBackClearsRevealAndCurrent(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.current = testBinding()
	m.reveal = true
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	got := next.(Model)
	if got.reveal || got.current.Name != "" || len(got.current.Keys) != 0 {
		t.Fatalf("reveal=%v current=%+v", got.reveal, got.current)
	}
}

func TestLaunchClearsReveal(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.current = testBinding()
	m.reveal = true
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := next.(Model)
	if cmd == nil {
		t.Fatal("enter returned nil cmd")
	}
	if got.reveal {
		t.Fatal("reveal not cleared on launch")
	}
}

func TestStaleBindingLoadedMsgIgnored(t *testing.T) {
	m := New(store.NewMemory()).withBindings([]string{"a", "b"})
	m.loadSeq = 2
	m.loading = true
	m.screen = screenEdit
	next, _ := m.Update(bindingLoadedMsg{binding: binding.Binding{Name: "a"}, req: 1})
	got := next.(Model)
	if got.screen != screenEdit || !got.loading {
		t.Fatalf("stale msg: screen=%v loading=%v", got.screen, got.loading)
	}
	next, _ = got.Update(bindingLoadedMsg{binding: binding.Binding{Name: "a"}, req: 2})
	got = next.(Model)
	if got.screen != screenEdit || !got.loading {
		t.Fatalf("req in edit screen: screen=%v loading=%v", got.screen, got.loading)
	}
	got.screen = screenList
	got.cursor = 1
	next, _ = got.Update(bindingLoadedMsg{binding: binding.Binding{Name: "a"}, req: 2})
	if next.(Model).screen != screenList || !next.(Model).loading {
		t.Fatal("cursor mismatch should not open detail or clear loading")
	}
	got.cursor = 0
	next, _ = got.Update(bindingLoadedMsg{binding: binding.Binding{Name: "a", Keys: map[string]string{"K": "v"}}, req: 2})
	got = next.(Model)
	if got.screen != screenDetail || got.loading {
		t.Fatalf("matching msg: screen=%v loading=%v", got.screen, got.loading)
	}
}

func TestRevealedValueCannotInjectTerminalEscapes(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.reveal = true
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"K": "evil\x1b[31mred"}}
	out := viewText(m)
	if strings.Contains(out, "evil\x1b[31m") {
		t.Fatalf("raw escape sequence rendered: %q", out)
	}
	if !strings.Contains(out, `evil\x1b[31m`) {
		t.Fatalf("escaped text missing: %q", out)
	}
}

func TestPasteStripsControlCharacters(t *testing.T) {
	m := New(store.NewMemory()).resetEdit()
	m.screen = screenEdit
	next, _ := m.Update(tea.PasteMsg{Content: "a\x1bb\x07c"})
	if got := next.(Model).nameInput.Value(); got != "abc" {
		t.Fatalf("name = %q, want abc", got)
	}
}

func TestDetailTruncatesLongRevealedValue(t *testing.T) {
	m := New(store.NewMemory())
	m.screen = screenDetail
	m.width, m.height = 50, 20
	m.reveal = true
	m.current = binding.Binding{Name: "dev", Keys: map[string]string{"K": strings.Repeat("secret", 100)}}
	out := viewText(m)
	if !strings.Contains(out, "…") {
		t.Fatalf("long value not truncated")
	}
	for _, line := range strings.Split(out, "\n") {
		if w := textWidth(line); w > 48 && strings.Contains(line, "secret") {
			// Panel content lines include borders; just ensure repeated value is capped.
			if strings.Count(line, "secret") > 50 {
				t.Fatalf("value not truncated: width=%d", w)
			}
		}
	}
}

func TestSavingBlocksEditorInput(t *testing.T) {
	s := store.NewMemory()
	m := New(s).resetEdit()
	m.screen = screenEdit
	next, _ := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	m = next.(Model)
	next, cmd := m.Update(ctrl('s'))
	m = next.(Model)
	if cmd == nil || !m.saving {
		t.Fatalf("cmd=%v saving=%v", cmd, m.saving)
	}
	nameBefore := m.nameInput.Value()
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if m.nameInput.Value() != nameBefore {
		t.Fatalf("input accepted while saving: %q", m.nameInput.Value())
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.screen != screenEdit {
		t.Fatalf("esc left edit while saving: %v", m.screen)
	}
	next, _ = m.Update(savedMsg{err: nil})
	m = next.(Model)
	if m.saving || m.screen != screenList {
		t.Fatalf("after save: saving=%v screen=%v", m.saving, m.screen)
	}
}

func TestStaleLoadedMsgIgnored(t *testing.T) {
	m := New(store.NewMemory())
	m.listSeq = 2
	m.loading = true
	next, _ := m.Update(loadedMsg{bindings: []string{"old"}, req: 1})
	got := next.(Model)
	if len(got.bindings) != 0 || !got.loading {
		t.Fatalf("stale list applied: %v loading=%v", got.bindings, got.loading)
	}
	next, _ = got.Update(loadedMsg{bindings: []string{"new"}, req: 2})
	got = next.(Model)
	if len(got.bindings) != 1 || got.bindings[0] != "new" || got.loading {
		t.Fatalf("current list rejected: %v loading=%v", got.bindings, got.loading)
	}
}

func TestListScrollsWithCursor(t *testing.T) {
	names := make([]string, 40)
	for i := range names {
		names[i] = "b" + strconv.Itoa(i)
	}
	m := New(store.NewMemory()).withBindings(names)
	m.width, m.height = 80, 12
	m.cursor = 30
	m = m.ensureOffset()
	out := viewText(m)
	if !strings.Contains(out, "▸ b30") {
		t.Fatalf("cursor item missing from view")
	}
	if strings.Contains(out, "b0 ") || strings.Contains(out, "b1 ") {
		t.Fatalf("offscreen items rendered")
	}
	if !strings.Contains(out, "of 40") {
		t.Fatalf("range indicator missing")
	}
}

type failDeleteStore struct{ store.Store }

func (failDeleteStore) Delete(context.Context, string) error { return errors.New("boom") }

func TestDeleteFailureKeepsModalName(t *testing.T) {
	m := New(failDeleteStore{store.NewMemory()}).withBindings([]string{"staging"})
	next, _ := m.Update(press('d'))
	m = next.(Model)
	next, cmd := m.Update(press('y'))
	m = next.(Model)
	if cmd == nil {
		t.Fatal("no delete cmd")
	}
	msg := cmd()
	next, _ = m.Update(msg)
	m = next.(Model)
	if m.screen != screenConfirm {
		t.Fatalf("screen = %v, want screenConfirm", m.screen)
	}
	if m.pendingDelete != "staging" || !strings.Contains(viewText(m), `Burn "staging"?`) {
		t.Fatalf("pendingDelete = %q view missing modal name", m.pendingDelete)
	}
	if m.loading {
		t.Fatal("loading not cleared on error")
	}
}

func TestSyncKeyRunsAsyncSync(t *testing.T) {
	called := false
	fn := func(ctx context.Context, preferLocal, preferRemote bool) (sync.Result, error) {
		called = true
		return sync.Result{Pushed: 2, Pulled: 1, Unchanged: 3}, nil
	}
	m := NewWithOptions(store.NewMemory(), "", fn).withBindings(nil)
	next, cmd := m.Update(press('s'))
	m = next.(Model)
	if cmd == nil || !m.syncing {
		t.Fatalf("cmd=%v syncing=%v", cmd, m.syncing)
	}
	msg := cmd()
	if !called {
		t.Fatal("sync func not called")
	}
	next, reload := m.Update(msg)
	m = next.(Model)
	if m.syncing || m.err != nil {
		t.Fatalf("syncing=%v err=%v", m.syncing, m.err)
	}
	if !strings.Contains(m.status, "Synced: 2 pushed, 1 pulled, 3 unchanged") {
		t.Fatalf("status = %q", m.status)
	}
	if reload == nil {
		t.Fatal("expected list reload after sync")
	}
}

func TestSyncWithoutConfigShowsError(t *testing.T) {
	m := New(store.NewMemory())
	next, cmd := m.Update(press('s'))
	m = next.(Model)
	if cmd != nil || m.err == nil || !strings.Contains(m.err.Error(), "sync is not configured") {
		t.Fatalf("cmd=%v err=%v", cmd, m.err)
	}
}

func TestSyncConflictsOpenModalAndResolve(t *testing.T) {
	var gotPrefL, gotPrefR bool
	calls := 0
	fn := func(_ context.Context, preferLocal, preferRemote bool) (sync.Result, error) {
		calls++
		if calls == 1 {
			return sync.Result{Conflicts: []string{"dev/A"}}, nil
		}
		gotPrefL, gotPrefR = preferLocal, preferRemote
		return sync.Result{Pushed: 1, Conflicts: []string{"dev/A"}}, nil
	}
	m := NewWithOptions(store.NewMemory(), "", fn)
	next, cmd := m.Update(press('s'))
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.screen != screenSyncConflict || len(m.conflicts) != 1 || !strings.Contains(viewText(m), "dev/A") {
		t.Fatalf("screen=%v conflicts=%v view=%q", m.screen, m.conflicts, viewText(m))
	}
	next, cmd = m.Update(press('l'))
	m = next.(Model)
	if cmd == nil || !m.syncing {
		t.Fatalf("resolve local did not start sync")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if !gotPrefL || gotPrefR || !strings.Contains(m.status, "resolved 1 conflicts (kept local)") {
		t.Fatalf("prefL=%v prefR=%v status=%q", gotPrefL, gotPrefR, m.status)
	}
}

func TestSyncConflictModalEscCancels(t *testing.T) {
	fn := func(context.Context, bool, bool) (sync.Result, error) {
		return sync.Result{Conflicts: []string{"dev/A"}}, nil
	}
	m := NewWithOptions(store.NewMemory(), "", fn)
	next, cmd := m.Update(press('s'))
	m = next.(Model)
	next, _ = m.Update(cmd())
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = next.(Model)
	if m.screen != screenList || len(m.conflicts) != 0 || m.err != nil {
		t.Fatalf("screen=%v conflicts=%v err=%v", m.screen, m.conflicts, m.err)
	}
}
