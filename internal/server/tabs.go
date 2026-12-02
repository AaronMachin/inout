// Package server keeps InOut's tabs: one Term per tab, connected to the
// holder that runs the tab's program, saved to tabs.json and brought back
// when the server restarts or the Mac does.
package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// defaultCols and defaultRows size a tab until a client shows it.
const defaultCols, defaultRows = 80, 24

// saveDelay is how long a change waits for others before tabs.json is saved,
// so a burst of changes is one save, well inside the 1 s promise.
const saveDelay = 250 * time.Millisecond

// infoEvery is how often a tab's program name and folder are refreshed.
const infoEvery = 2 * time.Second

// closeAllWait is how long CloseAll waits for the programs to exit.
const closeAllWait = 3 * time.Second

// Event kinds.
const (
	EventAdded   = "added"
	EventRemoved = "removed"
	EventChanged = "changed" // name, folder, order or program (after a restore)
	EventOutput  = "output"  // the screen changed
)

// Event says something happened to a tab.
type Event struct {
	Kind string
	Tab  string
}

// Tab is one tab. Get and List return copies, so reading one is safe while
// the tabs change.
type Tab struct {
	Record   store.TabRecord
	Term     *term.Term
	LastUser string
}

type entry struct {
	tab  Tab
	stop chan struct{} // closed to stop watch
	done chan struct{} // closed when watch returns
}

// Tabs is every tab the server has.
type Tabs struct {
	settings settings.Settings

	mu        sync.Mutex
	tabs      map[string]*entry
	closed    bool // after DetachAll or CloseAll: no more saves
	saveTimer *time.Timer

	saveMu sync.Mutex   // one write of tabs.json at a time
	saves  atomic.Int64 // how many saves, for tests

	events *eventQueue

	claudeMu   sync.Mutex
	lastClaude time.Time
}

// NewTabs makes an empty set of tabs. Start fills it from the saved records.
func NewTabs(s settings.Settings) *Tabs {
	return &Tabs{settings: s, tabs: map[string]*entry{}, events: newEventQueue()}
}

// Events delivers what happens to the tabs. Output and changed events for a
// tab that are still waiting to be read are not repeated, so a slow reader
// sees one for many updates.
func (ts *Tabs) Events() <-chan Event { return ts.events.out }

// New starts a tab. kind is "shell" (the settings' shell, as a login
// shell), "claude" (a new Claude session) or "command" (argv). An empty
// name means the tab is named after its program; cwd falls back to $HOME.
func (ts *Tabs) New(kind, cwd, name string, argv []string) (*Tab, error) {
	rec := store.TabRecord{ID: newID(), Kind: kind, Cwd: usableDir(cwd), Name: name, Renamed: name != ""}
	switch kind {
	case "shell":
		rec.Argv = ts.shellArgv()
	case "claude":
		rec.ClaudeSession = newUUID()
		rec.Argv = []string{"claude", "--session-id", rec.ClaudeSession}
	case "command":
		if len(argv) == 0 {
			return nil, errors.New("a command tab needs a program to run")
		}
		rec.Argv = slices.Clone(argv)
	default:
		return nil, fmt.Errorf("unknown kind of tab %q", kind)
	}
	if !rec.Renamed {
		rec.Name = filepath.Base(rec.Argv[0])
	}
	if ts.isClosed() {
		return nil, errors.New("the server is stopping")
	}
	tm, err := ts.launch(rec)
	if err != nil {
		return nil, err
	}
	rec.Order = -1
	tab := ts.add(rec, tm)
	ts.markDirty()
	return &tab, nil
}

// add lists a tab and starts watching it, returning a copy. A negative
// Order puts the tab last.
func (ts *Tabs) add(rec store.TabRecord, tm *term.Term) Tab {
	e := &entry{tab: Tab{Record: rec, Term: tm}, stop: make(chan struct{}), done: make(chan struct{})}
	ts.mu.Lock()
	if rec.Order < 0 {
		e.tab.Record.Order = 0
		for _, other := range ts.tabs {
			e.tab.Record.Order = max(e.tab.Record.Order, other.tab.Record.Order+1)
		}
	}
	ts.tabs[rec.ID] = e
	tab := e.tab
	ts.mu.Unlock()
	go ts.watch(rec.ID, tm, e.stop, e.done)
	ts.events.push(Event{EventAdded, rec.ID})
	return tab
}

// Close hangs up the tab's program. The tab goes once the program exits.
func (ts *Tabs) Close(id string) {
	if tab := ts.Get(id); tab != nil {
		tab.Term.Close()
	}
}

// Rename names the tab. An empty name goes back to naming it after its program.
func (ts *Tabs) Rename(id, name string) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.Name, r.Renamed = name, name != ""
		return true
	})
}

// Move puts the tab at position to in List's order.
func (ts *Tabs) Move(id string, to int) {
	ts.mu.Lock()
	if ts.tabs[id] == nil {
		ts.mu.Unlock()
		return
	}
	order := ts.ordered()
	from := slices.IndexFunc(order, func(e *entry) bool { return e.tab.Record.ID == id })
	moving := order[from]
	order = slices.Delete(order, from, from+1)
	to = min(max(to, 0), len(order))
	order = slices.Insert(order, to, moving)
	for i, e := range order {
		e.tab.Record.Order = i
	}
	ts.mu.Unlock()
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
}

// SetLastUser records who last used the tab.
func (ts *Tabs) SetLastUser(id, user string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if e := ts.tabs[id]; e != nil {
		e.tab.LastUser = user
	}
}

// Get returns a copy of the tab, or nil if there is no such tab.
func (ts *Tabs) Get(id string) *Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	e := ts.tabs[id]
	if e == nil {
		return nil
	}
	tab := e.tab
	return &tab
}

// List returns copies of every tab, by Order.
func (ts *Tabs) List() []*Tab {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var out []*Tab
	for _, e := range ts.ordered() {
		tab := e.tab
		out = append(out, &tab)
	}
	return out
}

// ordered is the entries by Order. ts.mu must be held.
func (ts *Tabs) ordered() []*entry {
	out := make([]*entry, 0, len(ts.tabs))
	for _, e := range ts.tabs {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b *entry) int {
		if a.tab.Record.Order != b.tab.Record.Order {
			return a.tab.Record.Order - b.tab.Record.Order
		}
		if a.tab.Record.ID < b.tab.Record.ID {
			return -1
		}
		return 1
	})
	return out
}

// DetachAll lets go of every tab without stopping its program, for a server
// restart: the next server reattaches to the holders. tabs.json is saved
// first, and the Tabs is finished with afterwards.
func (ts *Tabs) DetachAll() {
	ts.mu.Lock()
	entries := ts.ordered()
	ts.mu.Unlock()
	for _, e := range entries {
		close(e.stop)
		<-e.done
		e.tab.Term.Detach()
	}
	ts.mu.Lock()
	for _, e := range ts.tabs {
		e.tab.Record.Modes = e.tab.Term.Modes() // a change watch hadn't seen yet
	}
	ts.mu.Unlock()
	ts.finish()
	ts.mu.Lock()
	ts.tabs = map[string]*entry{}
	ts.mu.Unlock()
}

// CloseAll hangs up every tab's program and waits up to 3 s for them to
// exit. Each tab is removed as its program exits, so nothing is restored
// next time: this is for quitting InOut, not for the Mac shutting down.
func (ts *Tabs) CloseAll() {
	for _, tab := range ts.List() {
		tab.Term.Close()
	}
	deadline := time.Now().Add(closeAllWait)
	for len(ts.List()) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	ts.finish()
}

// finish saves tabs.json now and stops any later saves.
func (ts *Tabs) finish() {
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return
	}
	ts.closed = true
	if ts.saveTimer != nil {
		ts.saveTimer.Stop()
		ts.saveTimer = nil
	}
	ts.mu.Unlock()
	ts.save()
}

func (ts *Tabs) isClosed() bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.closed
}

// update changes a tab's record; when change reports a change, it sends
// "changed" and saves.
func (ts *Tabs) update(id string, change func(*store.TabRecord) bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && change(&e.tab.Record)
	ts.mu.Unlock()
	if changed {
		ts.events.push(Event{EventChanged, id})
		ts.markDirty()
	}
}

// watch follows one tab's Term until stop is closed or the tab goes.
func (ts *Tabs) watch(id string, tm *term.Term, stop, done chan struct{}) {
	defer close(done)
	tick := time.NewTicker(infoEvery)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tm.Changed():
			ts.events.push(Event{EventOutput, id})
			ts.saveModes(id, tm)
		case <-tm.Exited():
			ts.remove(id)
			return
		case <-tm.Detached():
			next, ok := ts.reconnect(id, tm)
			if !ok {
				return
			}
			tm = next
		case <-tick.C:
			ts.refreshInfo(id, tm)
		}
	}
}

// saveModes saves the term's modes when they have changed; they only change
// with output, so this runs on each Changed signal.
func (ts *Tabs) saveModes(id string, tm *term.Term) {
	m := tm.Modes()
	ts.mu.Lock()
	e := ts.tabs[id]
	changed := e != nil && e.tab.Term == tm && !reflect.DeepEqual(e.tab.Record.Modes, m)
	if changed {
		e.tab.Record.Modes = m
	}
	ts.mu.Unlock()
	if changed {
		ts.markDirty()
	}
}

// refreshInfo picks up the program's name (unless the tab was renamed) and folder.
func (ts *Tabs) refreshInfo(id string, tm *term.Term) {
	_, name, cwd := tm.Info()
	ts.update(id, func(r *store.TabRecord) bool {
		changed := false
		if name != "" && !r.Renamed && r.Name != name {
			r.Name, changed = name, true
		}
		if cwd != "" && r.Cwd != cwd {
			r.Cwd, changed = cwd, true
		}
		return changed
	})
}

// remove drops a tab whose program has exited, and its exit file.
func (ts *Tabs) remove(id string) {
	ts.mu.Lock()
	_, ok := ts.tabs[id]
	delete(ts.tabs, id)
	ts.mu.Unlock()
	os.Remove(paths.HolderExit(id))
	if ok {
		ts.events.push(Event{EventRemoved, id})
		ts.markDirty()
	}
}

// reconnect brings a tab back after its holder connection dropped: to the
// same holder if it still answers, otherwise in a new one. It reports false
// when the tab is gone.
func (ts *Tabs) reconnect(id string, old *term.Term) (*term.Term, bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil {
		ts.mu.Unlock()
		return nil, false
	}
	rec := e.tab.Record
	ts.mu.Unlock()
	rec.Modes = old.Modes()
	tm, rec, err := ts.bringBack(rec)
	if err != nil {
		if !errors.Is(err, errGone) {
			log.Printf("server: tab %s lost its holder and can't be restored: %v", id, err)
		}
		ts.remove(id)
		return nil, false
	}
	ts.mu.Lock()
	if e = ts.tabs[id]; e != nil {
		// Keep anything changed meanwhile (a rename, a move); take what now runs.
		e.tab.Record.Kind, e.tab.Record.Argv, e.tab.Record.Cwd = rec.Kind, rec.Argv, rec.Cwd
		e.tab.Record.ClaudeSession, e.tab.Record.Modes = rec.ClaudeSession, rec.Modes
		e.tab.Term = tm
	}
	ts.mu.Unlock()
	if e == nil {
		tm.Close()
		return nil, false
	}
	ts.events.push(Event{EventChanged, id})
	ts.markDirty()
	return tm, true
}

// markDirty saves tabs.json saveDelay from now, folding in any other change
// made before then.
func (ts *Tabs) markDirty() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed || ts.saveTimer != nil {
		return
	}
	ts.saveTimer = time.AfterFunc(saveDelay, func() {
		ts.mu.Lock()
		ts.saveTimer = nil
		closed := ts.closed
		ts.mu.Unlock()
		if !closed {
			ts.save()
		}
	})
}

// save writes every tab's record to tabs.json.
func (ts *Tabs) save() {
	ts.saveMu.Lock()
	defer ts.saveMu.Unlock()
	ts.mu.Lock()
	var recs []store.TabRecord
	for _, e := range ts.ordered() {
		recs = append(recs, e.tab.Record)
	}
	ts.mu.Unlock()
	ts.saves.Add(1)
	if err := store.Save(paths.Tabs(), recs); err != nil {
		log.Printf("server: saving tabs: %v", err)
	}
}

func (ts *Tabs) shellArgv() []string { return []string{ts.settings.Shell, "-l"} }

// newID is a new tab id: short, so holder socket paths stay well under
// macOS's 104-byte limit.
func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// newUUID is a random (version 4) UUID, for a new Claude session.
func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// eventQueue hands events to one reader in order. An output or changed
// event already waiting for a tab is not queued again, so the queue holds
// at most two of those per tab whatever the output rate.
type eventQueue struct {
	mu      sync.Mutex
	pending []Event
	waiting map[Event]bool // output and changed events in pending
	wake    chan struct{}
	out     chan Event
}

func newEventQueue() *eventQueue {
	q := &eventQueue{waiting: map[Event]bool{}, wake: make(chan struct{}, 1), out: make(chan Event)}
	go q.run()
	return q
}

func (q *eventQueue) push(e Event) {
	q.mu.Lock()
	if e.Kind == EventOutput || e.Kind == EventChanged {
		if q.waiting[e] {
			q.mu.Unlock()
			return
		}
		q.waiting[e] = true
	}
	q.pending = append(q.pending, e)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *eventQueue) run() {
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.mu.Unlock()
			<-q.wake
			continue
		}
		e := q.pending[0]
		q.pending = q.pending[1:]
		delete(q.waiting, e)
		q.mu.Unlock()
		q.out <- e
	}
}
