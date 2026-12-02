package app

// This file is scrolling back: the wheel, the rows of history the window
// holds to draw a scrolled-back view, and asking the server for them.

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// wheelLines is how far one wheel notch scrolls the window's own view.
const wheelLines = 3

// scrollback is how far the window has scrolled the focused tab back from
// its live screen, and the history rows it holds to draw that: at most two
// screens of them, around the rows in view.
type scrollback struct {
	tab  string
	hist int // history lines the server held at its last reply, or -1 before one
	back int // lines the view is scrolled up from the live screen
	// frozen stops hist following the server (copy mode), so row numbers
	// keep pointing at the same rows.
	frozen  bool
	probing bool // asked how much history there is

	styled map[int]string             // history rows to draw, by index from the oldest
	plain  map[int]protocol.PlainLine // the same rows as text (copy mode)
	asked  map[int]bool               // styled rows asked for and not yet come
	askedT map[int]bool               // plain rows asked for and not yet come
	spans  map[string]span            // requests not yet answered, by id
	// afterHist runs once the server has said how much history there is.
	afterHist []func()
}

// span is the rows one history request asked for.
type span struct {
	from, to int
	plain    bool
}

func newScrollback(tab string) scrollback {
	return scrollback{
		tab: tab, hist: -1,
		styled: map[int]string{}, plain: map[int]protocol.PlainLine{},
		asked: map[int]bool{}, askedT: map[int]bool{}, spans: map[string]span{},
	}
}

// scrolledBack reports whether the view is off the live screen, not counting copy mode.
func (m *Model) scrolledBack() bool { return m.copy == nil && m.scroll.back > 0 }

// toLive puts the view back on the live screen and lets go of the history rows.
func (m *Model) toLive() {
	m.scroll = newScrollback("")
}

// wheel handles a wheel notch: the program gets it when it asks for the
// wheel, else the window scrolls its own view.
func (m *Model) wheel(msg tea.MouseWheelMsg) {
	if m.focused == "" || m.link != linkUp || (m.mode != modeTab && m.mode != modeCopy) {
		return
	}
	up := msg.Button == tea.MouseWheelUp
	if !up && msg.Button != tea.MouseWheelDown {
		return
	}
	if s := m.screens[m.focused]; m.copy == nil && m.scroll.back == 0 && s != nil && s.wantsWheel {
		x := max(msg.X-m.barWidth()-m.gutter, 0)
		m.send(protocol.Message{Type: protocol.TypeWheel, Tab: m.focused, Up: up, X: x, Y: msg.Y, Mod: int(msg.Mod)})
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
	sb := &m.scroll
	if sb.tab != m.focused {
		*sb = newScrollback(m.focused)
	}
	sb.back = max(sb.back+n, 0)
	if sb.hist >= 0 {
		sb.back = min(sb.back, sb.hist)
	} else if m.copy != nil {
		sb.back = 0 // copy mode can't go above the screen until it knows the history
	}
	if m.copy != nil {
		m.copy.keepInView(m)
	} else if sb.back == 0 {
		m.toLive()
		return
	}
	m.fetch()
}

// window is the rows the window holds around the view: half a screen
// either side of it.
func (m *Model) window() (lo, hi int) {
	_, tabH := m.tabArea()
	top := m.scroll.hist - m.scroll.back
	return top - tabH/2, top + tabH + tabH/2
}

// fetch asks for the history rows the view needs that the window doesn't
// hold, and lets go of those it no longer needs.
func (m *Model) fetch() {
	sb := &m.scroll
	if sb.tab == "" {
		return
	}
	if sb.hist < 0 {
		if !sb.probing {
			sb.probing = true
			m.askHistory(span{})
		}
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
	lo, hi = max(lo, 0), min(hi, sb.hist)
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
	m.askHistory(span{from: first, to: last + 1, plain: plain})
}

// askHistory sends a history request for sp, remembered by its id until
// the reply. A request for no rows only learns hist.
func (m *Model) askHistory(sp span) {
	m.reqSeq++
	prefix := "scroll-"
	if sp.plain {
		prefix = "rows-"
	}
	id := prefix + strconv.Itoa(m.reqSeq)
	m.scroll.spans[id] = sp
	m.send(protocol.Message{Type: protocol.TypeHistory, ID: id, Tab: m.scroll.tab, From: sp.from, Count: sp.to - sp.from, Plain: sp.plain})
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
	delete(sb.spans, msg.ID)
	for i := sp.from; i < sp.to; i++ {
		if sp.plain {
			delete(sb.askedT, i)
		} else {
			delete(sb.asked, i)
		}
	}
	if !sp.plain {
		m.learnHist(msg.Total)
		if sb.tab == "" {
			return // nothing to scroll back to
		}
	}
	lo, hi := m.window()
	if sp.plain {
		for i, l := range msg.PlainLines {
			if row := msg.From + i; row >= lo && row < hi && row < sb.hist {
				sb.plain[row] = l
			}
		}
	} else {
		for row, l := range msg.Lines {
			if row >= lo && row < hi && row < sb.hist {
				sb.styled[row] = l
			}
		}
	}
	m.fetch()
}

// learnHist takes the history length a reply gave. A scrolled view keeps
// the same rows in view as history grows; copy mode keeps the first length
// it learns.
func (m *Model) learnHist(total int) {
	sb := &m.scroll
	first := sb.hist < 0
	sb.probing = false
	switch {
	case first:
		sb.hist = total
	case sb.frozen:
		return
	default:
		if sb.back > 0 {
			sb.back += total - sb.hist
		}
		sb.hist = total
	}
	sb.back = min(sb.back, sb.hist)
	if m.copy == nil && sb.back == 0 {
		m.toLive()
		return
	}
	if first {
		run := sb.afterHist
		sb.afterHist = nil
		for _, f := range run {
			f()
		}
	}
}

// historyFailed drops a request the server couldn't answer.
func (m *Model) historyFailed(id string) {
	if m.pendingCopy != nil && id == m.pendingCopy.id {
		m.pendingCopy = nil
		return
	}
	if m.find != nil && id == m.find.id {
		m.find = nil
		return
	}
	if sp, ok := m.scroll.spans[id]; ok {
		delete(m.scroll.spans, id)
		if sp.to == sp.from {
			m.scroll.probing = false
		}
	}
}

// tabRows is the styled rows to draw in the tab area: the live screen, or
// the scrolled-back view, or copy mode's frozen view with its selection.
func (m *Model) tabRows(tabH int) []string {
	s := m.screens[m.focused]
	if m.copy == nil && m.scroll.back == 0 {
		if s == nil {
			return nil
		}
		return s.lines[:min(tabH, len(s.lines))]
	}
	sb := &m.scroll
	rows := make([]string, tabH)
	for y := range rows {
		rel := y - sb.back
		switch {
		case rel < 0:
			rows[y] = sb.styled[sb.hist+rel]
		case m.copy != nil:
			if rel < len(m.copy.snapshot) {
				rows[y] = m.copy.snapshot[rel]
			}
		case s != nil && rel < len(s.lines):
			rows[y] = s.lines[rel]
		}
		if m.copy != nil {
			rows[y] = m.copy.highlight(rel, rows[y], m.theme)
		}
	}
	return rows
}

// scrollHint is the strip while scrolled back.
func (m *Model) scrollHint() string {
	unit := "lines"
	if m.scroll.back == 1 {
		unit = "line"
	}
	return "↑ " + strconv.Itoa(m.scroll.back) + " " + unit + " back · any key returns"
}
