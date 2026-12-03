package app

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// railInner is the rail's width inside its border: a space and a symbol.
const railInner = 2

// railSymbol is the one symbol a tab gets in the rail. Its kind decides it;
// the tab info doesn't say what program has the pty, so an editor in a shell
// tab shows as a shell until it does.
func railSymbol(kind string) string {
	if kind == "claude" {
		return "✳"
	}
	return "›"
}

// newProject reports whether the tab at i starts a different project from the one before.
func (m *Model) newProject(i int) bool {
	return i > 0 && m.tabs[i].Project != m.tabs[i-1].Project
}

// railSpan is the rows tabs from..to take in the rail, rules included.
func (m *Model) railSpan(from, to int) int {
	rows := to - from + 1
	for i := from + 1; i <= to; i++ {
		if m.newProject(i) {
			rows++
		}
	}
	return rows
}

// rail draws the tab bar as a rail, bodyH rows with its border: the app's
// initials, then a symbol per tab, the selected one marked with its
// project's colour, and a rule in the next project's colour between projects.
func (m *Model) rail(bodyH int) string {
	t := m.theme
	base := lipgloss.NewStyle().Background(t.Surface)
	rows := m.barRowsIn(bodyH)
	sel := m.barSelection()
	out := []string{base.Foreground(t.Accent).Bold(true).Render(fit(appTitleShort, railInner))}
	for i := m.barTop; i < len(m.tabs) && len(out) < rows+1; i++ {
		tab := m.tabs[i]
		if i > m.barTop && m.newProject(i) {
			out = append(out, base.Foreground(m.projectColour(tab)).Render(strings.Repeat("─", railInner)))
			if len(out) == rows+1 {
				break
			}
		}
		bg := base
		mark := bg.Render(" ")
		if i == sel {
			bg = base.Background(t.Selected)
			mark = bg.Foreground(m.projectColour(tab)).Render("▎")
		}
		style := bg.Foreground(t.Text)
		if tab.ID == m.focused {
			style = style.Foreground(t.Accent).Bold(true)
		}
		out = append(out, mark+style.Render(fit(railSymbol(tab.Kind), railInner-1)))
	}
	for len(out) < rows+1 {
		out = append(out, base.Render(strings.Repeat(" ", railInner)))
	}
	return m.barFrame(out)
}

// scrollRail moves the first tab the rail shows so the selection is in view
// and no room is left empty below the last tab while earlier ones are hidden.
func (m *Model) scrollRail(rows int) {
	sel := m.barSelection()
	if sel < 0 {
		m.barTop = 0
		return
	}
	m.barTop = max(min(m.barTop, len(m.tabs)-1), 0)
	if sel < m.barTop {
		m.barTop = sel
	}
	for m.barTop < sel && m.railSpan(m.barTop, sel) > rows {
		m.barTop++
	}
	for m.barTop > 0 && m.railSpan(m.barTop-1, len(m.tabs)-1) <= rows {
		m.barTop--
	}
}
