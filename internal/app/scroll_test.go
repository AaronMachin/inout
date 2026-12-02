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

// The tests here use a 120×10 window: the tab bar takes 28 columns, so the
// tab area is 92×9 and starts at column 28.
const testBarW, testTabW, testTabH = 28, 92, 9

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
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: testTabH, Full: true, Lines: lines, Cursor: &cursor})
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

func (h *harness) historyReply(q protocol.Message) protocol.Message {
	hist := len(h.rows) - testTabH
	reply := protocol.Message{Type: protocol.TypeHistory, ID: q.ID, Tab: q.Tab}
	if q.Plain {
		reply.Total = len(h.rows)
		reply.From = min(max(q.From, 0), reply.Total)
		reply.PlainLines = h.rows[reply.From:min(reply.From+q.Count, reply.Total)]
		return reply
	}
	reply.Total = hist
	reply.From = min(max(q.From, 0), hist)
	reply.Lines = map[int]string{}
	for i := reply.From; i < min(reply.From+q.Count, hist); i++ {
		reply.Lines[i] = h.rows[i].Text
	}
	return reply
}

// tabRow is row y of the tab area as plain text, gutter included.
func (h *harness) tabRow(y int) string {
	rows := strings.Split(h.plain(), "\n")
	r := []rune(rows[y])
	if len(r) <= testBarW {
		return ""
	}
	return string(r[testBarW:])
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
	h := start(t, testSettings(t), 120, 10, threeTabs)
	m := screenOf("a", testTabH, map[int]string{0: "vim"})
	m.WantsWheel = true
	h.server(m)
	h.srv.take()
	h.update(wheel(true, testBarW+5, 2))
	w := h.srv.last(t, protocol.TypeWheel)
	if w.Tab != "a" || !w.Up || w.X != 5 || w.Y != 2 {
		t.Fatalf("wheel %+v", w)
	}
	if h.m.scroll.back != 0 {
		t.Fatal("the window scrolled itself as well")
	}
}

func TestWheelScrollsBackThroughHistory(t *testing.T) {
	h := start(t, testSettings(t), 120, 10, threeTabs)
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
	h := start(t, testSettings(t), 120, 10, threeTabs)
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
	h := start(t, testSettings(t), 120, 10, threeTabs)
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
	h := start(t, testSettings(t), 120, 10, threeTabs)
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
	h := start(t, withLineNumbers(t, "copy"), 120, 10, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	if h.m.gutter != 0 || strings.HasPrefix(strings.TrimSpace(h.tabRow(0)), "9") {
		t.Fatalf("a gutter on the live screen: %q", h.tabRow(0))
	}
	h.srv.take()
	h.update(wheel(true, 40, 3))
	h.pump()
	if h.m.gutter == 0 {
		t.Fatal("no gutter while scrolled back")
	}
	show := h.srv.last(t, protocol.TypeShow)
	if show.Shown[0].Cols != testTabW-h.m.gutter {
		t.Fatalf("show while the gutter shows: %+v, gutter %d", show.Shown, h.m.gutter)
	}
	// The program's cursor is on screen row 8, three rows below the view.
	for y, want := range map[int]string{0: "11", 8: "3"} {
		if got := h.gutterAt(y); got != want {
			t.Errorf("gutter row %d: %q, want %q", y, got, want)
		}
	}
	if !strings.Contains(h.tabRow(0), "line 39") {
		t.Fatalf("row 0 %q", h.tabRow(0))
	}
	// Scrolling further keeps the width, so no new show.
	h.update(wheel(true, 40, 3))
	h.pump()
	h.srv.none(t, protocol.TypeShow)

	h.update(wheel(false, 40, 3))
	h.update(wheel(false, 40, 3))
	if h.m.gutter != 0 {
		t.Fatal("the gutter stayed on the live screen")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != testTabW {
		t.Fatalf("show back on the live screen: %+v", show.Shown)
	}
}

func TestGutterInCopyModeNumbersTheCursorRow(t *testing.T) {
	h := start(t, withLineNumbers(t, "copy"), 120, 10, threeTabs)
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
	h := start(t, withLineNumbers(t, "always"), 120, 10, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	if h.m.gutter == 0 {
		t.Fatal("no gutter with always")
	}
	if show := h.srv.last(t, protocol.TypeShow); show.Shown[0].Cols != testTabW-h.m.gutter {
		t.Fatalf("show %+v", show.Shown)
	}
	if got := h.gutterAt(7); got != "1" {
		t.Errorf("row above the cursor: %q", got)
	}
	if !strings.Contains(h.tabRow(8), "line 50") {
		t.Errorf("row 8: %q", h.tabRow(8))
	}
}

func TestGutterOff(t *testing.T) {
	h := start(t, withLineNumbers(t, "off"), 120, 10, threeTabs)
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
	h := start(t, withLineNumbers(t, "always"), 120, 10, threeTabs)
	h.fill(numbered(50), protocol.Cursor{Y: 8})
	rows := strings.Split(h.plain(), "\n")
	if !strings.Contains(rows[1], "│ 1  zsh") {
		t.Fatalf("the bar moved: %q", rows[1])
	}
	if strip := ansi.Strip(rows[len(rows)-1]); strings.HasPrefix(strings.TrimSpace(strip), "1") {
		t.Fatalf("a number in the strip: %q", strip)
	}
}
