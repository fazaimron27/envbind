package tui

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/profile"
)

func newValueInput() textinput.Model {
	ti := textinput.New()
	ti.EchoMode = textinput.EchoPassword
	ti.Prompt = ""
	return ti
}

func newKeyInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	return ti
}

func (m Model) resetEdit() Model {
	m.nameInput = textinput.New()
	m.nameInput.Prompt = ""
	m.nameInput.Placeholder = "binding name"
	m.rows = nil
	m.focusIdx = 0
	m.editingNew = true
	m.focusEditField()
	return m
}

func (m Model) seedEdit(env profile.Environment, isNew bool) Model {
	m = m.resetEdit()
	m.editingNew = isNew
	m.nameInput.SetValue(env.Name)
	keysList := make([]string, 0, len(env.Vars))
	for k := range env.Vars {
		keysList = append(keysList, k)
	}
	slices.Sort(keysList)
	for _, k := range keysList {
		r := editRow{key: newKeyInput(), value: newValueInput()}
		r.key.SetValue(k)
		r.value.SetValue(env.Vars[k])
		m.rows = append(m.rows, r)
	}
	m.focusEditField()
	return m
}

func (m Model) fieldCount() int { return 1 + 2*len(m.rows) }

func (m *Model) focusEditField() {
	m.nameInput.Blur()
	for i := range m.rows {
		m.rows[i].key.Blur()
		m.rows[i].value.Blur()
	}
	idx := m.focusIdx
	if idx >= m.fieldCount() {
		idx = m.fieldCount() - 1
	}
	if idx < 0 {
		idx = 0
	}
	m.focusIdx = idx
	switch {
	case idx == 0:
		m.nameInput.Focus()
	default:
		r := (idx - 1) / 2
		if (idx-1)%2 == 0 {
			m.rows[r].key.Focus()
		} else {
			m.rows[r].value.Focus()
		}
	}
}

func (m Model) addRow() Model {
	r := editRow{key: newKeyInput(), value: newValueInput()}
	m.rows = append(m.rows, r)
	m.focusIdx = m.fieldCount() - 2
	m.focusEditField()
	return m
}

func (m Model) editEnv() profile.Environment {
	env := profile.Environment{Name: strings.TrimSpace(m.nameInput.Value()), Vars: map[string]string{}}
	for _, r := range m.rows {
		k := strings.TrimSpace(r.key.Value())
		if k == "" && r.value.Value() == "" {
			continue
		}
		env.Vars[k] = r.value.Value()
	}
	return env
}

func (m Model) editView(f frame) string {
	w := f.width
	var b strings.Builder
	nameLabel := "Name"
	if m.focusIdx == 0 {
		nameLabel = fieldFocusStyle.Render("▸ Name")
	} else {
		nameLabel = fieldLabelStyle.Render("  Name")
	}
	b.WriteString(nameLabel + "\n" + m.nameInput.View() + "\n\n")

	section := "Keys"
	if len(m.rows) == 0 {
		section = mutedStyle.Render("Keys — none yet, press ctrl+a to add one")
	}
	b.WriteString(panelMetaStyle.Render(section) + "\n")
	for i, r := range m.rows {
		keyFocused := m.focusIdx == 1+2*i
		valFocused := m.focusIdx == 1+2*i+1
		marker := "  "
		if keyFocused || valFocused {
			marker = fieldFocusStyle.Render("▸ ")
		}
		keyView := r.key.View()
		if keyFocused {
			keyView = fieldFocusStyle.Render(keyView)
		}
		valView := r.value.View()
		if valFocused {
			valView = fieldFocusStyle.Render(valView)
		}
		b.WriteString(marker + indexStyle.Render(itoa(i+1)+".") + " " + keyView + mutedStyle.Render(" = ") + valView + "\n")
	}

	title := "New binding"
	if !m.editingNew {
		title = "Edit binding"
	}
	return panel(w, f.height, colBorder, title, "ctrl+s to save", strings.TrimRight(b.String(), "\n"))
}

func (m Model) handleEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Save):
		env := m.editEnv()
		if err := profile.Validate(env); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		s := m.store
		return m, func() tea.Msg {
			return savedMsg{err: s.Save(context.Background(), env)}
		}
	case key.Matches(msg, keys.Back):
		m.err = nil
		if m.editingNew {
			m.screen = screenList
		} else {
			m.screen = screenDetail
		}
		return m, nil
	case msg.String() == "tab":
		m.focusIdx = (m.focusIdx + 1) % m.fieldCount()
		m.focusEditField()
		return m, nil
	case msg.String() == "shift+tab":
		m.focusIdx = (m.focusIdx - 1 + m.fieldCount()) % m.fieldCount()
		m.focusEditField()
		return m, nil
	case msg.String() == "ctrl+a":
		m = m.addRow()
		return m, nil
	}
	return m.forwardToFocused(msg)
}

func (m Model) forwardToFocused(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case m.focusIdx == 0:
		m.nameInput, cmd = m.nameInput.Update(msg)
	default:
		r := (m.focusIdx - 1) / 2
		if (m.focusIdx-1)%2 == 0 {
			m.rows[r].key, cmd = m.rows[r].key.Update(msg)
		} else {
			m.rows[r].value, cmd = m.rows[r].value.Update(msg)
		}
	}
	return m, cmd
}
