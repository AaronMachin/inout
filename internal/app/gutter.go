package app

// This file is the gutter of relative line numbers down the left of the
// tab area. With "always" its width comes out of the tab's columns for
// good, so the program draws beside it. With "copy" it never resizes the
// program: history and copy mode's frozen screen keep their full width,
// and copy mode pans the view sideways to keep its cursor in sight.

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// gutterMinDigits is the fewest digits the gutter makes room for.
// gutterMinTab is the narrowest the tab may be left beside a gutter.
const gutterMinDigits, gutterMinTab = 3, 10

func (m *Model) gutterShown() bool {
	if m.focused == "" {
		return false
	}
	switch m.set.LineNumbers {
	case "always":
		return true
	case "copy":
		// Not for a mouse drag: the text under the pointer would move.
		return m.copy != nil && !m.copy.mouse || m.scroll.on
	}
	return false
}

// gutterWidth is the gutter's width with its space, or 0 when it doesn't
// show. It is sized for the most lines a tab holds (its history and its
// screen), so it doesn't change width as you scroll.
func (m *Model) gutterWidth() int {
	if !m.gutterShown() {
		return 0
	}
	tabW, tabH := m.tabArea()
	w := max(len(strconv.Itoa(max(m.set.Scrollback, 0)+tabH)), gutterMinDigits) + 1
	if tabW-w < gutterMinTab {
		return 0
	}
	return w
}

// shrink is the columns the gutter takes from the program's width: all of
// it with "always", none otherwise.
func (m *Model) shrink() int {
	if m.set.LineNumbers != "always" {
		return 0
	}
	return m.gutterWidth()
}

// syncGutter takes the gutter's width for drawing, and tells the server
// the tab's new width when, and only when, the columns the gutter takes
// from the program changed.
func (m *Model) syncGutter() {
	m.gutter = m.gutterWidth()
	if m.shrink() != m.sentShrink {
		m.sendShow()
	}
}

// gutterRows draws the gutter for tabH rows: the cursor's row shows its
// line number counted from the oldest line the tab holds, every other row
// its distance from the cursor.
func (m *Model) gutterRows(tabH int) string {
	cursor := m.screenTop()
	if s := m.screens[m.focused]; s != nil {
		cursor += s.cursor.Y
	}
	if m.copy != nil {
		cursor = m.copy.cur.row
	}
	oldest, top := m.oldest(), m.viewTop()
	distance := lipgloss.NewStyle().Foreground(m.theme.Muted)
	current := lipgloss.NewStyle().Foreground(m.theme.Accent)
	rows := make([]string, tabH)
	for y := range rows {
		line := top + y
		n, style := line-cursor, distance
		if n < 0 {
			n = -n
		}
		if n == 0 {
			n, style = line-oldest+1, current
		}
		rows[y] = style.Render(fmt.Sprintf("%*d ", m.gutter-1, n))
	}
	return strings.Join(rows, "\n")
}
