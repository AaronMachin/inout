package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/term"
	uv "github.com/charmbracelet/ultraviolet"
)

// screenEvery is the least time between two screens of one tab to one client.
const screenEvery = 16 * time.Millisecond

// maxQueued is how many messages other than screens may wait for a client
// before it is taken to have stopped reading and is dropped.
const maxQueued = 1000

// client is one app window connected to the server.
type client struct {
	srv  *Server
	name string // what Tabs records as a tab's LastUser
	conn net.Conn
	enc  *protocol.Encoder
	done chan struct{} // closed when the client is dropped
	wake chan struct{} // something is queued

	mu      sync.Mutex // guards the fields below; never held across a Term call
	greeted bool
	closed  bool
	views   map[string]*view // the tabs it shows
	focused string
	queue   []protocol.Message // waiting to be written, ahead of screens
	screens []*queuedScreen
}

// view is one tab a client shows. Its goroutine sends the client the tab's
// screen when it changes, at most once per screenEvery, with only the rows
// that changed since the last one it sent. One screen at a time waits to be
// written: the next is taken from the tab once that one is out, so it is
// always the newest.
type view struct {
	tab   string
	dirty chan struct{} // the screen may have changed
	stop  chan struct{} // closed when the client stops showing the tab

	// Guarded by the client's mu.
	cols, rows int
	full       bool // the next screen sends every row
	focus      bool // the next screen says the client's focus moved to it
	claim      bool // before the next screen, use the tab: it was moved to without a show
}

type queuedScreen struct {
	msg     protocol.Message
	written chan struct{}
}

func newClient(s *Server, nc net.Conn, name string) *client {
	return &client{
		srv: s, name: name, conn: nc, enc: protocol.NewEncoder(nc),
		done: make(chan struct{}), wake: make(chan struct{}, 1),
		views: map[string]*view{},
	}
}

// serve reads the client's messages until it goes.
func (c *client) serve() {
	defer c.drop()
	go c.write()
	dec := protocol.NewDecoder(c.conn)
	for {
		m, err := dec.Next()
		var syntax *json.SyntaxError
		var typ *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax) || errors.As(err, &typ):
			c.send(protocol.Message{Type: protocol.TypeError, Text: "a message that isn't valid: " + err.Error()})
			continue
		case err != nil:
			return
		}
		if !c.handle(m) {
			return
		}
	}
}

// handle acts on one message. It reports false when the client should be dropped.
func (c *client) handle(m protocol.Message) bool {
	c.mu.Lock()
	greeted := c.greeted
	c.mu.Unlock()
	if !greeted && m.Type != protocol.TypeHello {
		c.fail(m.ID, "say hello first")
		return true
	}
	switch m.Type {
	case protocol.TypeHello:
		if m.Version != protocol.Version {
			// Written here rather than queued: the client is dropped next,
			// and this is the only way it learns why.
			c.conn.SetWriteDeadline(time.Now().Add(time.Second))
			c.enc.Send(protocol.Message{Type: protocol.TypeError, ID: m.ID,
				Text: fmt.Sprintf("this server speaks protocol version %d, not %d", protocol.Version, m.Version)})
			return false
		}
		c.send(protocol.Message{Type: protocol.TypeWelcome, Version: protocol.Version, Build: c.srv.build})
		c.mu.Lock()
		c.greeted = true
		c.mu.Unlock()
		c.sendTabs(tabsMessage(c.srv.tabs.List()))
	case protocol.TypeShow:
		c.show(m.Shown, m.Focused)
	case protocol.TypeKey:
		if m.Key == nil {
			c.fail(m.ID, "a key message needs a key")
			return true
		}
		k := m.Key.UV()
		c.input(m, "a key", func(tm *term.Term) { tm.SendKey(k) })
	case protocol.TypePaste:
		c.input(m, "a paste", func(tm *term.Term) { tm.Paste(m.Text) })
	case protocol.TypeWheel:
		c.input(m, "a wheel notch", func(tm *term.Term) { tm.Wheel(m.Up, m.X, m.Y, uv.KeyMod(m.Mod)) })
	case protocol.TypeHistory:
		c.history(m)
	case protocol.TypeNew:
		if m.FloatOf != "" {
			if _, err := c.srv.tabs.NewFloat(m.FloatOf, c.tabCwd(m.FloatOf)); err != nil {
				c.fail(m.ID, err.Error())
			}
			return true
		}
		cwd := m.Cwd
		if cwd == "" {
			cwd = c.focusedCwd() // New falls back to $HOME
		}
		if _, err := c.srv.tabs.New(m.Kind, cwd, m.Name, m.Argv); err != nil {
			c.fail(m.ID, err.Error())
		}
	case protocol.TypeClose:
		// Close writes to the holder, which a stuck tab may not read: in
		// its own goroutine, so the reader carries on whatever happens.
		go c.srv.tabs.Close(m.Tab)
	case protocol.TypeRename:
		c.srv.tabs.Rename(m.Tab, m.Name)
	case protocol.TypeMove:
		c.srv.tabs.Move(m.Tab, m.To)
	case protocol.TypeRestart:
		c.srv.stop(stopRestart)
	case protocol.TypeShutdown:
		c.srv.stop(stopShutdown)
	default:
		c.fail(m.ID, fmt.Sprintf("unknown message type %q", m.Type))
	}
	return true
}

func (c *client) fail(id, text string) {
	c.send(protocol.Message{Type: protocol.TypeError, ID: id, Text: text})
}

// show sets what the client shows. A tab it starts showing, or shows at a
// new size, gets a full screen. The client becomes the last user of every
// tab it shows, each sized as it shows it.
func (c *client) show(shown []protocol.ShownTab, focused string) {
	want := map[string]protocol.ShownTab{}
	for _, st := range shown {
		if st.Cols >= 1 && st.Rows >= 1 {
			want[st.Tab] = st
		}
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	for id, v := range c.views {
		if _, ok := want[id]; !ok {
			close(v.stop)
			delete(c.views, id)
		}
	}
	changed := map[string]*view{}
	for id, st := range want {
		v := c.views[id]
		if v == nil {
			v = c.startView(id)
		} else if v.cols == st.Cols && v.rows == st.Rows {
			continue
		}
		v.cols, v.rows, v.full = st.Cols, st.Rows, true
		changed[id] = v
	}
	c.focused = focused
	c.mu.Unlock()
	for id, st := range want {
		if c.srv.tabs.Get(id) != nil {
			c.srv.tabs.SetLastUser(id, c.name)
		}
		v := changed[id]
		// The redraw comes after the resize, so the full screen is at the new size.
		c.srv.resize(id, st.Cols, st.Rows, func() {
			if v != nil {
				v.redraw()
			}
		})
	}
}

// startView starts showing tab id. c.mu must be held.
func (c *client) startView(id string) *view {
	v := &view{tab: id, dirty: make(chan struct{}, 1), stop: make(chan struct{})}
	c.views[id] = v
	go c.runView(v)
	return v
}

// input makes the client the last user of the tab m names (the focused tab
// when m names none) and has the tab's input goroutine size it as the client
// shows it and then run f on its Term.
func (c *client) input(m protocol.Message, what string, f func(*term.Term)) {
	c.mu.Lock()
	id := m.Tab
	if id == "" {
		id = c.focused
	}
	var cols, rows int
	if v := c.views[id]; v != nil {
		cols, rows = v.cols, v.rows
	}
	c.mu.Unlock()
	if c.srv.tabs.Get(id) == nil {
		c.fail(m.ID, "no such tab")
		return
	}
	c.srv.tabs.SetLastUser(id, c.name)
	c.srv.input(id, what, func(in *tabInput) {
		if cols > 0 {
			in.resize(c.srv, cols, rows)
		}
		in.withTerm(c.srv, f)
	})
}

// shownSize is the size the client shows tab id at, if it shows it.
func (c *client) shownSize(id string) (cols, rows int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.views[id]; v != nil {
		return v.cols, v.rows, true
	}
	return 0, 0, false
}

// focusedCwd is the folder of the client's focused tab's program, or "".
func (c *client) focusedCwd() string {
	c.mu.Lock()
	id := c.focused
	c.mu.Unlock()
	return c.tabCwd(id)
}

// tabCwd is the folder of tab id's program now, the folder last recorded for
// it when it doesn't answer, or "" for no such tab.
func (c *client) tabCwd(id string) string {
	tab := c.srv.tabs.Get(id)
	if tab == nil {
		return ""
	}
	got := make(chan string, 1)
	go func() { _, _, cwd := tab.Term.Info(); got <- cwd }()
	select {
	case cwd := <-got:
		if cwd != "" {
			return cwd
		}
	case <-time.After(infoWait): // a stuck tab: Info waits to write to its holder
	}
	return tab.Record.Cwd
}

// infoWait is how long new waits for the focused tab's folder: a little
// longer than Info itself waits for an answer.
const infoWait = 1500 * time.Millisecond

// vanished deals with tab gone having gone: the client stops showing it, and
// if it had focus, moves to next at the same size, with a full screen that
// says so. With no next, the client is left without a focused tab.
func (c *client) vanished(gone, next string) {
	c.mu.Lock()
	v := c.views[gone]
	if v != nil {
		close(v.stop)
		delete(c.views, gone)
	}
	// A screen of it still waiting would arrive after the tabs that drop it.
	c.screens = slices.DeleteFunc(c.screens, func(q *queuedScreen) bool {
		if q.msg.Tab == gone {
			close(q.written)
			return true
		}
		return false
	})
	if c.focused != gone || c.closed {
		c.mu.Unlock()
		return
	}
	c.focused = ""
	if next == "" {
		c.mu.Unlock()
		return
	}
	cols, rows := defaultCols, defaultRows
	if v != nil {
		cols, rows = v.cols, v.rows
	}
	n := c.views[next]
	if n == nil {
		n = c.startView(next)
	}
	n.cols, n.rows, n.full, n.focus, n.claim = cols, rows, true, true, true
	c.focused = next
	c.mu.Unlock()
	n.redraw()
}

// redraw tells the client's view of tab id, if any, that its screen may have changed.
func (c *client) redraw(id string) {
	c.mu.Lock()
	v := c.views[id]
	c.mu.Unlock()
	if v != nil {
		v.redraw()
	}
}

func (v *view) redraw() {
	select {
	case v.dirty <- struct{}{}:
	default:
	}
}

// runView sends v's tab's screen to the client as it changes.
func (c *client) runView(v *view) {
	var last []string
	var lastCursor protocol.Cursor
	var lastWheel bool
	var lastHistory, lastDropped int
	var sentAt time.Time
	for {
		select {
		case <-v.stop:
			return
		case <-c.done:
			return
		case <-v.dirty:
		}
		if wait := screenEvery - time.Since(sentAt); wait > 0 {
			select {
			case <-v.stop:
				return
			case <-c.done:
				return
			case <-time.After(wait):
			}
		}
		c.mu.Lock()
		claim := v.claim
		v.claim = false
		c.mu.Unlock()
		if claim && !c.claim(v) {
			return
		}
		tab := c.srv.tabs.Get(v.tab)
		if tab == nil {
			continue
		}
		tv := tab.Term.View()
		lines, wheel := tv.Lines, tv.WantsWheel
		cursor := protocol.Cursor{X: tv.Cursor.X, Y: tv.Cursor.Y, Hidden: tv.CursorHidden}

		c.mu.Lock()
		full, focus := v.full || len(lines) != len(last), v.focus
		v.full, v.focus = false, false
		c.mu.Unlock()
		m := protocol.Message{Type: protocol.TypeScreen, Tab: v.tab, Rows: len(lines), Full: full,
			Lines: map[int]string{}, Cursor: &cursor, WantsWheel: wheel, History: tv.History, Dropped: tv.Dropped}
		if focus {
			m.Focused = v.tab
		}
		for y, l := range lines {
			if full || l != last[y] {
				m.Lines[y] = l
			}
		}
		// A line can scroll into history without the screen changing (a
		// stream of the same line), and the app needs to know it moved.
		if !full && !focus && len(m.Lines) == 0 && cursor == lastCursor && wheel == lastWheel &&
			tv.History == lastHistory && tv.Dropped == lastDropped {
			continue
		}
		q := &queuedScreen{msg: m, written: make(chan struct{})}
		if !c.queueScreen(v, q) {
			return
		}
		select {
		case <-q.written:
		case <-v.stop:
			return
		case <-c.done:
			return
		}
		last, lastCursor, lastWheel, sentAt = lines, cursor, wheel, time.Now()
		lastHistory, lastDropped = tv.History, tv.Dropped
	}
}

// claim makes the client the last user of v's tab, which it was moved to
// without a show, and waits for the tab to be sized as v shows it. It
// reports false when v or the client has stopped meanwhile.
func (c *client) claim(v *view) bool {
	c.mu.Lock()
	cols, rows := v.cols, v.rows
	c.mu.Unlock()
	if c.srv.tabs.Get(v.tab) != nil {
		c.srv.tabs.SetLastUser(v.tab, c.name)
	}
	sized := make(chan struct{})
	c.srv.resize(v.tab, cols, rows, func() { close(sized) })
	select {
	case <-sized:
		return true
	case <-v.stop:
		return false
	case <-c.done:
		return false
	}
}

// queueScreen queues q for the writer, unless v has stopped: a tab no longer
// shown gets no more screens.
func (c *client) queueScreen(v *view, q *queuedScreen) bool {
	c.mu.Lock()
	if c.closed || c.views[v.tab] != v {
		c.mu.Unlock()
		return false
	}
	c.screens = append(c.screens, q)
	c.mu.Unlock()
	c.poke()
	return true
}

// send queues m. A client that lets too many pile up has stopped reading and is dropped.
func (c *client) send(m protocol.Message) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.queue = append(c.queue, m)
	tooMany := len(c.queue) > maxQueued
	c.mu.Unlock()
	if tooMany {
		log.Printf("server: %s isn't reading what it is sent, so it was dropped", c.name)
		go c.drop()
		return
	}
	c.poke()
}

// sendTabs queues a tabs message once the client has said hello, replacing
// one still waiting: only the newest list matters.
func (c *client) sendTabs(m protocol.Message) {
	c.mu.Lock()
	if !c.greeted || c.closed {
		c.mu.Unlock()
		return
	}
	for i := range c.queue {
		if c.queue[i].Type == protocol.TypeTabs {
			c.queue[i] = m
			c.mu.Unlock()
			return
		}
	}
	c.mu.Unlock()
	c.send(m)
}

func (c *client) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// write writes what is queued: other messages first, then screens.
func (c *client) write() {
	for {
		c.mu.Lock()
		var m protocol.Message
		var q *queuedScreen
		switch {
		case len(c.queue) > 0:
			m, c.queue = c.queue[0], c.queue[1:]
		case len(c.screens) > 0:
			q, c.screens = c.screens[0], c.screens[1:]
			m = q.msg
		default:
			c.mu.Unlock()
			select {
			case <-c.wake:
				continue
			case <-c.done:
				return
			}
		}
		c.mu.Unlock()
		err := c.enc.Send(m)
		if q != nil {
			close(q.written)
		}
		if errors.Is(err, protocol.ErrTooLong) {
			log.Printf("server: a %s message for %s was too long to send", m.Type, c.name)
		} else if err != nil {
			c.drop()
			return
		}
	}
}

// history answers a history request, from the tab's input goroutine (the
// Term calls wait on the tab): styled scrollback lines, or unstyled rows
// through the scrollback and then the screen, by line number.
func (c *client) history(m protocol.Message) {
	if c.srv.tabs.Get(m.Tab) == nil {
		c.fail(m.ID, "no such tab")
		return
	}
	queued := c.srv.input(m.Tab, "a history request", func(in *tabInput) {
		in.withTerm(c.srv, func(tm *term.Term) { c.send(historyReply(tm, m)) })
	})
	if !queued {
		c.fail(m.ID, "the tab isn't answering")
	}
}

func historyReply(tm *term.Term, m protocol.Message) protocol.Message {
	reply := protocol.Message{Type: protocol.TypeHistory, ID: m.ID, Tab: m.Tab}
	p := tm.HistoryPage(m.From, m.Count, m.Plain)
	reply.From, reply.Dropped, reply.Total = p.From, p.Dropped, p.Held
	if m.Plain {
		for _, r := range p.Plain {
			reply.PlainLines = append(reply.PlainLines, protocol.PlainLine{Text: r.Text, Wrapped: r.Wrapped})
		}
		return reply
	}
	reply.Lines = map[int]string{}
	for i, l := range p.Styled {
		reply.Lines[p.From+i] = l
	}
	return reply
}

// drop disconnects the client.
func (c *client) drop() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	for id, v := range c.views {
		close(v.stop)
		delete(c.views, id)
	}
	c.queue, c.screens = nil, nil
	c.mu.Unlock()
	close(c.done)
	c.conn.Close()
	c.srv.remove(c)
}
