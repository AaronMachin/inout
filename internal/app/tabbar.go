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

// barTitle is the row at the top of the full bar, and appTitleShort the
// rail's.
const barTitle, appTitleShort = "InOut", "IO"

// tabBar draws the tab bar, barW columns by bodyH rows, border included: the
// full bar, or a rail when barW is that narrow. Under the app's name each
// tab takes two rows: its number and name, then its state and folder.
func (m *Model) tabBar(barW, bodyH int) string {
	if m.railShown() {
		return m.rail(bodyH)
	}
	inner := barW - 2
	textW := inner - edgeCols
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	out := []string{base.Foreground(t.Accent).Bold(true).Render(fit(" "+barTitle, inner))}
	rows := m.barRowsIn(bodyH)
	sel := m.barSelection()
	for i := m.barTop; i < len(m.tabs) && len(out)+1 <= rows; i++ {
		tab := m.tabs[i]
		bg := base
		if i == sel {
			bg = base.Background(t.Selected)
		}
		name, muted := bg.Foreground(t.Text), bg.Foreground(t.Muted)
		if tab.ID == m.focused {
			name = name.Bold(true)
		}
		num := strconv.Itoa(i + 1)
		top := muted.Render(" "+num+"  ") + name.Render(tab.Name)
		mark := ""
		if m.floatFor(tab.ID) != "" && textW > ansi.StringWidth(floatMark)+len(num)+3 {
			// The tab has a floating terminal.
			mark = muted.Render(floatMark)
		}
		top = fitStyled(top, textW-ansi.StringWidth(mark), bg) + mark
		edge := lipgloss.NewStyle().Background(m.projectColour(tab)).Render(strings.Repeat(" ", edgeCols))
		out = append(out, edge+top, edge+fitStyled(m.tabDetail(tab, len(num)+3, textW, bg), textW, bg))
	}
	for len(out) < rows+1 {
		out = append(out, base.Render(strings.Repeat(" ", max(inner, 0))))
	}
	return m.barFrame(out)
}

// tabDetail is a tab's second row in the bar, indented to line up with its
// name: "running · <folder>" or "idle · <folder>" for a shell, the folder
// for anything else.
func (m *Model) tabDetail(tab protocol.TabInfo, indent, width int, bg lipgloss.Style) string {
	muted := bg.Foreground(m.theme.Muted)
	s := muted.Render(strings.Repeat(" ", indent))
	room := width - indent - 1
	if tab.Kind == "shell" {
		status, style := "idle", muted
		if tab.Running {
			status, style = "running", bg.Foreground(m.theme.Running)
		}
		s += style.Render(status)
		room -= len(status) + 3
		if room < 1 || tab.Cwd == "" {
			return s
		}
		s += muted.Render(" · ")
	}
	return s + muted.Render(folder(tab.Cwd, m.home, max(room, 1)))
}

// fitStyled pads or cuts a styled row to exactly width cells, padding with bg.
func fitStyled(s string, width int, bg lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	s = ansi.Truncate(s, width, "…")
	return s + bg.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
}

// barFrame puts the bar's border round rows.
func (m *Model) barFrame(rows []string) string {
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(m.theme.Border).Render(strings.Join(rows, "\n"))
}

// projectColour is a tab's project colour, or the muted colour before the
// server has sent one.
func (m *Model) projectColour(tab protocol.TabInfo) color.Color {
	if tab.Colour == "" {
		return m.theme.Muted
	}
	return lipgloss.Color(tab.Colour)
}

// barRowsIn is how many rows inside the bar's border, under its title,
// there are for tabs in a bar bodyH rows high.
func (m *Model) barRowsIn(bodyH int) int { return max(bodyH-3, 0) }

// barRows is barRowsIn for the window's bar.
func (m *Model) barRows() int { return m.barRowsIn(m.bodyRows()) }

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
	if m.railShown() {
		m.scrollRail(m.barRows())
		return
	}
	fits := max(m.barRows()/2, 1)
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
