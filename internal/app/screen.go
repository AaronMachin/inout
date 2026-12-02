package app

import (
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
)

// screen is the app's copy of one tab's screen: styled rows as the server
// sent them, and the cursor.
type screen struct {
	lines  []string
	cursor protocol.Cursor
}

// apply takes a screen message: a full one replaces every row, any other
// changes only the rows it gives.
func (s *screen) apply(m protocol.Message) {
	rows := max(m.Rows, 0)
	if m.Full {
		s.lines = make([]string, rows)
	} else if len(s.lines) != rows {
		lines := make([]string, rows)
		copy(lines, s.lines)
		s.lines = lines
	}
	for y, l := range m.Lines {
		if y >= 0 && y < rows {
			s.lines[y] = l
		}
	}
	if m.Cursor != nil {
		s.cursor = *m.Cursor
	}
}

// render is the screen's first h rows.
func (s *screen) render(h int) string {
	return strings.Join(s.lines[:min(h, len(s.lines))], "\n")
}
