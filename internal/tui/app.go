package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/profile"
	"github.com/fazaimron27/envbind/internal/store"
)

type screen int

const (
	screenList screen = iota
	screenDetail
	screenEdit
	screenConfirm
)

type loadedMsg struct {
	envs []string
	err  error
}

type envLoadedMsg struct {
	env profile.Environment
	err error
}

type savedMsg struct{ err error }
type deletedMsg struct{ err error }
type launchedMsg struct{ err error }

// Model is the Bubble Tea model for envbind.
type Model struct {
	store         store.Store
	screen        screen
	envs          []string
	cursor        int
	err           error
	pendingDelete string
	current       profile.Environment
	reveal        bool
	width, height int

	nameInput  textinput.Model
	rows       []editRow
	focusIdx   int
	editingNew bool

	shellPath string
}

type editRow struct {
	key   textinput.Model
	value textinput.Model
}

// New returns a model showing the environment list.
func New(s store.Store) Model {
	return Model{store: s, screen: screenList}
}

// NewWithShell returns a model that deploys the given shell path instead of
// $SHELL. An empty path keeps the $SHELL fallback.
func NewWithShell(s store.Store, shellPath string) Model {
	return Model{store: s, screen: screenList, shellPath: shellPath}
}

func (m Model) Init() tea.Cmd {
	return loadList(m.store)
}

func loadList(s store.Store) tea.Cmd {
	return func() tea.Msg {
		names, err := s.List(context.Background())
		return loadedMsg{envs: names, err: err}
	}
}

func loadEnv(s store.Store, name string) tea.Cmd {
	return func() tea.Msg {
		env, err := s.Load(context.Background(), name)
		return envLoadedMsg{env: env, err: err}
	}
}

func (m Model) withEnvs(envs []string) Model {
	m.envs = envs
	if m.cursor >= len(m.envs) {
		m.cursor = max(0, len(m.envs)-1)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	return m
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case loadedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		return m.withEnvs(msg.envs), nil
	case envLoadedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.current = msg.env
		m.reveal = false
		m.screen = screenDetail
		return m, nil
	case savedMsg:
		return m.handleSaved(msg)
	case deletedMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.screen = screenList
		return m, loadList(m.store)
	case launchedMsg:
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.err = nil
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.PasteMsg:
		if m.screen == screenEdit {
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
	case key.Matches(msg, keys.Down):
		if m.cursor < len(m.envs)-1 {
			m.cursor++
		}
	case key.Matches(msg, keys.Open):
		if len(m.envs) > 0 {
			return m, loadEnv(m.store, m.envs[m.cursor])
		}
	case key.Matches(msg, keys.New):
		m.err = nil
		m = m.resetEdit()
		m.screen = screenEdit
	case key.Matches(msg, keys.Delete):
		if len(m.envs) > 0 {
			m.pendingDelete = m.envs[m.cursor]
			m.screen = screenConfirm
		}
	}
	return m, nil
}

func (m Model) View() tea.View {
	f := m.layout()
	var right string
	switch m.screen {
	case screenList:
		right = plural(len(m.envs), "binding", "bindings")
	case screenDetail:
		right = m.current.Name
	case screenEdit:
		right = "editor"
	case screenConfirm:
		right = "confirm"
	}
	header := headerView(m, f.width, right)
	body := m.bodyView(f)
	out := header + "\n" + body
	if m.err != nil {
		out += "\n" + errStyle.Render(" Error ") + " " + m.err.Error()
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
	default:
		return m.listView(f)
	}
}

func (m Model) footerView() string {
	switch m.screen {
	case screenList:
		if len(m.envs) == 0 {
			return keyHints("n", "stash a binding", "q", "quit")
		}
		return keyHints("enter", "open", "n", "stash", "d", "burn", "q", "quit")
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
	var b strings.Builder
	if len(m.envs) == 0 {
		b.WriteString(emptyTitleStyle.Render("Vault is empty") + "\n")
		b.WriteString(emptyHintStyle.Render("Press n to stash your first binding. Keys stay in your OS keyring.") + "\n")
	} else {
		for i, name := range m.envs {
			if i == m.cursor {
				b.WriteString(selectedStyle.Width(inner).Render("▸ " + name))
			} else {
				b.WriteString(itemStyle.Width(inner).Render("  " + name))
			}
			b.WriteString("\n")
		}
	}
	body := strings.TrimRight(b.String(), "\n")
	return panel(f.width, f.height, colBorder, "Vault", "", body)
}

func viewText(m Model) string { return m.View().Content }

func (m Model) handleSaved(msg savedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.err = nil
	m.screen = screenList
	return m, loadList(m.store)
}

func (m Model) handleConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Confirm):
		s := m.store
		name := m.pendingDelete
		return m, func() tea.Msg {
			return deletedMsg{err: s.Delete(context.Background(), name)}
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
	body := dangerTitle.Render("Burn \""+m.pendingDelete+"\"?") + "\n\n" +
		mutedStyle.Render("This wipes the binding and its keys from the keyring. There is no undo.") + "\n\n" +
		keyHints("y", "burn", "n", "keep")
	modal := panelStyle(mw, 8, colDanger).Render(body)
	return centerBlock(modal, f.width, f.height)
}

func centerBlock(block string, width, height int) string {
	lines := strings.Split(block, "\n")
	bw := 0
	for _, l := range lines {
		if w := lipglossWidth(l); w > bw {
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
	_, err := tea.NewProgram(NewWithShell(s, shellPath)).Run()
	return err
}
