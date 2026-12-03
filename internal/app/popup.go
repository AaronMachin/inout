package app

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// popup draws the key popup on the raised background: the prefix and how
// to close it, then the keys after the prefix, one column per group, or the
// groups one under another when the columns don't fit the tab.
func (m *Model) popup() string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Raised)
	title, keyStyle, label := base.Foreground(t.Muted), base.Foreground(t.Accent).Bold(true), base.Foreground(t.Text)
	var columns [][]string
	var widths []int
	for _, g := range m.keymap.Popup() {
		keyW := 0
		for _, it := range g.Items {
			keyW = max(keyW, lipgloss.Width(it.Key))
		}
		lines := []string{title.Render(strings.ToUpper(g.Title))}
		for _, it := range g.Items {
			pad := strings.Repeat(" ", keyW-lipgloss.Width(it.Key)+2)
			lines = append(lines, keyStyle.Render(it.Key)+base.Render(pad)+label.Render(it.Label))
		}
		w := 0
		for _, l := range lines {
			w = max(w, ansi.StringWidth(l))
		}
		columns, widths = append(columns, lines), append(widths, w)
	}
	const gap = 3
	side := 0
	for _, w := range widths {
		side += w + gap
	}
	var body []string
	room, _ := m.tabArea()
	room -= 2
	if m.set.KeyPopup.Corner == "bottom-left" {
		room = m.w // it sits over the tab bar too
	}
	if side-gap+4 <= room {
		for row := 0; ; row++ {
			line, more := "", false
			for i, c := range columns {
				cell := ""
				if row < len(c) {
					cell, more = c[row], true
				}
				if i > 0 {
					line += base.Render(strings.Repeat(" ", gap))
				}
				line += fitStyled(cell, widths[i], base)
			}
			if !more {
				break
			}
			body = append(body, line)
		}
	} else {
		for i, c := range columns {
			if i > 0 {
				body = append(body, "")
			}
			body = append(body, c...)
		}
	}
	inner := 0
	for _, l := range body {
		inner = max(inner, ansi.StringWidth(l))
	}
	head := keyStyle.Render(m.keymap.Prefix())
	if closes := title.Render("esc closes"); ansi.StringWidth(head)+ansi.StringWidth(closes)+1 <= inner {
		head = fitStyled(head, inner-ansi.StringWidth(closes), base) + closes
	}
	out := make([]string, 0, len(body)+2)
	for _, l := range append([]string{head, ""}, body...) {
		out = append(out, base.Render(" ")+fitStyled(l, inner, base)+base.Render(" "))
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(t.Accent).BorderBackground(t.Raised).Render(strings.Join(out, "\n"))
}

// popupRect is where the popup goes. Bottom-left (the default) puts it at
// the screen's left edge, sitting on the strip, so it rises out of the
// prefix key that opened it. The other corners are one cell in from the
// edges of the tab area.
func (m *Model) popupRect() (x, y, w, h int) {
	p := m.popup()
	w, h = lipgloss.Width(p), lipgloss.Height(p)
	if m.set.KeyPopup.Corner == "bottom-left" {
		return 0, max(m.h-1-h, 0), w, h
	}
	tabX, tabY := m.tabOrigin()
	tabW, tabH := m.tabArea()
	x, y = tabX+1, tabY+1
	corner := m.set.KeyPopup.Corner
	if strings.HasSuffix(corner, "right") {
		x = tabX + tabW - 1 - w
	}
	if strings.HasPrefix(corner, "bottom") {
		y = tabY + tabH - 1 - h
	}
	return max(x, tabX), max(y, tabY), w, h
}
