package app

// This file is copy mode's selections: drawing them, and copying a region
// of rows to the clipboard.

import (
	"math"
	"os/exec"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// maxCol stands for "to the end of the row".
const maxCol = math.MaxInt32

// region is rows to copy, top to bottom. For selChars, start is the first
// column on the top row and end the column after the last on the bottom
// row; for selBlock they are the columns taken from every row.
type region struct {
	kind        selection
	top, bottom int
	start, end  int
}

// region is the selection as a region, when there is one.
func (c *copyMode) region() (region, bool) {
	a, b := c.anchor, c.cur
	switch c.sel {
	case selLines:
		return region{kind: selLines, top: min(a.row, b.row), bottom: max(a.row, b.row)}, true
	case selBlock:
		return region{kind: selBlock, top: min(a.row, b.row), bottom: max(a.row, b.row),
			start: min(a.col, b.col), end: max(a.col, b.col) + 1}, true
	case selChars:
		if b.row < a.row || b.row == a.row && b.col < a.col {
			a, b = b, a
		}
		end := b.col
		if c.inclusive {
			end++
		}
		return region{kind: selChars, top: a.row, bottom: b.row, start: a.col, end: end}, true
	}
	return region{}, false
}

// columns is the columns [from, to) the region takes from row, whose text
// is width columns wide.
func (r region) columns(row, width int) (from, to int, ok bool) {
	if row < r.top || row > r.bottom {
		return 0, 0, false
	}
	switch r.kind {
	case selBlock:
		from, to = r.start, r.end
	case selChars:
		to = max(width, 1)
		if row == r.top {
			from = r.start
			to = max(to, from+1)
		}
		if row == r.bottom {
			to = min(r.end, max(width, from+1))
		}
	default:
		to = max(width, 1)
	}
	return from, to, to > from
}

// wholeCells widens [from, to) so it doesn't split a wide character of
// text: a start on a character's second half moves back onto it, and an
// end inside one moves past it.
func wholeCells(text string, from, to int) (int, int) {
	row := cells(text)
	if from > 0 && from < len(row) && row[from] == "" {
		from--
	}
	if to > 0 && to < len(row) && row[to] == "" {
		to++
	}
	return from, to
}

// highlight draws the selection over a styled row.
func (c *copyMode) highlight(row int, line string, t theme.Theme) string {
	r, ok := c.region()
	if !ok {
		return line
	}
	text := strings.TrimRight(ansi.Strip(line), " ")
	from, to, ok := r.columns(row, ansi.StringWidth(text))
	if !ok {
		return line
	}
	from, to = wholeCells(text, from, to)
	mid := ansi.Strip(ansi.Cut(line, from, to))
	mid += strings.Repeat(" ", max(to-from-ansi.StringWidth(mid), 0))
	style := lipgloss.NewStyle().Background(t.Accent).Foreground(t.Background)
	return ansi.Cut(line, 0, from) + "\x1b[m" + style.Render(mid) + ansi.TruncateLeft(line, to, "")
}

// mouse handles a press, drag and release of the left button: a drag in
// the tab area selects, and letting go copies. A press starts copy mode;
// a click that selects nothing ends it again.
func (m *Model) mouse(msg tea.MouseMsg) {
	e := msg.Mouse()
	if e.Button != tea.MouseLeft && !(m.copy != nil && m.copy.dragging) {
		return
	}
	tabW, tabH := m.termArea()
	ox, oy := m.termOrigin()
	x, y := e.X-ox-m.gutter, e.Y-oy
	at := func(c *copyMode) pos {
		return pos{m.scroll.top + max(min(y, tabH-1), 0), max(min(x+c.pan, c.cols-1), 0)}
	}
	switch msg.(type) {
	case tea.MouseClickMsg:
		if m.link != linkUp || x < 0 || x >= tabW-m.gutter || y < 0 || y >= tabH || m.termID() == "" {
			return
		}
		switch m.mode {
		case modeTab:
			m.startCopy()
			if m.copy == nil {
				return
			}
			m.copy.mouse = true
		case modeCopy:
		default:
			return
		}
		c := m.copy
		c.cur = at(c)
		c.anchor, c.sel, c.dragging = c.cur, selNone, true
	case tea.MouseMotionMsg:
		if c := m.copy; c != nil && c.dragging {
			c.cur, c.sel = at(c), selChars
		}
	case tea.MouseReleaseMsg:
		c := m.copy
		if c == nil || !c.dragging {
			return
		}
		c.dragging = false
		if r, ok := c.region(); ok {
			m.copyRegion(r)
		} else if c.mouse {
			m.leaveCopy()
		}
	}
}

// copyJob is a copy waiting for history rows from the server.
type copyJob struct {
	id     string
	region region
	screen []protocol.PlainLine // the region's rows on the frozen screen
}

// copyRegion copies r and leaves copy mode. Rows on the frozen screen are
// copied straight away; history rows are asked for first.
func (m *Model) copyRegion(r region) {
	c := m.copy
	tab, base := m.scroll.tab, c.base
	job := &copyJob{region: r}
	for row := max(r.top, base); row <= r.bottom && row-base < len(c.snapText); row++ {
		job.screen = append(job.screen, c.snapText[row-base])
	}
	m.leaveCopy()
	if r.top >= base {
		m.writeClipboard(regionText(r, job.screen))
		return
	}
	m.reqSeq++
	job.id = "copy-" + strconv.Itoa(m.reqSeq)
	m.pendingCopy = job
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: job.id, Tab: tab, Plain: true,
		From: r.top, Count: min(r.bottom, base-1) - r.top + 1})
}

// finishCopy copies a region once its history rows have come. Lines that
// dropped off the history meanwhile are left out.
func (m *Model) finishCopy(msg protocol.Message) {
	job := m.pendingCopy
	m.pendingCopy = nil
	r := job.region
	if msg.From > r.top {
		r.top, r.start = msg.From, 0
	}
	rows := append(append([]protocol.PlainLine(nil), msg.PlainLines...), job.screen...)
	m.writeClipboard(regionText(r, rows))
}

// regionText is the text r takes from rows (its rows, top to bottom). A
// row that wraps joins the next into one line, and lines lose their
// trailing spaces. A block takes its columns from each row as a line.
func regionText(r region, rows []protocol.PlainLine) string {
	var lines []string
	var line strings.Builder
	for i, row := range rows {
		text := row.Text
		if r.kind != selLines {
			from, to, ok := r.columns(r.top+i, ansi.StringWidth(text))
			text = ""
			if ok {
				from, to = wholeCells(row.Text, from, to)
				text = ansi.Cut(row.Text, from, to)
			}
		}
		line.WriteString(text)
		if r.kind != selBlock && row.Wrapped && i < len(rows)-1 {
			continue
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
		line.Reset()
	}
	return strings.Join(lines, "\n")
}

// writeClipboard puts text on the clipboard and says so in the strip.
func (m *Model) writeClipboard(text string) {
	if err := m.clipboard(text); err != nil {
		m.notice = "Couldn't copy: " + err.Error()
		return
	}
	n := strings.Count(text, "\n") + 1
	if n == 1 {
		m.notice = "Copied 1 line"
	} else {
		m.notice = "Copied " + strconv.Itoa(n) + " lines"
	}
}

// pbcopy writes text to the macOS clipboard.
func pbcopy(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
