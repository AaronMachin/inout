package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// Ways the server stops.
const (
	stopRestart  = iota // let go of every tab, leaving its program running
	stopShutdown        // close every tab
)

// Run is the server: it listens on socket, brings back the saved tabs and
// serves app windows until a client asks it to restart or shut down, or ctx
// ends (a restart). A restart leaves every holder running for the next
// server; a shutdown closes every tab first.
func Run(ctx context.Context, socket string, s settings.Settings, version string) error {
	// Held until this server has let go of its tabs and saved them, so a
	// successor started by a restart reads what this one saved.
	unlock, err := lockServer(ctx, socket)
	if err != nil {
		return err
	}
	defer unlock()
	ln, err := listen(socket)
	if err != nil {
		return err
	}
	log.Printf("server: version %s listening on %s", version, socket)
	tabs := NewTabs(s)
	records, err := loadRecords()
	if err != nil {
		ln.Close()
		return err
	}
	// Every record is in pending before anything can restart or shut down
	// the server, so a save made then keeps them all.
	records = prepareStart(tabs, records)
	restored := make(chan struct{})
	go func() { tabs.restore(records); close(restored) }()

	srv := newServer(tabs)
	srv.build = version
	go srv.readEvents()
	srv.wg.Add(1)
	go srv.accept(ln)

	how := stopRestart
	select {
	case <-ctx.Done():
	case how = <-srv.stopping:
	}
	ln.Close()
	if how == stopShutdown {
		tabs.CloseAll()
	} else {
		tabs.DetachAll()
	}
	<-restored
	srv.close()
	return nil
}

// lockWait is how long a starting server waits for the lock: the time an
// old server may take to detach its tabs and save them.
var lockWait = 5 * time.Second

// lockServer takes the exclusive lock on a file next to socket, which a
// server holds for its whole life, so only one server runs. It waits up to
// lockWait for a server that is stopping or still starting, and gives up at
// once when the socket answers. The lock goes when
// the process does, however it ends.
func lockServer(ctx context.Context, socket string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(socket+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		// A server that is stopping has already closed its socket, so one
		// that answers is running for good: no point waiting for it.
		if answers(socket) || time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("another server is already running (%s is locked)", f.Name())
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// listen listens on socket, first removing one that nothing answers on (left
// by a server that didn't stop cleanly).
func listen(socket string) (net.Listener, error) {
	if answers(socket) {
		return nil, fmt.Errorf("another server is already running on %s", socket)
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, err
	}
	return net.Listen("unix", socket)
}

// loadRecords reads tabs.json. One that can't be read is moved aside rather
// than saved over, so the tabs in it aren't lost for good.
func loadRecords() ([]store.TabRecord, error) {
	records, err := store.LoadTabs(paths.Tabs())
	if err == nil {
		return records, nil
	}
	aside := paths.Tabs() + ".unreadable"
	if rerr := os.Rename(paths.Tabs(), aside); rerr != nil {
		return nil, fmt.Errorf("reading %s: %v (and couldn't move it aside: %v)", paths.Tabs(), err, rerr)
	}
	log.Printf("server: %s can't be read, so it was moved to %s and no tabs were brought back: %v", paths.Tabs(), aside, err)
	return nil, nil
}

// Server is what Run serves clients with.
type Server struct {
	tabs     *Tabs
	build    string        // the build, told to clients in welcome
	stopping chan int      // a client asked to restart or shut down
	done     chan struct{} // closed when the server stops serving
	wg       sync.WaitGroup

	mu      sync.Mutex // guards the fields below; never held across a Term call
	clients map[*client]bool
	nextID  int
	order   []string             // tab ids by order, including removed tabs whose event is still to come
	floatOf map[string]string    // each float's owner, as the last event left them
	inputs  map[string]*tabInput // each tab's input goroutine
}

// inputQueue is how many things may wait for one tab's input goroutine.
// More than that and the tab isn't taking them: the newest is dropped.
const inputQueue = 256

// tabInput runs what is sent to one tab (keys, pastes, wheel notches,
// resizes, history reads) in order, in its own goroutine, so a tab that
// stops taking input holds up only itself: never a window's reader, and
// never another tab.
type tabInput struct {
	id   string
	ops  chan func(*tabInput)
	stop chan struct{} // closed when the tab goes

	// Only the goroutine touches these.
	term       *term.Term // the Term the size is for
	cols, rows int        // 0×0 for a Term not yet sized: Attach sizes only the emulator, not the pty
}

func newServer(tabs *Tabs) *Server {
	return &Server{
		tabs:     tabs,
		stopping: make(chan int, 1),
		done:     make(chan struct{}),
		clients:  map[*client]bool{},
		inputs:   map[string]*tabInput{},
	}
}

func (s *Server) accept(ln net.Listener) {
	defer s.wg.Done()
	for {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		s.addClient(nc)
	}
}

// addClient serves a new connection. It reports false, having closed it,
// once the server has stopped serving.
func (s *Server) addClient(nc net.Conn) bool {
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		nc.Close()
		return false
	default:
	}
	s.nextID++
	c := newClient(s, nc, fmt.Sprintf("client-%d", s.nextID))
	s.clients[c] = true
	s.wg.Add(1)
	s.mu.Unlock()
	go func() { defer s.wg.Done(); c.serve() }()
	return true
}

// stop asks Run to stop. The first request wins.
func (s *Server) stop(how int) {
	select {
	case s.stopping <- how:
	default:
	}
}

// close drops every client and waits for their goroutines.
func (s *Server) close() {
	s.mu.Lock()
	close(s.done)
	clients := s.clientList()
	s.mu.Unlock()
	for _, c := range clients {
		c.drop()
	}
	s.wg.Wait()
}

func (s *Server) remove(c *client) {
	s.mu.Lock()
	delete(s.clients, c)
	s.mu.Unlock()
}

// clientList is the clients. s.mu must be held.
func (s *Server) clientList() []*client {
	out := make([]*client, 0, len(s.clients))
	for c := range s.clients {
		out = append(out, c)
	}
	return out
}

func (s *Server) clientsNow() []*client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientList()
}

// readEvents passes what happens to the tabs on to the clients. Events never
// closes, so it stops with the server. Nothing it does waits on a Term.
func (s *Server) readEvents() {
	for {
		select {
		case <-s.done:
			return
		case e := <-s.tabs.Events():
			s.handle(e)
		}
	}
}

func (s *Server) handle(e Event) {
	if e.Kind == EventOutput {
		for _, c := range s.clientsNow() {
			c.redraw(e.Tab)
		}
		return
	}
	list := s.tabs.List()
	// The order is of tabs that are not floats: a float is never moved to
	// when another tab goes. One that goes hands focus back to its owner.
	var ids []string
	floatOf := map[string]string{}
	for _, tab := range list {
		if owner := tab.Record.FloatOf; owner != "" {
			floatOf[tab.Record.ID] = owner
		} else {
			ids = append(ids, tab.Record.ID)
		}
	}
	s.mu.Lock()
	before := s.order
	owner := s.floatOf[e.Tab]
	s.floatOf = floatOf
	gone := ""
	if e.Kind == EventRemoved {
		gone = e.Tab
		if in := s.inputs[gone]; in != nil {
			close(in.stop)
			delete(s.inputs, gone)
		}
	}
	s.order = nextOrder(before, ids, gone)
	clients := s.clientList()
	s.mu.Unlock()

	msg := tabsMessage(list)
	for _, c := range clients {
		c.sendTabs(msg)
	}
	switch e.Kind {
	case EventRemoved:
		next := neighbour(before, ids, e.Tab)
		if owner != "" && slices.Contains(ids, owner) {
			next = owner
		}
		for _, c := range clients {
			c.vanished(e.Tab, next)
		}
	case EventAdded, EventChanged:
		// A tab restored after its clients showed it, or reconnected to a
		// new Term, takes the size it is shown at.
		s.fit(e.Tab)
		for _, c := range clients {
			c.redraw(e.Tab)
		}
	}
}

// nextOrder is the order after an event: the listed tabs (now, by order),
// keeping in place the tabs that have gone from the list but whose removal
// is still to be handled, so their neighbours can still be found. gone is
// the tab whose removal is being handled, if any.
func nextOrder(before, now []string, gone string) []string {
	out := slices.Clone(now)
	for i, id := range before {
		if id == gone || slices.Contains(out, id) {
			continue
		}
		// Put it after the nearest tab before it that is still in out.
		at := 0
		for j := i - 1; j >= 0; j-- {
			if k := slices.Index(out, before[j]); k >= 0 {
				at = k + 1
				break
			}
		}
		out = slices.Insert(out, at, id)
	}
	return out
}

// neighbour is the tab to move to when gone goes: the next one by order that
// is still listed, else the previous one, else (when gone was never in the
// order) the first listed; "" when none is left.
func neighbour(before, now []string, gone string) string {
	at := slices.Index(before, gone)
	if at < 0 {
		if len(now) > 0 {
			return now[0]
		}
		return ""
	}
	for _, id := range before[at+1:] {
		if slices.Contains(now, id) {
			return id
		}
	}
	for i := at - 1; i >= 0; i-- {
		if slices.Contains(now, before[i]) {
			return before[i]
		}
	}
	return ""
}

func tabsMessage(list []*Tab) protocol.Message {
	infos := make([]protocol.TabInfo, len(list))
	for i, tab := range list {
		r := tab.Record
		// A shell is running when a command has the pty; any other kind's
		// program is what runs, so the tab is running while it exists.
		running := r.Kind != "shell" || tab.Busy
		infos[i] = protocol.TabInfo{ID: r.ID, Name: r.Name, Kind: r.Kind, Cwd: r.Cwd, Running: running, Order: r.Order, Project: r.Project, Colour: tab.Colour, FloatOf: r.FloatOf}
	}
	return protocol.Message{Type: protocol.TypeTabs, Tabs: infos}
}

// fit sizes tab id as its last user shows it, or failing that, as any
// client shows it.
func (s *Server) fit(id string) {
	tab := s.tabs.Get(id)
	if tab == nil {
		return
	}
	clients := s.clientsNow()
	for _, c := range clients {
		if c.name == tab.LastUser {
			if cols, rows, ok := c.shownSize(id); ok {
				s.resize(id, cols, rows, nil)
				return
			}
		}
	}
	for _, c := range clients {
		if cols, rows, ok := c.shownSize(id); ok {
			s.resize(id, cols, rows, nil)
			return
		}
	}
}

// resize sizes tab id in its input goroutine, unless it is that size
// already, and has every client showing it redraw it. then, when not nil,
// runs after, whether or not the tab was resized (or the resize was dropped).
func (s *Server) resize(id string, cols, rows int, then func()) {
	queued := s.input(id, "a resize", func(in *tabInput) {
		in.resize(s, cols, rows)
		if then != nil {
			then()
		}
	})
	if !queued && then != nil {
		then()
	}
}

// input queues op for tab id's input goroutine, starting it if need be. It
// reports false, having logged that what was dropped, when the tab's queue
// is full or there is no such tab.
func (s *Server) input(id, what string, op func(*tabInput)) bool {
	if s.tabs.Get(id) == nil {
		return false
	}
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		return false
	default:
	}
	in := s.inputs[id]
	if in == nil {
		in = &tabInput{id: id, ops: make(chan func(*tabInput), inputQueue), stop: make(chan struct{})}
		s.inputs[id] = in
		go in.run(s.done)
	}
	s.mu.Unlock()
	select {
	case in.ops <- op:
		return true
	default:
		log.Printf("server: tab %s isn't taking input, so %s was dropped", id, what)
		return false
	}
}

func (in *tabInput) run(done <-chan struct{}) {
	for {
		select {
		case <-in.stop:
			return
		case <-done:
			return
		case op := <-in.ops:
			op(in)
		}
	}
}

// resize sizes the tab's Term, unless it is that size already.
func (in *tabInput) resize(s *Server, cols, rows int) {
	tab := s.tabs.Get(in.id)
	if tab == nil {
		return
	}
	if in.term != tab.Term {
		in.term, in.cols, in.rows = tab.Term, 0, 0
	}
	if in.cols == cols && in.rows == rows {
		return
	}
	in.cols, in.rows = cols, rows
	tab.Term.Resize(cols, rows)
	for _, c := range s.clientsNow() {
		c.redraw(in.id)
	}
}

// withTerm runs f on the tab's current Term, if the tab is still there.
func (in *tabInput) withTerm(s *Server, f func(*term.Term)) {
	if tab := s.tabs.Get(in.id); tab != nil {
		f(tab.Term)
	}
}
