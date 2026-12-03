package app

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// edgeCols is the width of the coloured edge down the left of each tab in the full bar.
const edgeCols = 2

// floatMark ends the first row of a tab with a floating terminal in the full bar.
const floatMark = " ⌗ "

// tabBar draws the tab bar, barW columns by tabH rows, border included: the
// full bar, or a rail when barW is that narrow. The border takes the focused
// tab's project colour, as the edge beside the terminal.
func (m *Model) tabBar(barW, tabH int) string {
	if m.railShown() {
		return m.rail(tabH)
	}
	inner := barW - 2
	textW := inner - edgeCols
	rows := m.barRows(tabH)
	t := m.theme
	var out []string
	sel := m.barSelection()
	for i := m.barTop; i < len(m.tabs) && len(out)+2 <= rows; i++ {
		tab := m.tabs[i]
		num := strconv.Itoa(i + 1)
		first := " " + num + "  " + tab.Name
		indent := strings.Repeat(" ", len(num)+3)
		status := ""
		if tab.Kind == "shell" {
			status = "idle"
			if tab.Running {
				status = "running"
			}
		}
		room := textW - len(indent) - 1
		if status != "" {
			room -= len(status) + 1
		}
		dir := folder(tab.Cwd, m.home, max(room, 1))
		second := indent + dir
		if status != "" {
			second += strings.Repeat(" ", max(textW-1-ansi.StringWidth(second)-len(status), 1)) + status
		}
		name := lipgloss.NewStyle().Foreground(t.Text)
		if tab.ID == m.focused {
			name = name.Foreground(t.Accent).Bold(true)
		}
		detail := lipgloss.NewStyle().Foreground(t.Muted)
		if i == sel {
			name, detail = name.Background(t.Selected), detail.Background(t.Selected)
		}
		edge := lipgloss.NewStyle().Background(m.projectColour(tab)).Render(strings.Repeat(" ", edgeCols))
		top := name.Render(fit(first, textW))
		if m.floatFor(tab.ID) != "" && textW > ansi.StringWidth(floatMark) {
			// The tab has a floating terminal.
			top = name.Render(fit(first, textW-ansi.StringWidth(floatMark))) + detail.Render(floatMark)
		}
		out = append(out, edge+top, edge+detail.Render(fit(second, textW)))
	}
	for len(out) < rows {
		out = append(out, strings.Repeat(" ", max(inner, 0)))
	}
	return m.barFrame(out)
}

// barFrame puts the bar's border round rows.
func (m *Model) barFrame(rows []string) string {
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(m.focusedColour()).Render(strings.Join(rows, "\n"))
}

// projectColour is a tab's project colour, or the muted colour before the
// server has sent one.
func (m *Model) projectColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return lipgloss.Color(tab.Colour)
}

// focusedColour is the focused tab's project colour, or the border colour
// when no tab has one.
func (m *Model) focusedColour() color.Color {
	if i := m.focusedIndex(); i >= 0 && m.tabs[i].Colour != "" {
		return m.projectColour(m.tabs[i])
	}
	return m.theme.Border
}

// barRows is how many rows inside the bar's border there are for tabs.
func (m *Model) barRows(tabH int) int { return max(tabH-2, 0) }

// barSelection is the tab the bar highlights: the selection in tab bar
// mode, otherwise the focused tab.
func (m *Model) barSelection() int {
	if m.mode == modeTabBar {
		return m.barSel
	}
	return m.focusedIndex()
}

// scrollBar moves the bar's first visible tab so the selection is in view.
func (m *Model) scrollBar() {
	_, tabH := m.tabArea()
	if m.railShown() {
		m.scrollRail(m.barRows(tabH))
		return
	}
	fits := max(m.barRows(tabH)/2, 1)
	sel := m.barSelection()
	if sel < 0 {
		m.barTop = 0
		return
	}
	if sel < m.barTop {
		m.barTop = sel
	}
	if sel >= m.barTop+fits {
		m.barTop = sel - fits + 1
	}
	m.barTop = max(min(m.barTop, len(m.tabs)-fits), 0)
}

// folder is cwd as the bar shows it: ~ for home, and shortened from the
// left to width cells.
func folder(cwd, home string, width int) string {
	if home != "" && (cwd == home || strings.HasPrefix(cwd, home+"/")) {
		cwd = "~" + cwd[len(home):]
	}
	if ansi.StringWidth(cwd) <= width {
		return cwd
	}
	return "…" + ansi.TruncateLeft(cwd, ansi.StringWidth(cwd)-width+1, "")
}

// fit pads or cuts s to exactly width cells.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", width-ansi.StringWidth(s))
}
