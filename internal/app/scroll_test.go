package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// The tests here use a 120×12 window: the tab bar takes 28 columns and the
// frame round the tab one cell each side, so the tab area is 90×9 and its
// top left cell is at testTabX, testTabY.
const (
	testWinH                     = 12
	testBarW, testTabW, testTabH = 28, 90, 9
	testTabX, testTabY           = testBarW + 1, 1
)

// numbered is n rows "line 1", "line 2"…
func numbered(n int) []protocol.PlainLine {
	rows := make([]protocol.PlainLine, n)
	for i := range rows {
		rows[i] = protocol.PlainLine{Text: fmt.Sprintf("line %d", i+1)}
	}
	return rows
}

// fill gives tab a the text rows: its last testTabH rows are the screen and
// the rest is history, which pump answers history requests from.
func (h *harness) fill(rows []protocol.PlainLine, cursor protocol.Cursor) {
	h.t.Helper()
	h.rows = rows
	hist := len(rows) - testTabH
	lines := map[int]string{}
	for y := range testTabH {
		lines[y] = rows[hist+y].Text
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: testTabH, Full: true, Lines: lines,
		Cursor: &cursor, History: hist, Dropped: h.dropped})
}

// stream is the program printing text: each line scrolls the screen up one
// row into the history, and once the history holds h.keep lines the oldest
// drop off its top.
func (h *harness) stream(text ...string) {
	h.t.Helper()
	rows := h.rows
	for _, t := range text {
		rows = append(rows, protocol.PlainLine{Text: t})
	}
	if over := len(rows) - testTabH - h.keep; h.keep > 0 && over > 0 {
		rows = rows[over:]
		h.dropped += over
	}
	h.fill(rows, protocol.Cursor{Y: testTabH - 1})
}

// pump answers the window's history requests from h.rows until it asks for
// no more, and reports how many it answered. Other messages stay unread.
func (h *harness) pump() int {
	h.t.Helper()
	answered := 0
	for {
		var asked, rest []protocol.Message
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeHistory {
				asked = append(asked, m)
			} else {
				rest = append(rest, m)
			}
		}
		h.srv.mu.Lock()
		h.srv.sent = append(rest, h.srv.sent...)
		h.srv.mu.Unlock()
		if len(asked) == 0 {
			return answered
		}
		for _, q := range asked {
			answered++
			h.server(h.historyReply(q))
		}
	}
}

// historyReply answers q as the server does: From and the rows are line
// numbers, the lines dropped plus the index into h.rows.
func (h *harness) historyReply(q protocol.Message) protocol.Message {
	held := len(h.rows) - testTabH
	if q.Plain {
		held = len(h.rows)
	}
	from := min(max(q.From-h.dropped, 0), held)
	end := min(max(q.From+q.Count-h.dropped, from), held)
	reply := protocol.Message{Type: protocol.TypeHistory, ID: q.ID, Tab: q.Tab, Total: held, Dropped: h.dropped, From: h.dropped + from}
	if q.Plain {
		reply.PlainLines = h.rows[from:end]
		return reply
	}
	reply.Lines = map[int]string{}
	for i := from; i < end; i++ {
		reply.Lines[h.dropped+i] = h.rows[i].Text
	}
	return reply
}

// tabRow is row y of the tab area as plain text, gutter included.
func (h *harness) tabRow(y int) string {
	rows := strings.Split(h.plain(), "\n")
	return ansi.Cut(rows[testTabY+y], testTabX, testTabX+testTabW)
}

// gutterAt is the number in the gutter on row y of the tab area.
func (h *harness) gutterAt(y int) string {
	return strings.TrimSpace(string([]rune(h.tabRow(y))[:gutterW(h)]))
}

func gutterW(h *harness) int { return h.m.gutter }

// textAt is row y of the tab area without the gutter, trimmed.
func (h *harness) textAt(y int) string {
	return strings.TrimSpace(string([]rune(h.tabRow(y))[gutterW(h):]))
}

func wheel(up bool, x, y int) tea.MouseWheelMsg {
	b := tea.MouseWheelDown
	if up {
		b = tea.MouseWheelUp
	}
	return tea.MouseWheelMsg{X: x, Y: y, Button: b}
}

func withLineNumbers(t *testing.T, when string) settings.Settings {
	s := testSettings(t)
	s.LineNumbers = when
	return s
}

func TestWheelGoesToAProgramThatWantsIt(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	m := screenOf("a", testTabH, map[int]string{0: "vim"})
	m.WantsWheel = true
	h.server(m)
	h.srv.take()
	h.update(wheel(true, testTabX+5, testTabY+2))
	w := h.srv.last(t, protocol.TypeWheel)
	if w.Tab != "a" || !w.Up || w.X != 5 || w.Y != 2 {
		t.Fatalf("wheel %+v", w)
	}
	if h.m.scroll.on {
		t.Fatal("the window scrolled itself as well")
	}
}

func TestWheelScrollsBackThroughHistory(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.update(wheel(true, 40, 3))
	if n := h.pump(); n == 0 {
		t.Fatal("no history asked for")
	}
	p := h.plain()
	if !strings.Contains(p, "line 39") || strings.Contains(p, "line 48") {
		t.Fatalf("3 lines back:\n%s", p)
	}
	if !strings.Contains(p, "↑ 3 lines back · any key returns") {
		t.Fatalf("strip:\n%s", p)
	}
	h.update(wheel(true, 40, 3))
	h.pump()
	if p := h.plain(); !strings.Contains(p, "line 36") || !strings.Contains(p, "↑ 6 lines back") {
		t.Fatalf("6 lines back:\n%s", p)
	}
	h.update(wheel(false, 40, 3))
	h.update(wheel(false, 40, 3))
	h.pump()
	if p := h.plain(); !strings.Contains(p, "line 50") || strings.Contains(p, "lines back") {
		t.Fatalf("back to live:\n%s", p)
	}
}

func TestWheelStopsAtTheOldestLine(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(12), protocol.Cursor{Y: 8})
	for range 5 {
		h.update(wheel(true, 40, 3))
		h.pump()
	}
	if got := h.textAt(0); got != "line 1" || !strings.Contains(h.plain(), "↑ 3 lines back") {
		t.Fatalf("only 3 lines of history: row 0 %q\n%s", got, h.plain())
	}
}

func TestKeyAfterScrollingReturnsToLiveAndIsSent(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.update(wheel(true, 40, 3))
	h.pump()
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Text != "x" {
		t.Fatalf("key %+v", k)
	}
	if p := h.plain(); !strings.Contains(p, "line 50") || strings.Contains(p, "lines back") {
		t.Fatalf("not live after a key:\n%s", p)
	}
}

func TestScrollingBackHoldsAtMostTwoScreens(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(500), protocol.Cursor{Y: 8})
	for range 40 {
		h.update(wheel(true, 40, 3))
		h.pump()
		if n := len(h.m.scroll.styled); n > 2*testTabH {
			t.Fatalf("holds %d rows", n)
		}
	}
	if p := h.plain(); !strings.Contains(p, "line 372") || !strings.Contains(p, "↑ 120 lines back") {
		t.Fatalf("120 back:\n%s", p)
	}
}

func TestGutterWhileScrolledBack(t *testing.T) {
	h := start(t, withLineNumbers(t, "copy"), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	if h.m.gutter != 0 {
		t.Fatalf("a gutter on the live screen: %q", h.tabRow(0))
	}
	h.srv.take()
	for range 2 {
		h.update(wheel(true, 40, 3))
		h.pump()
	}
	if h.m.gutter == 0 {
		t.Fatal("no gutter while scrolled back")
	}
	// The program's cursor is on screen row 8, six rows below the view.
	for y, want := range map[int]string{0: "14", 8: "6"} {
		if got := h.gutterAt(y); got != want {
			t.Errorf("gutter row %d: %q, want %q", y, got, want)
		}
	}
	if got := h.textAt(0); got != "line 36" {
		t.Fatalf("row 0 %q", got)
	}
	h.update(wheel(false, 40, 3))
	h.update(wheel(false, 40, 3))
	if h.m.gutter != 0 {
		t.Fatal("the gutter stayed on the live screen")
	}
	// With "copy" the gutter never resizes the program.
	h.srv.none(t, protocol.TypeShow)
}

func TestGutterKeepsFullWidthHistory(t *testing.T) {
	h := start(t, withLineNumbers(t, "copy"), 120, testWinH, threeTabs)
	rows := numbered(50)
	rows[30].Text = strings.Repeat("a", testTabW-1) + "Z"
	h.fill(rows, protocol.Cursor{Y: 8})
	h.copyKeys("ctrl+x", "1", "9", "k", "$")
	if c := h.m.copy.cur; c.row != 30 || c.col != testTabW-1 {
		t.Fatalf("cursor %+v", c)
	}
	cur := h.m.View().Cursor
	if cur == nil || cur.X != testTabX+testTabW-1 || cur.Y != testTabY {
		t.Fatalf("the cursor in the last column isn't on screen: %+v", cur)
	}
	if row := h.tabRow(0); !strings.HasSuffix(row, "aZ") {
		t.Fatalf("the last column isn't shown: %q", row)
	}
	h.copyKeys("v")
	if !strings.Contains(h.view()[testTabY], "Z") || !strings.Contains(h.view()[testTabY], "\x1b[") {
		t.Fatalf("no highlight: %q", h.view()[testTabY])
	}
	// Back at the start of the row the view pans back.
	h.copyKeys("v", "0")
	if row := h.tabRow(0); !strings.Contains(row, " aaaa") {
		t.Fatalf("not panned back: %q", row)
	}
}

func TestStreamingOutputLeavesAScrolledViewStill(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.update(wheel(true, 40, 3))
	h.pump()
	want := h.textAt(0)
	for i := range 20 {
		h.stream(fmt.Sprintf("new %d", i))
		h.pump()
		for y := range testTabH {
			if got := h.textAt(y); y == 0 && got != want || got == "" {
				t.Fatalf("after %d new lines row %d is %q (row 0 was %q)\n%s", i+1, y, got, want, h.plain())
			}
		}
	}
	if !strings.Contains(h.plain(), "↑ 23 lines back") {
		t.Fatalf("strip:\n%s", h.plain())
	}
}

func TestGutterInCopyModeNumbersTheCursorRow(t *testing.T) {
	h := start(t, withLineNumbers(t, "copy"), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.press("ctrl+x")
	h.pump()
	// 41 history lines, so screen row 8 is line 50.
	for y, want := range map[int]string{8: "50", 7: "1", 0: "8"} {
		if got := h.gutterAt(y); got != want {
			t.Errorf("gutter row %d: %q, want %q", y, got, want)
		}
	}
	h.press("k", "k")
	if got, want := h.gutterAt(6), "48"; got != want {
		t.Errorf("after kk the cursor row says %q, want %q", got, want)
	}
	if got := h.gutterAt(8); got != "2" {
		t.Errorf("after kk the last row says %q", got)
	}
	h.press("q")
	if h.m.gutter != 0 {
		t.Fatal("the gutter stayed after leaving copy mode")
	}
}

func TestGutterAlways(t *testing.T) {
	h := start(t, withLineNumbers(t, "always"), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	if h.m.gutter == 0 {
		t.Fatal("no gutter with always")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != testTabW-h.m.gutter {
		t.Fatalf("show %+v", show.Shown)
	}
	// The cursor's row counts from the oldest line held, as off the live screen.
	if got := h.gutterAt(8); got != "50" {
		t.Errorf("cursor row: %q", got)
	}
	if got := h.gutterAt(7); got != "1" {
		t.Errorf("row above the cursor: %q", got)
	}
	if !strings.Contains(h.tabRow(8), "line 50") {
		t.Errorf("row 8: %q", h.tabRow(8))
	}
	// Scrolling and copy mode keep the width the program already has.
	h.srv.take()
	h.update(wheel(true, 40, 3))
	h.pump()
	h.copyKeys("ctrl+x", "k", "q")
	h.srv.none(t, protocol.TypeShow)
}

func TestGutterOff(t *testing.T) {
	h := start(t, withLineNumbers(t, "off"), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	h.srv.take()
	h.press("ctrl+x")
	h.pump()
	h.update(wheel(true, 40, 3))
	h.pump()
	if h.m.gutter != 0 {
		t.Fatal("a gutter with off")
	}
	h.srv.none(t, protocol.TypeShow)
	if row := h.tabRow(8); !strings.HasPrefix(row, "line 47") {
		t.Fatalf("row 8 %q", row)
	}
}

func TestGutterNeverBesideTheBarOrStrip(t *testing.T) {
	h := start(t, withLineNumbers(t, "always"), 120, testWinH, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	rows := strings.Split(h.plain(), "\n")
	if !strings.Contains(rows[2], "│   1  zsh") { // under the title: the border, the two-column edge, then the tab
		t.Fatalf("the bar moved: %q", rows[2])
	}
	if strip := ansi.Strip(rows[len(rows)-1]); strings.HasPrefix(strings.TrimSpace(strip), "1") {
		t.Fatalf("a number in the strip: %q", strip)
	}
}
