package tui

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/envbind/internal/binding"
	"github.com/fazaimron27/envbind/internal/store"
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
	m.editOriginal = binding.Binding{}
	m = m.resizeInputs()
	m.focusEditField()
	return m
}

func (m Model) inputWidth() int {
	if m.width <= 0 {
		return 40
	}
	w := m.layout().width - 10
	if w < 10 {
		w = 10
	}
	return w
}

func (m Model) resizeInputs() Model {
	w := m.inputWidth()
	kw := max(12, w/3)
	vw := max(12, w-kw-3)
	m.nameInput.SetWidth(w)
	for i := range m.rows {
		m.rows[i].key.SetWidth(kw)
		m.rows[i].value.SetWidth(vw)
	}
	return m
}

func (m Model) seedEdit(b binding.Binding, isNew bool) Model {
	m = m.resetEdit()
	m.editingNew = isNew
	m.nameInput.SetValue(b.Name)
	keysList := make([]string, 0, len(b.Keys))
	for k := range b.Keys {
		keysList = append(keysList, k)
	}
	slices.Sort(keysList)
	for _, k := range keysList {
		r := editRow{key: newKeyInput(), value: newValueInput()}
		r.key.SetValue(k)
		r.value.SetValue(b.Keys[k])
		m.rows = append(m.rows, r)
	}
	m.editOriginal = binding.Binding{Name: b.Name, Keys: maps.Clone(b.Keys)}
	m = m.resizeInputs()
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
	m = m.resizeInputs()
	m.focusEditField()
	return m
}

func (m Model) editBinding() binding.Binding {
	b := binding.Binding{Name: strings.TrimSpace(m.nameInput.Value()), Keys: map[string]string{}}
	for _, r := range m.rows {
		k := strings.TrimSpace(r.key.Value())
		if k == "" && r.value.Value() == "" {
			continue
		}
		b.Keys[k] = r.value.Value()
	}
	return b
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
		b.WriteString(marker + indexStyle.Render(strconv.Itoa(i+1)+".") + " " + keyView + mutedStyle.Render(" = ") + valView + "\n")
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
		b := m.editBinding()
		if err := binding.Validate(b); err != nil {
			m.err = err
			return m, nil
		}
		m.err = nil
		m.saving = true
		s := m.store
		return m, func() tea.Msg {
			ctx, cancel := store.WithTimeout()
			defer cancel()
			err := s.Update(ctx, b.Name, func(cur *binding.Binding, _ bool) error {
				cur.Keys = maps.Clone(b.Keys)
				return nil
			})
			return savedMsg{err: err}
		}
	case key.Matches(msg, keys.Back):
		m.err = nil
		if bindingsEqual(m.editBinding(), m.editOriginal) {
			return m.leaveEdit(), nil
		}
		m.discardTarget = screenDetail
		if m.editingNew {
			m.discardTarget = screenList
		}
		m.hasDiscardTarget = true
		m.screen = screenDiscard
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

func bindingsEqual(a, b binding.Binding) bool {
	return a.Name == b.Name && maps.Equal(a.Keys, b.Keys)
}

func (m Model) leaveEdit() Model {
	target := m.discardTarget
	if !m.hasDiscardTarget {
		if m.editingNew {
			target = screenList
		} else {
			target = screenDetail
		}
	}
	m = m.resetEdit()
	m.discardTarget = 0
	m.hasDiscardTarget = false
	m.screen = target
	return m
}

func (m Model) handleDiscardKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Confirm):
		return m.leaveEdit(), nil
	case key.Matches(msg, keys.Cancel):
		m.screen = screenEdit
		m.discardTarget = 0
		m.hasDiscardTarget = false
	}
	return m, nil
}
