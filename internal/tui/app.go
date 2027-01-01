package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
	"github.com/fazaimron27/envbind/internal/sync"
)

type screen int

const (
	screenList screen = iota
	screenDetail
	screenEdit
	screenConfirm
	screenDiscard
	screenSyncConflict
)

type loadedMsg struct {
	bindings []string
	req      int
	err      error
}

type bindingLoadedMsg struct {
	binding binding.Binding
	req     int
	err     error
}

type savedMsg struct{ err error }
type deletedMsg struct{ err error }
type launchedMsg struct{ err error }

type syncedMsg struct {
	res          sync.Result
	err          error
	preferLocal  bool
	preferRemote bool
}

// SyncFunc runs one bidirectional sync. It is injected by the CLI layer so the
// TUI does not read Turso configuration itself.
type SyncFunc func(ctx context.Context, preferLocal, preferRemote bool) (sync.Result, error)

const tuiSyncTimeout = 60 * time.Second

// Model is the Bubble Tea model for envbind.
type Model struct {
	store         store.Store
	screen        screen
	bindings      []string
	cursor        int
	err           error
	pendingDelete string
	current       binding.Binding
	reveal        bool
	width, height int
	loading       bool
	loadSeq       int
	listSeq       int
	listOffset    int
	saving        bool
	syncing       bool
	status        string
	conflicts     []string

	nameInput        textinput.Model
	rows             []editRow
	focusIdx         int
	editingNew       bool
	editOriginal     binding.Binding
	discardTarget    screen
	hasDiscardTarget bool

	shellPath string
	syncFn    SyncFunc
}

type editRow struct {
	key   textinput.Model
	value textinput.Model
}

// New returns a model showing the binding list.
func New(s store.Store) Model {
	return Model{store: s, screen: screenList, loading: true}
}

// NewWithShell returns a model that deploys the given shell path instead of
// $SHELL. An empty path keeps the $SHELL fallback.
func NewWithShell(s store.Store, shellPath string) Model {
	return NewWithOptions(s, shellPath, nil)
}

// NewWithOptions returns a model with shell and sync configuration.
func NewWithOptions(s store.Store, shellPath string, syncFn SyncFunc) Model {
	return Model{store: s, screen: screenList, shellPath: shellPath, syncFn: syncFn, loading: true}
}

func (m Model) Init() tea.Cmd {
	return loadList(m.store, m.listSeq)
}

func loadList(s store.Store, req int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := store.WithTimeout()
		defer cancel()
		names, err := s.List(ctx)
		return loadedMsg{bindings: names, req: req, err: err}
	}
}

func loadBinding(s store.Store, name string, req int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := store.WithTimeout()
		defer cancel()
		b, err := s.Load(ctx, name)
		return bindingLoadedMsg{binding: b, req: req, err: err}
	}
}

func (m Model) withBindings(bindings []string) Model {
	m.bindings = bindings
	if m.cursor >= len(m.bindings) {
		m.cursor = max(0, len(m.bindings)-1)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	return m.ensureOffset()
}

func (m Model) listRows() int {
	rows := m.layout().height - 4
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m Model) ensureOffset() Model {
	rows := m.listRows()
	if m.cursor < m.listOffset {
		m.listOffset = m.cursor
	}
	if m.cursor >= m.listOffset+rows {
		m.listOffset = m.cursor - rows + 1
	}
	maxOff := max(0, len(m.bindings)-rows)
	if m.listOffset > maxOff {
		m.listOffset = maxOff
	}
	if m.listOffset < 0 {
		m.listOffset = 0
	}
	return m
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.resizeInputs().ensureOffset(), nil
	case loadedMsg:
		if msg.req != m.listSeq {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		return m.withBindings(msg.bindings).ensureOffset(), nil
	case bindingLoadedMsg:
		if msg.req != m.loadSeq || m.screen != screenList {
			return m, nil
		}
		if len(m.bindings) == 0 || m.cursor >= len(m.bindings) || m.bindings[m.cursor] != msg.binding.Name {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.current = msg.binding
		m.reveal = false
		m.screen = screenDetail
		return m, nil
	case savedMsg:
		m.saving = false
		return m.handleSaved(msg)
	case deletedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.pendingDelete = ""
		m.screen = screenList
		m.loading = true
		m.listSeq++
		return m, loadList(m.store, m.listSeq)
	case launchedMsg:
		m.reveal = false
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.err = nil
		}
		return m, nil
	case syncedMsg:
		m.syncing = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		r := msg.res
		m.status = fmt.Sprintf("Synced: %d pushed, %d pulled, %d unchanged", r.Pushed, r.Pulled, r.Unchanged)
		if len(r.Conflicts) > 0 && !msg.preferLocal && !msg.preferRemote {
			m.conflicts = r.Conflicts
			m.status = ""
			m.screen = screenSyncConflict
			return m, nil
		}
		if len(r.Conflicts) > 0 {
			how := "kept local"
			if msg.preferRemote {
				how = "used remote"
			}
			m.status += fmt.Sprintf("; resolved %d conflicts (%s)", len(r.Conflicts), how)
		}
		m.loading = true
		m.listSeq++
		return m, loadList(m.store, m.listSeq)
	case tea.KeyPressMsg:
		if m.screen == screenEdit && m.saving {
			return m, nil
		}
		return m.handleKey(msg)
	case tea.PasteMsg:
		if m.screen == screenEdit {
			if m.saving {
				return m, nil
			}
			msg.Content = stripControls(msg.Content)
			return m.forwardToFocused(msg)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenList:
		return m.handleListKey(msg)
	case screenDetail:
		return m.handleDetailKey(msg)
	case screenEdit:
		return m.handleEditKey(msg)
	case screenConfirm:
		return m.handleConfirmKey(msg)
	case screenDiscard:
		return m.handleDiscardKey(msg)
	case screenSyncConflict:
		return m.handleSyncConflictKey(msg)
	}
	return m, nil
}

func (m Model) handleListKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
		m = m.ensureOffset()
	case key.Matches(msg, keys.Down):
		if m.cursor < len(m.bindings)-1 {
			m.cursor++
		}
		m = m.ensureOffset()
	case key.Matches(msg, keys.Open):
		if len(m.bindings) > 0 {
			m.loadSeq++
			m.loading = true
			return m, loadBinding(m.store, m.bindings[m.cursor], m.loadSeq)
		}
	case key.Matches(msg, keys.New):
		m.loadSeq++
		m.err = nil
		m = m.resetEdit()
		m.screen = screenEdit
	case key.Matches(msg, keys.Delete):
		if len(m.bindings) > 0 {
			m.loadSeq++
			m.pendingDelete = m.bindings[m.cursor]
			m.screen = screenConfirm
		}
	case key.Matches(msg, keys.Sync):
		return m.launchSync(false, false)
	}
	return m, nil
}

func (m Model) launchSync(preferLocal, preferRemote bool) (tea.Model, tea.Cmd) {
	if m.syncing {
		return m, nil
	}
	if m.syncFn == nil {
		m.err = errors.New("sync is not configured")
		return m, nil
	}
	m.syncing = true
	m.err = nil
	m.status = ""
	m.conflicts = nil
	m.screen = screenList
	fn := m.syncFn
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), tuiSyncTimeout)
		defer cancel()
		res, err := fn(ctx, preferLocal, preferRemote)
		return syncedMsg{res: res, err: err, preferLocal: preferLocal, preferRemote: preferRemote}
	}
}

func (m Model) handleSyncConflictKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "l":
		return m.launchSync(true, false)
	case "r":
		return m.launchSync(false, true)
	case "esc":
		m.conflicts = nil
		m.screen = screenList
		m.err = nil
	}
	return m, nil
}

func (m Model) View() tea.View {
	f := m.layout()
	var right string
	switch m.screen {
	case screenList:
		right = plural(len(m.bindings), "binding", "bindings")
	case screenDetail:
		right = m.current.Name
	case screenEdit:
		right = "editor"
	case screenConfirm:
		right = "confirm"
	case screenDiscard:
		right = "discard"
	case screenSyncConflict:
		right = "sync"
	}
	if m.loading {
		if right != "" {
			right += " · loading…"
		} else {
			right = "loading…"
		}
	}
	if m.saving {
		if right != "" {
			right += " · saving…"
		} else {
			right = "saving…"
		}
	}
	if m.syncing {
		if right != "" {
			right += " · syncing…"
		} else {
			right = "syncing…"
		}
	}
	header := headerView(m, f.width, right)
	body := m.bodyView(f)
	out := header + "\n" + body
	if m.err != nil {
		out += "\n" + errStyle.Render(" Error ") + " " + sanitizeDisplay(m.err.Error())
	}
	if m.status != "" {
		out += "\n" + statusStyle.Render(" ") + " " + sanitizeDisplay(m.status)
	}
	out += "\n" + m.footerView()
	v := tea.NewView(indentBlock(out, f.indent))
	v.AltScreen = true
	return v
}

func (m Model) bodyView(f frame) string {
	switch m.screen {
	case screenDetail:
		return m.detailView(f)
	case screenEdit:
		return m.editView(f)
	case screenConfirm:
		return m.confirmView(f)
	case screenDiscard:
		return m.discardView(f)
	case screenSyncConflict:
		return m.syncConflictView(f)
	default:
		return m.listView(f)
	}
}

func (m Model) footerView() string {
	switch m.screen {
	case screenList:
		if len(m.bindings) == 0 {
			return keyHints("n", "stash a binding", "s", "sync", "q", "quit")
		}
		return keyHints("enter", "open", "n", "stash", "d", "burn", "s", "sync", "q", "quit")
	case screenDetail:
		return keyHints("enter", "deploy", "r", "peek/hide", "e", "edit", "esc", "back", "q", "quit")
	case screenEdit:
		return keyHints("tab", "next", "ctrl+a", "add key", "ctrl+s", "save", "esc", "cancel")
	default:
		return " "
	}
}

func (m Model) listView(f frame) string {
	inner := f.width - 6
	if inner < 8 {
		inner = 8
	}
	rows := m.listRows()
	start := m.listOffset
	end := min(len(m.bindings), start+rows)
	meta := ""
	if len(m.bindings) > rows && end > start {
		meta = fmt.Sprintf("%d–%d of %d", start+1, end, len(m.bindings))
	}
	var b strings.Builder
	if len(m.bindings) == 0 {
		b.WriteString(emptyTitleStyle.Render("Vault is empty") + "\n")
		b.WriteString(emptyHintStyle.Render("Press n to stash your first binding. Keys stay in your OS keyring.") + "\n")
	} else {
		for i := start; i < end; i++ {
			name := m.bindings[i]
			label := sanitizeDisplay(name)
			if i == m.cursor {
				b.WriteString(selectedStyle.Width(inner).Render("▸ " + label))
			} else {
				b.WriteString(itemStyle.Width(inner).Render("  " + label))
			}
			b.WriteString("\n")
		}
	}
	body := strings.TrimRight(b.String(), "\n")
	return panel(f.width, f.height, colBorder, "Vault", meta, body)
}

func viewText(m Model) string { return m.View().Content }

func (m Model) handleSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.err = nil
	m.current = binding.Binding{}
	m.reveal = false
	m = m.resetEdit()
	m.screen = screenList
	m.loading = true
	m.listSeq++
	return m, loadList(m.store, m.listSeq)
}

func (m Model) handleConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Confirm):
		s := m.store
		name := m.pendingDelete
		m.loading = true
		return m, func() tea.Msg {
			ctx, cancel := store.WithTimeout()
			defer cancel()
			return deletedMsg{err: s.Delete(ctx, name)}
		}
	case key.Matches(msg, keys.Cancel):
		m.pendingDelete = ""
		m.screen = screenList
	}
	return m, nil
}
func (m Model) confirmView(f frame) string {
	mw := 46
	if f.width < mw {
		mw = f.width
	}
	body := dangerTitle.Render("Burn \""+sanitizeDisplay(m.pendingDelete)+"\"?") + "\n\n" +
		mutedStyle.Render("This wipes the binding and its keys from the keyring. There is no undo.") + "\n\n" +
		keyHints("y", "burn", "n", "keep")
	modal := panelStyle(mw, 8, colDanger).Render(body)
	return centerBlock(modal, f.width, f.height)
}

func (m Model) discardView(f frame) string {
	mw := 46
	if f.width < mw {
		mw = f.width
	}
	body := badgeWarnStyle.Render("Discard changes?") + "\n\n" +
		mutedStyle.Render("Your edits to this binding will be lost.") + "\n\n" +
		keyHints("y", "discard", "n", "keep editing")
	modal := panelStyle(mw, 8, colAccent).Render(body)
	return centerBlock(modal, f.width, f.height)
}

func (m Model) syncConflictView(f frame) string {
	mw := 56
	if f.width < mw {
		mw = f.width
	}
	body := badgeWarnStyle.Render("Sync conflicts") + "\n\n"
	limit := min(len(m.conflicts), 6)
	for i := 0; i < limit; i++ {
		body += "  • " + sanitizeDisplay(m.conflicts[i]) + "\n"
	}
	if len(m.conflicts) > limit {
		body += mutedStyle.Render(fmt.Sprintf("  … and %d more", len(m.conflicts)-limit)) + "\n"
	}
	body += "\n" + mutedStyle.Render("These keys changed both locally and remotely.") + "\n\n" +
		keyHints("l", "keep local", "r", "use remote", "esc", "cancel")
	modal := panelStyle(mw, 10+limit, colAccent).Render(body)
	return centerBlock(modal, f.width, f.height)
}

func centerBlock(block string, width, height int) string {
	lines := strings.Split(block, "\n")
	bw := 0
	for _, l := range lines {
		if w := textWidth(l); w > bw {
			bw = w
		}
	}
	padX := (width - bw) / 2
	if padX < 0 {
		padX = 0
	}
	padY := (height - len(lines)) / 2
	if padY < 0 {
		padY = 0
	}
	out := make([]string, 0, height)
	for i := 0; i < padY; i++ {
		out = append(out, "")
	}
	for _, l := range lines {
		out = append(out, strings.Repeat(" ", padX)+l)
	}
	for len(out) < height {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// Run starts the TUI program.
func Run(s store.Store) error {
	_, err := tea.NewProgram(New(s)).Run()
	return err
}

// RunWithShell starts the TUI program using shellPath for deploys.
func RunWithShell(s store.Store, shellPath string) error {
	return RunWithOptions(s, shellPath, nil)
}

// RunWithOptions starts the TUI program with shell and sync configuration.
func RunWithOptions(s store.Store, shellPath string, syncFn SyncFunc) error {
	_, err := tea.NewProgram(NewWithOptions(s, shellPath, syncFn)).Run()
	return err
}
