package app

// This file is copy mode: the view frozen where it was, a cursor moved by
// keys.Nav, and the keys that select and copy. The moves are in
// copymoves.go, selections and copying in selection.go, searching in
// search.go.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// pos is a place in copy mode: a line number (see scroll.go) and a column.
type pos struct{ row, col int }

type selection int

const (
	selNone  selection = iota
	selChars           // v, Shift+arrows, a mouse drag
	selLines           // V
	selBlock           // Ctrl+v
)

type copyMode struct {
	snapshot []string             // the screen's styled rows when copy mode started
	snapText []protocol.PlainLine // the same rows as text
	base     int                  // the line number of the snapshot's first row
	cols     int                  // the width the program drew it at

	cur, anchor pos
	sel         selection
	inclusive   bool // vim on: a selection takes the cell under the cursor too
	pan         int  // columns the view is panned right to show the cursor
	nav         *keys.Nav
	op          string // "y" or "yi" waiting for the rest of an operator
	search      *Input // the search being typed
	query       string // the last search
	mouse       bool   // started by a mouse press, so a click that selects nothing ends it
	dragging    bool
}

// startCopy freezes the focused terminal's view where it is, scrolled back or
// not, and starts copy mode with the cursor where the program has it.
func (m *Model) startCopy() {
	s := m.screens[m.termID()]
	if s == nil || m.link != linkUp {
		return
	}
	tabW, tabH := m.termArea()
	c := &copyMode{
		snapshot: make([]string, tabH), snapText: make([]protocol.PlainLine, tabH),
		base: s.top(), cols: tabW - m.sentShrink, nav: keys.NewTextNav(m.set.Vim), inclusive: m.set.Vim,
		cur: pos{s.top() + s.cursor.Y, s.cursor.X},
	}
	copy(c.snapshot, s.lines)
	for i, l := range c.snapshot {
		text := strings.TrimRight(ansi.Strip(l), " ")
		// A row that fills the width runs on into the next, as the server judges history rows.
		c.snapText[i] = protocol.PlainLine{Text: text, Wrapped: ansi.StringWidth(text) >= c.cols}
	}
	if !m.scroll.on {
		m.scroll = newScrollback(m.termID())
		m.scroll.on, m.scroll.top = true, c.base
	}
	m.copy, m.mode = c, modeCopy
	c.cur.col = max(min(c.cur.col, c.cols-1), 0)
	c.keepInView(m)
	m.showCursor()
	m.fetch()
}

// leaveCopy ends copy mode and goes back to the live screen.
func (m *Model) leaveCopy() {
	m.copy, m.find = nil, nil
	if m.mode == modeCopy {
		m.mode = modeTab
	}
	m.toLive()
}

// firstRow and lastRow are the lines the cursor can reach: the oldest line
// the tab still holds (or the frozen screen's first row, see floor), and the
// frozen screen's last row.
func (m *Model) firstRow() int { return m.floor() }
func (m *Model) lastRow() int  { return m.copy.base + len(m.copy.snapshot) - 1 }

// keepInView moves the cursor into the view after the view moved.
func (c *copyMode) keepInView(m *Model) {
	_, tabH := m.termArea()
	top := m.scroll.top
	c.cur.row = max(min(c.cur.row, top+tabH-1), top)
}

// showCursor moves the view to show the cursor after it moved: up or down,
// and sideways when the gutter leaves too little room for the frozen rows.
func (m *Model) showCursor() {
	c := m.copy
	tabW, tabH := m.termArea()
	top := m.scroll.top
	if c.cur.row < top {
		top = c.cur.row
	} else if c.cur.row >= top+tabH {
		top = c.cur.row - tabH + 1
	}
	m.scroll.top = max(min(top, c.base), m.floor())
	room := max(tabW-m.gutterWidth(), 1)
	if c.cur.col < c.pan {
		c.pan = c.cur.col
	} else if c.cur.col >= c.pan+room {
		c.pan = c.cur.col - room + 1
	}
}

// rowText is a line's text: the frozen screen's, or the history row's when
// the window holds it.
func (m *Model) rowText(row int) protocol.PlainLine {
	c := m.copy
	if row >= c.base {
		if i := row - c.base; i < len(c.snapText) {
			return c.snapText[i]
		}
		return protocol.PlainLine{}
	}
	return m.scroll.plain[row]
}

// copyKey handles a key in copy mode.
func (m *Model) copyKey(msg tea.KeyPressMsg) tea.Cmd {
	c, k := m.copy, msg.String()
	if c.search != nil {
		switch c.search.Feed(k, msg.Text) {
		case Accepted:
			if q := c.search.Value(); q != "" {
				c.query = q
				m.search(q, true)
			}
			c.search = nil
		case Cancelled:
			c.search = nil
		}
		return nil
	}
	if c.op != "" {
		m.operator(k)
		return nil
	}
	if c.nav.Pending() {
		// A count, gg or a find waiting for its character comes first: f v finds a v.
		if move, count, ok := c.nav.Feed(k); ok {
			m.move(move, count)
			return nil
		}
		if c.nav.Pending() {
			return nil
		}
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.CopyMode {
		m.leaveCopy()
		return nil
	}
	switch k {
	case "q":
		m.leaveCopy()
		return nil
	case "v", "V", "ctrl+v":
		kind := map[string]selection{"v": selChars, "V": selLines, "ctrl+v": selBlock}[k]
		if c.sel == kind {
			c.sel = selNone
		} else {
			if c.sel == selNone {
				c.anchor = c.cur
			}
			c.sel = kind
		}
		return nil
	case "o":
		c.anchor, c.cur = c.cur, c.anchor
		m.showCursor()
		m.fetch()
		return nil
	case "y":
		if r, ok := c.region(); ok {
			m.copyRegion(r)
		} else {
			c.op = "y"
		}
		return nil
	case "/":
		c.search = NewInput("", m.set.Vim)
		return nil
	case "n", "N":
		if c.query != "" {
			m.search(c.query, k == "n")
		}
		return nil
	case "shift+up", "shift+down", "shift+left", "shift+right":
		if c.sel == selNone {
			c.sel, c.anchor = selChars, c.cur
		}
		k = strings.TrimPrefix(k, "shift+")
	}
	if move, count, ok := c.nav.Feed(k); ok {
		m.move(move, count)
	}
	return nil
}

// operator finishes y: yy the line, y$ to the line's end, yiw the word, yip the paragraph.
func (m *Model) operator(k string) {
	c := m.copy
	op := c.op
	c.op = ""
	row := c.cur.row
	switch op + k {
	case "yy":
		m.copyRegion(region{kind: selLines, top: row, bottom: row})
	case "y$":
		m.copyRegion(region{kind: selChars, top: row, bottom: row, start: c.cur.col, end: maxCol})
	case "yi":
		c.op = "yi"
	case "yiw":
		start, end := wordAround(cells(m.rowText(row).Text), c.cur.col)
		m.copyRegion(region{kind: selChars, top: row, bottom: row, start: start, end: end})
	case "yip":
		top, bottom := m.paragraphAround(row)
		m.copyRegion(region{kind: selLines, top: top, bottom: bottom})
	}
}
