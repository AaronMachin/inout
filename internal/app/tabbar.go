package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// tabBar draws the tab bar, barW columns by tabH rows, border included. Each
// tab is two rows: its number and name, then its folder and, for a shell,
// whether something is running.
func (m *Model) tabBar(barW, tabH int) string {
	inner := barW - 2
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
		room := inner - len(indent) - 1
		if status != "" {
			room -= len(status) + 1
		}
		dir := folder(tab.Cwd, m.home, max(room, 1))
		second := indent + dir
		if status != "" {
			second += strings.Repeat(" ", max(inner-1-ansi.StringWidth(second)-len(status), 1)) + status
		}
		name := lipgloss.NewStyle().Foreground(t.Text)
		if tab.ID == m.focused {
			name = name.Foreground(t.Accent).Bold(true)
		}
		detail := lipgloss.NewStyle().Foreground(t.Muted)
		if i == sel {
			name, detail = name.Background(t.Selected), detail.Background(t.Selected)
		}
		out = append(out, name.Render(fit(first, inner)), detail.Render(fit(second, inner)))
	}
	for len(out) < rows {
		out = append(out, strings.Repeat(" ", max(inner, 0)))
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(t.Border).Render(strings.Join(out, "\n"))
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
