package app

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// frame draws the border round the tab's terminal, tabW+2 by tabH+2 cells,
// in the focused tab's project colour, with "<number> · <name> · <folder>"
// on its top edge. The terminal is drawn over its middle.
func (m *Model) frame() string {
	w, h := m.tabArea()
	e := m.theme.Edge
	line := lipgloss.NewStyle().Foreground(m.frameColour())
	top := e.Top + m.frameTitle(w-2)
	top = line.Render(e.TopLeft + top + strings.Repeat(e.Top, max(w-ansi.StringWidth(top), 0)) + e.TopRight)
	side := line.Render(e.Left) + strings.Repeat(" ", w) + line.Render(e.Right)
	rows := []string{top}
	for range h {
		rows = append(rows, side)
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, w)+e.BottomRight))
	return strings.Join(rows, "\n")
}

// frameTitle is the title on the frame's top edge, at most width cells with
// a space either side, or nothing when there's no focused tab or no room.
func (m *Model) frameTitle(width int) string {
	i := m.focusedIndex()
	if i < 0 || width < 3 {
		return ""
	}
	tab := m.tabs[i]
	title := strconv.Itoa(i+1) + " · " + tab.Name
	if tab.Cwd != "" {
		// The folder gets what is left, shortened from the left like the bar's.
		if room := width - 2 - ansi.StringWidth(title) - 3; room >= 4 {
			title += " · " + folder(tab.Cwd, m.home, room)
		}
	}
	return " " + ansi.Truncate(title, width-2, "…") + " "
}

// frameColour is the focused tab's project colour, muted before the server
// has sent one, or the border colour with no tab.
func (m *Model) frameColour() color.Color {
	if i := m.focusedIndex(); i >= 0 {
		return m.projectColour(m.tabs[i])
	}
	return m.theme.Border
}
