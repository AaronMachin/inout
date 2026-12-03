package app

// This file is scrolling back: the wheel, the rows of history the window
// holds to draw a scrolled-back view, and asking the server for them.
//
// Rows are named by line number: the lines that have dropped off the top of
// the tab's history plus the index from the oldest line held. A line keeps
// its number as more output comes, even once the history is full.

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// wheelLines is how far one wheel notch scrolls the window's own view.
const wheelLines = 3

// scrollback is where the window's view of the focused tab sits when it is
// off the live screen, and the history rows it holds to draw that: at most
// two screens of them, around the rows in view.
type scrollback struct {
	tab string
	on  bool // the view is off the live screen (scrolled back, or copy mode)
	top int  // the line number at the top of the view, while on

	styled map[int]string             // history rows to draw, by line number
	plain  map[int]protocol.PlainLine // the same rows as text (copy mode)
	asked  map[int]bool               // styled rows asked for and not yet come
	askedT map[int]bool               // plain rows asked for and not yet come
	spans  map[string]span            // requests not yet answered, by id
}

// span is the rows one history request asked for.
type span struct {
	from, to int
	plain    bool
}

func newScrollback(tab string) scrollback {
	return scrollback{
		tab:    tab,
		styled: map[int]string{}, plain: map[int]protocol.PlainLine{},
		asked: map[int]bool{}, askedT: map[int]bool{}, spans: map[string]span{},
	}
}

// scrolledBack reports whether the view is off the live screen, not counting copy mode.
func (m *Model) scrolledBack() bool { return m.copy == nil && m.scroll.on }

// offLive reports whether the view is scrolled back or in copy mode.
func (m *Model) offLive() bool { return m.copy != nil || m.scroll.on }

// toLive puts the view back on the live screen and lets go of the history rows.
func (m *Model) toLive() { m.scroll = newScrollback("") }

// screenTop is the line number of the first screen row drawn: copy mode's
// frozen screen, or the live one.
func (m *Model) screenTop() int {
	if m.copy != nil {
		return m.copy.base
	}
	if s := m.screens[m.termID()]; s != nil {
		return s.top()
	}
	return 0
}

// oldest is the line number of the oldest line the tab still holds.
func (m *Model) oldest() int {
	if s := m.screens[m.termID()]; s != nil {
		return s.dropped
	}
	return 0
}

// floor is the highest the view and copy mode's cursor can go: the oldest
// line the tab holds, or in copy mode the frozen screen's first row when
// that is older. The window keeps the frozen rows itself, so a program that
// clears its scrollback (CSI 3 J) drops lines the server no longer has but
// copy mode still shows.
func (m *Model) floor() int {
	if m.copy != nil {
		return min(m.oldest(), m.copy.base)
	}
	return m.oldest()
}

// viewTop is the line number at the top of the view.
func (m *Model) viewTop() int {
	if m.scroll.on {
		return m.scroll.top
	}
	return m.screenTop()
}

// wheel handles a wheel notch: the program gets it when it asks for the
// wheel, else the window scrolls its own view.
func (m *Model) wheel(msg tea.MouseWheelMsg) {
	id := m.termID()
	if id == "" || m.link != linkUp || (m.mode != modeTab && m.mode != modeCopy) {
		return
	}
	up := msg.Button == tea.MouseWheelUp
	if !up && msg.Button != tea.MouseWheelDown {
		return
	}
	if s := m.screens[m.termID()]; !m.offLive() && s != nil && s.wantsWheel {
		ox, oy := m.termOrigin()
		x, y := max(msg.X-ox-m.gutter, 0), max(msg.Y-oy, 0)
		m.send(protocol.Message{Type: protocol.TypeWheel, Tab: id, Up: up, X: x, Y: y, Mod: int(msg.Mod)})
		return
	}
	if up {
		m.scrollBy(wheelLines)
	} else {
		m.scrollBy(-wheelLines)
	}
}

// scrollBy moves the view n lines further back (n < 0 towards the live
// screen). In copy mode the cursor stays in view.
func (m *Model) scrollBy(n int) {
	s := m.screens[m.termID()]
	if s == nil {
		return
	}
	sb := &m.scroll
	if !sb.on {
		*sb = newScrollback(m.termID())
		sb.on, sb.top = true, m.screenTop()
	}
	sb.top = max(sb.top-n, m.floor())
	if m.copy != nil {
		sb.top = min(sb.top, m.copy.base)
		m.copy.keepInView(m)
	} else if sb.top >= s.top() {
		m.toLive()
		return
	}
	m.fetch()
}

// screenChanged keeps a view that is off the live screen where it is when
// a screen for the focused tab comes: the rows under it don't move, history
// that has dropped off is let go, and lines that have scrolled into history
// below the view's top are asked for.
func (m *Model) screenChanged() {
	if !m.scroll.on {
		return
	}
	floor := m.floor()
	m.scroll.top = max(m.scroll.top, floor)
	if m.copy != nil {
		m.copy.cur.row = max(m.copy.cur.row, floor)
		m.copy.anchor.row = max(m.copy.anchor.row, floor)
	}
	m.fetch()
}

// window is the rows the window holds around the view: half a screen
// either side of it.
func (m *Model) window() (lo, hi int) {
	_, tabH := m.termArea()
	return m.scroll.top - tabH/2, m.scroll.top + tabH + tabH/2
}

// fetch asks for the history rows the view needs that the window doesn't
// hold, and lets go of those it no longer needs.
func (m *Model) fetch() {
	sb := &m.scroll
	if !sb.on {
		return
	}
	lo, hi := m.window()
	for i := range sb.styled {
		if i < lo || i >= hi {
			delete(sb.styled, i)
		}
	}
	for i := range sb.plain {
		if i < lo || i >= hi {
			delete(sb.plain, i)
		}
	}
	lo, hi = max(lo, m.oldest()), min(hi, m.screenTop())
	m.askMissing(lo, hi, false)
	if m.copy != nil {
		m.askMissing(lo, hi, true)
	}
}

// askMissing asks for the rows in [lo, hi) the window neither holds nor has asked for.
func (m *Model) askMissing(lo, hi int, plain bool) {
	sb := &m.scroll
	have, asked := func(i int) bool { _, ok := sb.styled[i]; return ok }, sb.asked
	if plain {
		have, asked = func(i int) bool { _, ok := sb.plain[i]; return ok }, sb.askedT
	}
	first, last := -1, -1
	for i := lo; i < hi; i++ {
		if !have(i) && !asked[i] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return
	}
	for i := first; i <= last; i++ {
		asked[i] = true
	}
	m.reqSeq++
	id := "scroll-" + strconv.Itoa(m.reqSeq)
	sb.spans[id] = span{from: first, to: last + 1, plain: plain}
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: sb.tab, From: first, Count: last + 1 - first, Plain: plain})
}

// historyReply takes the server's answer to a history request.
func (m *Model) historyReply(msg protocol.Message) {
	switch {
	case m.pendingCopy != nil && msg.ID == m.pendingCopy.id:
		m.finishCopy(msg)
		return
	case m.find != nil && msg.ID == m.find.id:
		m.searchReply(msg)
		return
	}
	sb := &m.scroll
	sp, ok := sb.spans[msg.ID]
	if !ok || msg.Tab != sb.tab {
		return
	}
	m.dropSpan(msg.ID, sp)
	lo, hi := m.window()
	hi = min(hi, m.screenTop())
	keep := func(row int) bool { return row >= lo && row < hi }
	if sp.plain {
		for i, l := range msg.PlainLines {
			if row := msg.From + i; keep(row) {
				sb.plain[row] = l
			}
		}
		return
	}
	for row, l := range msg.Lines {
		if keep(row) {
			sb.styled[row] = l
		}
	}
}

func (m *Model) dropSpan(id string, sp span) {
	sb := &m.scroll
	delete(sb.spans, id)
	for i := sp.from; i < sp.to; i++ {
		if sp.plain {
			delete(sb.askedT, i)
		} else {
			delete(sb.asked, i)
		}
	}
}

// historyFailed drops a request the server couldn't answer.
func (m *Model) historyFailed(id string) {
	switch {
	case m.pendingCopy != nil && id == m.pendingCopy.id:
		m.pendingCopy = nil
	case m.find != nil && id == m.find.id:
		m.find = nil
	default:
		if sp, ok := m.scroll.spans[id]; ok {
			m.dropSpan(id, sp)
		}
	}
}

// tabRows is the styled rows to draw in the tab area: the live screen, or
// the scrolled-back view, or copy mode's frozen view with its selection,
// panned sideways to keep copy mode's cursor in view.
func (m *Model) tabRows(tabH int) []string {
	s := m.screens[m.termID()]
	if !m.offLive() {
		if s == nil {
			return nil
		}
		return s.lines[:min(tabH, len(s.lines))]
	}
	top, base := m.viewTop(), m.screenTop()
	rows := make([]string, tabH)
	for y := range rows {
		line := top + y
		switch {
		case line < base:
			rows[y] = m.scroll.styled[line]
		case m.copy != nil:
			if i := line - base; i < len(m.copy.snapshot) {
				rows[y] = m.copy.snapshot[i]
			}
		case s != nil && line-base < len(s.lines):
			rows[y] = s.lines[line-base]
		}
		if m.copy != nil {
			rows[y] = m.copy.highlight(line, rows[y], m.theme)
			if m.copy.pan > 0 {
				rows[y] = ansi.TruncateLeft(rows[y], m.copy.pan, "")
			}
		}
	}
	return rows
}

// scrollHint is the strip while scrolled back.
func (m *Model) scrollHint() string {
	back := m.screenTop() - m.viewTop()
	unit := "lines"
	if back == 1 {
		unit = "line"
	}
	return "↑ " + strconv.Itoa(back) + " " + unit + " back · any key returns"
}
