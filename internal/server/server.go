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
	stopping chan int      // a client asked to restart or shut down
	done     chan struct{} // closed when the server stops serving
	wg       sync.WaitGroup

	mu      sync.Mutex // guards the fields below; never held across a Term call
	clients map[*client]bool
	nextID  int
	order   []string            // tab ids by order, as last announced
	sizes   map[string]*tabSize // each tab's size, as last set
}

// tabSize is a tab's size, as the server last set it. Its lock is held
// across the Resize, so two clients resizing at once leave the tab at the
// size recorded.
type tabSize struct {
	mu         sync.Mutex
	term       *term.Term // the Term the size is for: a new one starts at the default
	cols, rows int
}

func newServer(tabs *Tabs) *Server {
	return &Server{
		tabs:     tabs,
		stopping: make(chan int, 1),
		done:     make(chan struct{}),
		clients:  map[*client]bool{},
		sizes:    map[string]*tabSize{},
	}
}

func (s *Server) accept(ln net.Listener) {
	defer s.wg.Done()
	for {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		select {
		case <-s.done:
			s.mu.Unlock()
			nc.Close()
			continue
		default:
		}
		s.nextID++
		c := newClient(s, nc, fmt.Sprintf("client-%d", s.nextID))
		s.clients[c] = true
		s.wg.Add(1)
		s.mu.Unlock()
		go func() { defer s.wg.Done(); c.serve() }()
	}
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
	ids := make([]string, len(list))
	for i, tab := range list {
		ids[i] = tab.Record.ID
	}
	s.mu.Lock()
	before := s.order
	s.order = ids
	if e.Kind == EventRemoved {
		delete(s.sizes, e.Tab)
	}
	clients := s.clientList()
	s.mu.Unlock()

	msg := tabsMessage(list)
	for _, c := range clients {
		c.sendTabs(msg)
	}
	switch e.Kind {
	case EventRemoved:
		next := neighbour(before, ids, e.Tab)
		for _, c := range clients {
			c.vanished(e.Tab, next)
		}
	case EventAdded, EventChanged:
		// A tab restored after its clients showed it, or reconnected to a
		// new Term at the default size, takes the size it is shown at. In
		// its own goroutine: a Resize waits on the tab, and one stuck tab
		// must not hold up every client's events.
		go s.fit(e.Tab)
		for _, c := range clients {
			c.redraw(e.Tab)
		}
	}
}

// neighbour is the tab to move to when gone goes: the next one by order that
// is still there, else the previous one; "" when none is left.
func neighbour(before, now []string, gone string) string {
	at := slices.Index(before, gone)
	if at < 0 {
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
		infos[i] = protocol.TabInfo{ID: r.ID, Name: r.Name, Kind: r.Kind, Cwd: r.Cwd, Running: true, Order: r.Order}
	}
	return protocol.Message{Type: protocol.TypeTabs, Tabs: infos}
}

// fit sizes tab id to how its last user shows it, or failing that, how any
// client shows it.
func (s *Server) fit(id string) {
	tab := s.tabs.Get(id)
	if tab == nil {
		return
	}
	var cols, rows int
	for _, c := range s.clientsNow() {
		if w, h, ok := c.shownSize(id); ok && (cols == 0 || c.name == tab.LastUser) {
			cols, rows = w, h
		}
	}
	if cols > 0 {
		s.resize(tab, cols, rows)
	}
}

// resize sets tab's size, unless it is that size already, and has every
// client showing it redraw it.
func (s *Server) resize(tab *Tab, cols, rows int) {
	id := tab.Record.ID
	s.mu.Lock()
	sz := s.sizes[id]
	if sz == nil || sz.term != tab.Term {
		sz = &tabSize{term: tab.Term, cols: defaultCols, rows: defaultRows}
		s.sizes[id] = sz
	}
	s.mu.Unlock()
	sz.mu.Lock()
	if sz.cols == cols && sz.rows == rows {
		sz.mu.Unlock()
		return
	}
	sz.cols, sz.rows = cols, rows
	tab.Term.Resize(cols, rows)
	sz.mu.Unlock()
	for _, c := range s.clientsNow() {
		c.redraw(id)
	}
}
