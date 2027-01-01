package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// Palette: "vault brass". Warm amber accent over cool ink, readable on dark
// and light terminal themes.
var (
	colAccent  = lipgloss.Color("#E0AF68")
	colTeal    = lipgloss.Color("#7DCFFF")
	colInk     = lipgloss.Color("#C8D3F5")
	colMuted   = lipgloss.Color("#6D76A0")
	colBorder  = lipgloss.Color("#3B4261")
	colSelBg   = lipgloss.Color("#283457")
	colDark    = lipgloss.Color("#1A1B26")
	colDanger  = lipgloss.Color("#F7768E")
	colSuccess = lipgloss.Color("#9ECE6A")
)

var (
	brandStyle      = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	contextStyle    = lipgloss.NewStyle().Foreground(colMuted)
	ruleStyle       = lipgloss.NewStyle().Foreground(colBorder)
	panelTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(colInk)
	panelMetaStyle  = lipgloss.NewStyle().Foreground(colMuted)
	selectedStyle   = lipgloss.NewStyle().Bold(true).Foreground(colInk).Background(colSelBg)
	itemStyle       = lipgloss.NewStyle().Foreground(colInk)
	cursorStyle     = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	keyCapStyle     = lipgloss.NewStyle().Bold(true).Foreground(colDark).Background(colAccent).Padding(0, 1)
	hintLabelStyle  = lipgloss.NewStyle().Foreground(colMuted)
	labelStyle      = lipgloss.NewStyle().Bold(true).Foreground(colTeal)
	mutedStyle      = lipgloss.NewStyle().Foreground(colMuted)
	valueMasked     = lipgloss.NewStyle().Foreground(colMuted)
	valueRevealed   = lipgloss.NewStyle().Foreground(colInk)
	badgeStyle      = lipgloss.NewStyle().Foreground(colTeal)
	badgeWarnStyle  = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	errStyle        = lipgloss.NewStyle().Bold(true).Foreground(colDanger)
	statusStyle     = lipgloss.NewStyle().Bold(true).Foreground(colSuccess)
	emptyTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(colInk)
	emptyHintStyle  = lipgloss.NewStyle().Foreground(colMuted)
	indexStyle      = lipgloss.NewStyle().Foreground(colMuted)
	fieldFocusStyle = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	fieldLabelStyle = lipgloss.NewStyle().Foreground(colMuted)
	dangerTitle     = lipgloss.NewStyle().Bold(true).Foreground(colDanger)
)

const (
	defaultWidth  = 80
	defaultHeight = 24
	maxContent    = 160
)

type frame struct {
	width  int // panel width in columns, including borders
	height int // panel height in lines, including borders
	indent int // left margin to center the frame
}

func (m Model) layout() frame {
	totalW := m.width
	if totalW <= 0 {
		totalW = defaultWidth
	}
	totalH := m.height
	if totalH <= 0 {
		totalH = defaultHeight
	}
	w := totalW - 4
	if w > maxContent {
		w = maxContent
	}
	if w > totalW-2 {
		w = totalW - 2
	}
	if w < 24 {
		w = max(24, totalW-2)
	}
	indent := (totalW - w) / 2
	if indent < 0 {
		indent = 0
	}
	h := totalH - 3
	if m.err != nil {
		h--
	}
	if h < 6 {
		h = 6
	}
	return frame{width: w, height: h, indent: indent}
}

func panelStyle(width, height int, border color.Color) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(0, 2).
		Width(width).
		Height(height)
}

// panel renders a bordered block with a title row inside the border.
func panel(width, height int, border color.Color, title, meta, body string) string {
	inner := width - 6
	if inner < 8 {
		inner = 8
	}
	head := panelTitleStyle.Render(title)
	if meta != "" {
		gap := inner - lipgloss.Width(title) - lipgloss.Width(meta)
		if gap < 1 {
			gap = 1
		}
		head += strings.Repeat(" ", gap) + panelMetaStyle.Render(meta)
	}
	content := head + "\n\n" + body
	return panelStyle(width, height, border).Render(content)
}

func indentBlock(s string, n int) string {
	if n <= 0 {
		return s
	}
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

// keyHints renders " key label " chips. Pairs are key, label, key, label...
func keyHints(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, keyCapStyle.Render(pairs[i])+" "+hintLabelStyle.Render(pairs[i+1]))
	}
	return strings.Join(parts, "   ")
}

func headerView(m Model, width int, right string) string {
	left := brandStyle.Render("◆ envbind")
	line := left
	if right != "" {
		gap := width - lipgloss.Width(left) - lipgloss.Width(right)
		if gap < 1 {
			gap = 1
		}
		line = left + strings.Repeat(" ", gap) + contextStyle.Render(right)
	}
	rule := ruleStyle.Render(strings.Repeat("─", width))
	return line + "\n" + rule
}

// sanitizeDisplay makes arbitrary text safe to render in the terminal. Control
// characters are shown as escapes so they cannot emit terminal sequences.
func sanitizeDisplay(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// stripControls removes control characters from pasted input.
func stripControls(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' {
			b.WriteRune(' ')
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func truncateText(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if textWidth(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := textWidth(string(r))
		if w+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
