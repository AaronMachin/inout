package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	barW := m.barWidth()
	tabW, tabH := m.tabArea()
	// Layers are drawn lowest Z first.
	var layers []*lipgloss.Layer
	if barW > 0 {
		layers = append(layers, lipgloss.NewLayer(m.tabBar(barW, tabH)))
	}
	switch {
	case m.focused == "" && len(m.tabs) == 0:
		empty := "No tabs. Ctrl+t for a new tab, or " + m.keymap.Prefix() + " c for Claude."
		layers = append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(m.theme.Muted).Width(tabW).Render(empty)).X(barW))
	case m.screens[m.focused] != nil || m.offLive():
		if m.gutter > 0 {
			layers = append(layers, lipgloss.NewLayer(m.gutterRows(tabH)).X(barW))
		}
		layers = append(layers, lipgloss.NewLayer(strings.Join(m.tabRows(tabH), "\n")).X(barW+m.gutter))
	}
	if m.mode == modePalette {
		// The tab keeps updating underneath, dimmed.
		under := lipgloss.NewCanvas(m.w, m.h)
		under.Compose(lipgloss.NewCompositor(layers...))
		x, y, _, _ := m.paletteRect()
		layers = []*lipgloss.Layer{
			lipgloss.NewLayer(dimWith(under.Render(), paletteDim, m.theme.Muted)),
			lipgloss.NewLayer(m.paletteBox()).X(x).Y(y).Z(2),
		}
	}
	layers = append(layers, lipgloss.NewLayer(fit(m.strip(), m.w)).Y(m.h-1).Z(1))
	if m.mode == modePrefix && m.popupShown {
		x, y, _, _ := m.popupRect()
		layers = append(layers, lipgloss.NewLayer(m.popup()).X(x).Y(y).Z(2))
	}
	canvas := lipgloss.NewCanvas(m.w, m.h)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	v.Content = canvas.Render()
	v.Cursor = m.cursor(barW, tabW, tabH)
	return v
}

// cursor is where the terminal's cursor goes: in the rename field or the
// search, on copy mode's cursor, or where the focused tab's program has it.
func (m *Model) cursor(barW, tabW, tabH int) *tea.Cursor {
	if m.link != linkUp {
		return nil
	}
	if m.mode == modeRename {
		return tea.NewCursor(min(renamePrefixWidth+m.input.Cursor(), m.w-1), m.h-1)
	}
	if m.mode == modePalette {
		return m.paletteCursor()
	}
	if m.mode == modeConfirm || m.mode == modeTabBar {
		return nil
	}
	x0 := barW + m.gutter
	if c := m.copy; c != nil {
		if c.search != nil {
			return tea.NewCursor(min(1+c.search.Cursor(), m.w-1), m.h-1)
		}
		x, y := x0+c.cur.col-c.pan, c.cur.row-m.viewTop()
		if y < 0 || y >= tabH || x >= m.w {
			return nil
		}
		return tea.NewCursor(x, y)
	}
	s := m.screens[m.focused]
	if s == nil || s.cursor.Hidden || s.cursor.X >= tabW-m.gutter {
		return nil
	}
	y := s.top() + s.cursor.Y - m.viewTop()
	if y >= tabH {
		return nil
	}
	return tea.NewCursor(x0+s.cursor.X, y)
}
