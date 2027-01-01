package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/fazaimron27/envbind/internal/binding"
)

func textWidth(s string) int { return lipgloss.Width(s) }

const mask = "••••••••"

func (m Model) detailView(f frame) string {
	w := f.width
	inner := w - 6
	if inner < 8 {
		inner = 8
	}
	keysList := make([]string, 0, len(m.current.Keys))
	for k := range m.current.Keys {
		keysList = append(keysList, k)
	}
	slices.Sort(keysList)

	badgeText := "● " + plural(len(keysList), "key", "keys")
	badge := badgeStyle.Render(badgeText)
	name := panelTitleStyle.Render(truncateText(sanitizeDisplay(m.current.Name), inner-textWidth(badgeText)-1))
	state := badgeStyle.Render("veiled")
	border := colBorder
	if m.reveal {
		state = badgeWarnStyle.Render("● exposed")
		border = colAccent
	}
	gap := inner - textWidth(name) - textWidth(badge)
	if gap < 1 {
		gap = 1
	}
	top := name + strings.Repeat(" ", gap) + badge + "\n" + state + "\n"

	var body strings.Builder
	if len(keysList) == 0 {
		body.WriteString(emptyHintStyle.Render("No keys yet. Press e to add one."))
	} else {
		keyW := 0
		for _, k := range keysList {
			if len(k) > keyW {
				keyW = len(k)
			}
		}
		avail := inner - keyW - 3
		if avail < 4 {
			avail = 4
		}
		for i, k := range keysList {
			v := mask
			vs := valueMasked
			if m.reveal {
				v = truncateText(sanitizeDisplay(m.current.Keys[k]), avail)
				vs = valueRevealed
			}
			row := labelStyle.Render(padRight(sanitizeDisplay(k), keyW)) + mutedStyle.Render(" = ") + vs.Render(v)
			body.WriteString(row)
			if i < len(keysList)-1 {
				body.WriteString("\n")
			}
		}
	}

	return panel(w, f.height, border, "Keys", "", top+"\n"+body.String())
}

func padRight(s string, width int) string {
	if textWidth(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-textWidth(s))
}

func (m Model) handleDetailKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Back):
		m.screen = screenList
		m.reveal = false
		m.err = nil
		m.current = binding.Binding{}
	case key.Matches(msg, keys.Reveal):
		m.reveal = !m.reveal
	case key.Matches(msg, keys.Edit):
		m.err = nil
		m = m.seedEdit(m.current, false)
		m.screen = screenEdit
	case key.Matches(msg, keys.Open):
		return m.launchCurrent()
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	}
	return m, nil
}
