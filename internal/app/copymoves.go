package app

// This file is how copy mode's cursor moves: Nav's moves, and the ones that
// read the text (words, paragraphs, finding a character).

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// move carries out one Nav move count times.
func (m *Model) move(move keys.Move, count int) {
	c := m.copy
	_, tabH := m.tabArea()
	top := -m.scroll.back
	half := max(tabH/2, 1)
	switch move {
	case keys.Up:
		c.cur.row -= count
	case keys.Down:
		c.cur.row += count
	case keys.Left:
		c.cur.col -= count
	case keys.Right:
		c.cur.col += count
	case keys.Top:
		c.cur = pos{m.firstRow(), 0}
	case keys.Bottom:
		c.cur = pos{m.lastRow(), 0}
	case keys.HalfPageUp, keys.HalfPageDown:
		d := half * count
		if move == keys.HalfPageUp {
			d = -d
		}
		c.cur.row += d
		m.scroll.back = max(min(m.scroll.back-d, max(m.scroll.hist, 0)), 0)
	case keys.ScreenTop:
		c.cur = pos{top, 0}
	case keys.ScreenMiddle:
		c.cur = pos{top + (tabH-1)/2, 0}
	case keys.ScreenBottom:
		c.cur = pos{top + tabH - 1, 0}
	case keys.LineStart:
		c.cur.col = 0
	case keys.LineEnd:
		c.cur.col = max(len(cells(m.rowText(c.cur.row).Text))-1, 0)
	case keys.Accept:
		if r, ok := c.region(); ok {
			m.copyRegion(r)
		}
		return
	case keys.Cancel:
		m.leaveCopy()
		return
	default:
		for range count {
			c.cur = m.textMove(move, c.cur)
		}
	}
	c.cur.row = max(min(c.cur.row, m.lastRow()), m.firstRow())
	c.cur.col = max(min(c.cur.col, c.cols-1), 0)
	m.showCursor()
	m.fetch()
}

// textMove is one move that reads the text: words, paragraphs and finds.
func (m *Model) textMove(move keys.Move, p pos) pos {
	switch move {
	case keys.WordNext:
		return m.wordNext(p)
	case keys.WordPrev:
		return m.wordPrev(p)
	case keys.WordEnd:
		return m.wordEnd(p)
	case keys.ParaNext, keys.ParaPrev:
		step := 1
		if move == keys.ParaPrev {
			step = -1
		}
		r := p.row
		for m.inRows(r+step) && m.blank(r) {
			r += step
		}
		for m.inRows(r+step) && !m.blank(r) {
			r += step
		}
		return pos{r, 0}
	case keys.FindForward, keys.FindBackward, keys.TillForward, keys.TillBackward:
		row := cells(m.rowText(p.row).Text)
		want := m.copy.nav.Char()
		step, from := 1, p.col+1
		if move == keys.FindBackward || move == keys.TillBackward {
			step, from = -1, p.col-1
		}
		till := move == keys.TillForward || move == keys.TillBackward
		if till {
			from += step // so a repeated t moves on rather than stopping where it is
		}
		for i := from; i >= 0 && i < len(row); i += step {
			if row[i] == want {
				if till {
					i -= step
				}
				return pos{p.row, i}
			}
		}
	}
	return p
}

func (m *Model) inRows(r int) bool { return r >= m.firstRow() && r <= m.lastRow() }

func (m *Model) blank(r int) bool { return strings.TrimSpace(m.rowText(r).Text) == "" }

// paragraphAround is the rows of the paragraph at row: the rows between
// blank ones, or the run of blank rows when row is blank.
func (m *Model) paragraphAround(row int) (top, bottom int) {
	blank := m.blank(row)
	top, bottom = row, row
	for m.inRows(top-1) && m.blank(top-1) == blank {
		top--
	}
	for m.inRows(bottom+1) && m.blank(bottom+1) == blank {
		bottom++
	}
	return top, bottom
}

// cells is a row's text one display column per entry: a wide character
// takes its column and leaves "" in the next; a combining mark joins the
// character before it.
func cells(text string) []string {
	var out []string
	for _, r := range text {
		s := string(r)
		switch w := ansi.StringWidth(s); {
		case w == 0 && len(out) > 0:
			out[len(out)-1] += s
		case w == 2:
			out = append(out, s, "")
		default:
			out = append(out, s)
		}
	}
	return out
}

// cellClass is class for a cell: a wide character or its second half
// counts as a word character, and a cell past the text as a space.
func cellClass(row []string, col int) int {
	if col < 0 || col >= len(row) {
		return 0
	}
	c := row[col]
	if c == "" || ansi.StringWidth(c) == 2 {
		return 1
	}
	return class([]rune(c)[0])
}

// wordAround is the columns [start, end) of the word, or run of blanks, at col.
func wordAround(row []string, col int) (start, end int) {
	cls := cellClass(row, col)
	start, end = col, col+1
	for start > 0 && cellClass(row, start-1) == cls {
		start--
	}
	for end < len(row) && cellClass(row, end) == cls {
		end++
	}
	return start, end
}

// wordNext is w: the start of the next word, on a later row if need be. An
// empty row counts as a word.
func (m *Model) wordNext(p pos) pos {
	row := cells(m.rowText(p.row).Text)
	col := p.col
	if cls := cellClass(row, col); cls != 0 {
		for col < len(row) && cellClass(row, col) == cls {
			col++
		}
	}
	for r := p.row; ; {
		for col < len(row) && cellClass(row, col) == 0 {
			col++
		}
		if col < len(row) {
			return pos{r, col}
		}
		if !m.inRows(r + 1) {
			return p
		}
		r++
		row, col = cells(m.rowText(r).Text), 0
		if len(row) == 0 {
			return pos{r, 0}
		}
	}
}

// wordEnd is e: the end of this word, or of the next one when already at an end.
func (m *Model) wordEnd(p pos) pos {
	r, col := p.row, p.col+1
	row := cells(m.rowText(r).Text)
	for {
		for col < len(row) && cellClass(row, col) == 0 {
			col++
		}
		if col < len(row) {
			break
		}
		if !m.inRows(r + 1) {
			return p
		}
		r++
		row, col = cells(m.rowText(r).Text), 0
	}
	cls := cellClass(row, col)
	for col+1 < len(row) && cellClass(row, col+1) == cls {
		col++
	}
	return pos{r, col}
}

// wordPrev is b: the start of this word, or of the one before when already at a start.
func (m *Model) wordPrev(p pos) pos {
	r := p.row
	row := cells(m.rowText(r).Text)
	col := min(p.col, len(row)) - 1
	for {
		for col >= 0 && cellClass(row, col) == 0 {
			col--
		}
		if col >= 0 {
			break
		}
		if !m.inRows(r - 1) {
			return pos{r, 0}
		}
		r--
		row = cells(m.rowText(r).Text)
		col = len(row) - 1
		if len(row) == 0 {
			return pos{r, 0}
		}
	}
	cls := cellClass(row, col)
	for col > 0 && cellClass(row, col-1) == cls {
		col--
	}
	return pos{r, col}
}
