package app

// This file is the gutter of relative line numbers down the left of the
// tab area. Its width comes out of the tab's columns, so the program draws
// beside it rather than under it.

import (
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// gutterMinDigits is the fewest digits the gutter makes room for, so it
// doesn't change width (and resize the tab) as numbers grow past 9 and 99.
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
		// Not for a mouse drag: it would move the text under the pointer,
		// and a click would resize the tab twice.
		return m.copy != nil && !m.copy.mouse || m.scroll.back > 0
	}
	return false
}

// gutterWidth is the gutter's width with its space, or 0 when it doesn't show.
func (m *Model) gutterWidth() int {
	if !m.gutterShown() {
		return 0
	}
	tabW, tabH := m.tabArea()
	largest := tabH
	if m.offLive() {
		largest += max(m.scroll.hist, 0)
	}
	w := max(len(strconv.Itoa(largest)), gutterMinDigits) + 1
	if tabW-w < gutterMinTab {
		return 0
	}
	return w
}

// offLive reports whether the view is scrolled back or in copy mode.
func (m *Model) offLive() bool { return m.copy != nil || m.scroll.back > 0 }

// syncGutter shows or hides the gutter, and tells the server the tab's new
// width when, and only when, the gutter's width changed.
func (m *Model) syncGutter() {
	if w := m.gutterWidth(); w != m.gutter {
		m.gutter = w
		m.sendShow()
	}
}

// gutterRows draws the gutter for tabH rows: the cursor's row shows its
// line number, every other row its distance from the cursor. Off the live
// screen line numbers count from the oldest line of history; on it, from
// the top of the screen.
func (m *Model) gutterRows(tabH int) string {
	cursor := 0
	if s := m.screens[m.focused]; s != nil {
		cursor = s.cursor.Y
	}
	if m.copy != nil {
		cursor = m.copy.cur.row
	}
	first := 0
	if m.offLive() {
		first = max(m.scroll.hist, 0)
	}
	distance := lipgloss.NewStyle().Foreground(m.theme.Muted)
	current := lipgloss.NewStyle().Foreground(m.theme.Accent)
	rows := make([]string, tabH)
	for y := range rows {
		rel := y - m.scroll.back
		n, style := rel-cursor, distance
		if n < 0 {
			n = -n
		}
		if n == 0 {
			n, style = first+rel+1, current
		}
		rows[y] = style.Render(fmt.Sprintf("%*d ", m.gutter-1, n))
	}
	return strings.Join(rows, "\n")
}
