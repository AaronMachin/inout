package app

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// popup draws the key popup: the keys after the prefix, one column per
// group, or the groups one under another when the columns don't fit the tab.
func (m *Model) popup() string {
	t := m.theme
	title := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(t.Accent)
	label := lipgloss.NewStyle().Foreground(t.Text)
	var columns []string
	for _, g := range m.keymap.Popup() {
		keyW := 0
		for _, it := range g.Items {
			keyW = max(keyW, lipgloss.Width(it.Key))
		}
		lines := []string{title.Render(g.Title)}
		for _, it := range g.Items {
			pad := strings.Repeat(" ", keyW-lipgloss.Width(it.Key))
			lines = append(lines, keyStyle.Render(it.Key)+pad+"  "+label.Render(it.Label))
		}
		columns = append(columns, strings.Join(lines, "\n"))
	}
	box := lipgloss.NewStyle().Border(t.Edge).BorderForeground(t.Border).Padding(0, 1)
	gap := lipgloss.NewStyle().PaddingLeft(3)
	side := columns[0]
	for _, c := range columns[1:] {
		side = lipgloss.JoinHorizontal(lipgloss.Top, side, gap.Render(c))
	}
	if tabW, _ := m.tabArea(); lipgloss.Width(side)+4 <= tabW-2 {
		return box.Render(side)
	}
	return box.Render(strings.Join(columns, "\n\n"))
}

// popupRect is where the popup goes: in the corner the settings name, one
// cell in from the edges of the tab area.
func (m *Model) popupRect() (x, y, w, h int) {
	p := m.popup()
	w, h = lipgloss.Width(p), lipgloss.Height(p)
	tabX := m.barWidth()
	tabW, tabH := m.tabArea()
	x, y = tabX+1, 1
	corner := m.set.KeyPopup.Corner
	if strings.HasSuffix(corner, "right") {
		x = tabX + tabW - 1 - w
	}
	if strings.HasPrefix(corner, "bottom") {
		y = tabH - 1 - h
	}
	return max(x, tabX), max(y, 0), w, h
}
