package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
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
			c.fail(m.ID, fmt.Sprintf("this server speaks protocol version %d, not %d", protocol.Version, m.Version))
			return false
		}
		c.send(protocol.Message{Type: protocol.TypeWelcome, Version: protocol.Version})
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
		if tab := c.useOrFail(m); tab != nil {
			tab.Term.SendKey(m.Key.UV())
		}
	case protocol.TypePaste:
		if tab := c.useOrFail(m); tab != nil {
			tab.Term.Paste(m.Text)
		}
	case protocol.TypeWheel:
		if tab := c.useOrFail(m); tab != nil {
			tab.Term.Wheel(m.Up, m.X, m.Y, uv.KeyMod(m.Mod))
		}
	case protocol.TypeHistory:
		c.history(m)
	case protocol.TypeNew:
		cwd := m.Cwd
		if cwd == "" {
			cwd = c.focusedCwd() // New falls back to $HOME
		}
		if _, err := c.srv.tabs.New(m.Kind, cwd, m.Name, m.Argv); err != nil {
			c.fail(m.ID, err.Error())
		}
	case protocol.TypeClose:
		c.srv.tabs.Close(m.Tab)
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
	var changed []*view
	for id, st := range want {
		v := c.views[id]
		if v == nil {
			v = c.startView(id)
		} else if v.cols == st.Cols && v.rows == st.Rows {
			continue
		}
		v.cols, v.rows, v.full = st.Cols, st.Rows, true
		changed = append(changed, v)
	}
	c.focused = focused
	c.mu.Unlock()
	for id := range want {
		c.use(id) // before the redraw, so the full screen is at the new size
	}
	for _, v := range changed {
		v.redraw()
	}
}

// startView starts showing tab id. c.mu must be held.
func (c *client) startView(id string) *view {
	v := &view{tab: id, dirty: make(chan struct{}, 1), stop: make(chan struct{})}
	c.views[id] = v
	go c.runView(v)
	return v
}

// useOrFail is use for the tab m names, telling the client when there is no such tab.
func (c *client) useOrFail(m protocol.Message) *Tab {
	tab := c.use(m.Tab)
	if tab == nil {
		c.fail(m.ID, "no such tab")
	}
	return tab
}

// use makes the client the last user of tab id (the focused tab when id is
// empty) and sizes the tab as the client shows it. It returns the tab, or
// nil when there is no such tab.
func (c *client) use(id string) *Tab {
	c.mu.Lock()
	if id == "" {
		id = c.focused
	}
	var cols, rows int
	if v := c.views[id]; v != nil {
		cols, rows = v.cols, v.rows
	}
	c.mu.Unlock()
	tab := c.srv.tabs.Get(id)
	if tab == nil {
		return nil
	}
	c.srv.tabs.SetLastUser(id, c.name)
	if cols > 0 {
		c.srv.resize(tab, cols, rows)
	}
	return tab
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
	tab := c.srv.tabs.Get(id)
	if tab == nil {
		return ""
	}
	_, _, cwd := tab.Term.Info()
	return cwd
}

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
		var tab *Tab
		if claim {
			tab = c.use(v.tab) // here, not in vanished: resizing waits on the tab
		} else {
			tab = c.srv.tabs.Get(v.tab)
		}
		if tab == nil {
			continue
		}
		lines, pos, hidden := tab.Term.Screen()
		wheel := tab.Term.WantsWheel()
		cursor := protocol.Cursor{X: pos.X, Y: pos.Y, Hidden: hidden}

		c.mu.Lock()
		full, focus := v.full || len(lines) != len(last), v.focus
		v.full, v.focus = false, false
		c.mu.Unlock()
		m := protocol.Message{Type: protocol.TypeScreen, Tab: v.tab, Rows: len(lines), Full: full,
			Lines: map[int]string{}, Cursor: &cursor, WantsWheel: wheel}
		if focus {
			m.Focused = v.tab
		}
		for y, l := range lines {
			if full || l != last[y] {
				m.Lines[y] = l
			}
		}
		if !full && !focus && len(m.Lines) == 0 && cursor == lastCursor && wheel == lastWheel {
			continue
		}
		q := &queuedScreen{msg: m, written: make(chan struct{})}
		if !c.queueScreen(q) {
			return
		}
		select {
		case <-q.written:
		case <-c.done:
			return
		}
		last, lastCursor, lastWheel, sentAt = lines, cursor, wheel, time.Now()
	}
}

func (c *client) queueScreen(q *queuedScreen) bool {
	c.mu.Lock()
	if c.closed {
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

// history answers a history request: styled scrollback lines, or unstyled
// rows through the scrollback and then the screen.
func (c *client) history(m protocol.Message) {
	tab := c.srv.tabs.Get(m.Tab)
	if tab == nil {
		c.fail(m.ID, "no such tab")
		return
	}
	reply := protocol.Message{Type: protocol.TypeHistory, ID: m.ID, Tab: m.Tab}
	if m.Plain {
		screen, _, _ := tab.Term.Screen()
		reply.Total = tab.Term.HistoryLen() + len(screen)
		reply.From = min(max(m.From, 0), reply.Total)
		for _, p := range tab.Term.PlainLines(reply.From, m.Count) {
			reply.PlainLines = append(reply.PlainLines, protocol.PlainLine{Text: p.Text, Wrapped: p.Wrapped})
		}
	} else {
		reply.Total = tab.Term.HistoryLen()
		reply.From = min(max(m.From, 0), reply.Total)
		reply.Lines = map[int]string{}
		for i, l := range tab.Term.History(reply.From, m.Count) {
			reply.Lines[reply.From+i] = l
		}
	}
	c.send(reply)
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
