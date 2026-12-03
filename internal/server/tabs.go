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
	"github.com/AaronMachin/inout/internal/projects"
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

// quickExit is how soon after a resumed Claude tab starts an exit is worth
// a log line: it usually means the session was never used, so can't resume.
const quickExit = 5 * time.Second

// Event kinds.
const (
	EventAdded   = "added"
	EventRemoved = "removed"
	EventChanged = "changed" // name, folder, order, busy or program (after a restore)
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
	// Busy is true when the pty's foreground process is not the tab's own
	// program (a shell running a command). From the periodic info refresh.
	Busy bool
	// Colour is the project's colour, "#rrggbb", once the project is known.
	Colour string
}

type entry struct {
	tab         Tab
	resumedAt   time.Time     // when a restored Claude tab was started with --resume
	hungUp      bool          // the server asked its program to stop
	projectCwd  string        // the folder Record.Project and the colour were worked out for
	projectBusy bool          // a project lookup for this tab is running
	stop        chan struct{} // closed to stop watch
	done        chan struct{} // closed when watch returns
}

// Tabs is every tab the server has.
type Tabs struct {
	settings settings.Settings

	mu        sync.Mutex
	tabs      map[string]*entry
	pending   map[string]store.TabRecord // Start's records it hasn't reached yet
	heldAside map[string]store.TabRecord // running, but their holders can't be spoken to
	closed    bool                       // after DetachAll or CloseAll began: nothing new, no timed saves
	saveTimer *time.Timer

	startMu    sync.Mutex             // held while Start brings back one record
	floatLocks map[string]*sync.Mutex // per owner, held while NewFloat finds or makes its float

	saveMu sync.Mutex   // one write of tabs.json at a time
	saves  atomic.Int64 // how many saves, for tests

	events *eventQueue

	// rootOf finds a folder's project root; projects.Root, which runs git,
	// unless a test says otherwise. Its answers are kept per folder.
	rootOf      func(dir string) (root string, answered bool)
	projMu      sync.Mutex
	roots       map[string]string
	coloursOnce sync.Once
	colours     *projects.Colours

	claudeMu   sync.Mutex
	lastClaude time.Time
}

// NewTabs makes an empty set of tabs. Start fills it from the saved records.
func NewTabs(s settings.Settings) *Tabs {
	return &Tabs{
		settings:   s,
		tabs:       map[string]*entry{},
		pending:    map[string]store.TabRecord{},
		heldAside:  map[string]store.TabRecord{},
		floatLocks: map[string]*sync.Mutex{},
		events:     newEventQueue(),
		rootOf:     projects.Root,
		roots:      map[string]string{},
	}
}

// Events delivers what happens to the tabs. An output or changed event for
// a tab that is still waiting to be read is not repeated, and a tab added
// and removed before the reader saw it is dropped altogether.
func (ts *Tabs) Events() <-chan Event { return ts.events.out }

// New starts a tab. kind is "shell" (the settings' shell, as a login
// shell), "claude" (a new Claude session) or "command" (argv; one running
// `claude --resume <session>` is saved as a Claude tab). An empty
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
		rec = asClaude(rec)
	default:
		return nil, fmt.Errorf("unknown kind of tab %q", kind)
	}
	return ts.add(rec)
}

// NewFloat returns owner's floating terminal, starting one (a shell in cwd)
// when owner has none. Asks for one owner are taken one at a time, so two
// make one float; asks for different owners don't wait for each other.
func (ts *Tabs) NewFloat(owner, cwd string) (*Tab, error) {
	lock := ts.floatLock(owner)
	lock.Lock()
	defer lock.Unlock()
	ts.mu.Lock()
	o := ts.tabs[owner]
	if o == nil || o.tab.Record.FloatOf != "" {
		ts.mu.Unlock()
		return nil, errors.New("no such tab for a floating terminal")
	}
	for _, e := range ts.tabs {
		if e.tab.Record.FloatOf == owner {
			tab := e.tab
			ts.mu.Unlock()
			return &tab, nil
		}
	}
	for _, r := range ts.pending {
		if r.FloatOf == owner {
			ts.mu.Unlock()
			return nil, errors.New("that tab's floating terminal is still being brought back")
		}
	}
	for _, r := range ts.heldAside {
		if r.FloatOf == owner {
			ts.mu.Unlock()
			return nil, errors.New("that tab's floating terminal is running but can't be reached")
		}
	}
	ts.mu.Unlock()
	tab, err := ts.add(store.TabRecord{ID: newID(), Kind: "shell", Cwd: usableDir(cwd), Argv: ts.shellArgv(), FloatOf: owner})
	if err == nil && ts.Get(owner) == nil {
		ts.Close(tab.Record.ID) // the owner closed while it started
	}
	return tab, err
}

// floatLock is the lock NewFloat holds for owner.
func (ts *Tabs) floatLock(owner string) *sync.Mutex {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	l := ts.floatLocks[owner]
	if l == nil {
		l = &sync.Mutex{}
		ts.floatLocks[owner] = l
	}
	return l
}

// add starts rec's program and lists it, named after its program unless renamed.
func (ts *Tabs) add(rec store.TabRecord) (*Tab, error) {
	if !rec.Renamed {
		rec.Name = filepath.Base(rec.Argv[0])
	}
	if ts.isClosed() {
		return nil, errStopping
	}
	tm, err := ts.launch(rec)
	if err != nil {
		return nil, err
	}
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		tm.Close() // nobody will save or show it
		return nil, errStopping
	}
	rec.Order = ts.nextOrderLocked()
	e := ts.insertLocked(rec, tm, false)
	tab := e.tab
	ts.mu.Unlock()
	ts.started(e)
	ts.markDirty()
	return &tab, nil
}

var errStopping = errors.New("the server is stopping")

// nextOrderLocked is an Order after every tab's, including those Start
// hasn't reached and those held aside. ts.mu must be held.
func (ts *Tabs) nextOrderLocked() int {
	next := 0
	for _, e := range ts.tabs {
		next = max(next, e.tab.Record.Order+1)
	}
	for _, r := range ts.pending {
		next = max(next, r.Order+1)
	}
	for _, r := range ts.heldAside {
		next = max(next, r.Order+1)
	}
	return next
}

// insertLocked lists a tab. ts.mu must be held; call started after unlocking.
func (ts *Tabs) insertLocked(rec store.TabRecord, tm *term.Term, launched bool) *entry {
	e := &entry{tab: Tab{Record: rec, Term: tm}, stop: make(chan struct{}), done: make(chan struct{})}
	if launched && rec.Kind == "claude" && slices.Contains(rec.Argv, "--resume") {
		e.resumedAt = time.Now()
	}
	ts.tabs[rec.ID] = e
	return e
}

// started watches a newly listed tab and announces it.
func (ts *Tabs) started(e *entry) {
	go ts.watch(e)
	ts.events.push(Event{EventAdded, e.tab.Record.ID})
}

// Close hangs up the tab's program, and its float's. The tab goes once the
// program exits.
func (ts *Tabs) Close(id string) {
	ts.mu.Lock()
	var terms []*term.Term
	for _, e := range ts.tabs {
		if e.tab.Record.ID == id || e.tab.Record.FloatOf == id {
			e.hungUp = true
			terms = append(terms, e.tab.Term)
		}
	}
	ts.mu.Unlock()
	for _, tm := range terms {
		tm.Close()
	}
}

// closeOrphanFloats closes the floats whose owner is neither listed nor held
// aside: the owner's program exited while no server ran, or couldn't be
// brought back.
func (ts *Tabs) closeOrphanFloats() {
	ts.mu.Lock()
	var orphans []string
	for id, e := range ts.tabs {
		owner := e.tab.Record.FloatOf
		if owner == "" || ts.tabs[owner] != nil {
			continue
		}
		if _, held := ts.heldAside[owner]; !held {
			orphans = append(orphans, id)
		}
	}
	ts.mu.Unlock()
	for _, id := range orphans {
		ts.Close(id)
	}
}

// Rename names the tab. An empty name goes back to naming it after its program.
func (ts *Tabs) Rename(id, name string) {
	ts.update(id, func(r *store.TabRecord) bool {
		r.Name, r.Renamed = name, name != ""
		return true
	})
}

// Move puts the tab at position to in List's order, counting tabs that are
// not floats (floats are never shown in a row of tabs, so never moved). The
// listed tabs swap Order values among themselves, so records Start hasn't
// reached, those held aside and floats keep their places.
func (ts *Tabs) Move(id string, to int) {
	ts.mu.Lock()
	if e := ts.tabs[id]; e == nil || e.tab.Record.FloatOf != "" {
		ts.mu.Unlock()
		return
	}
	order := slices.DeleteFunc(ts.ordered(), func(e *entry) bool { return e.tab.Record.FloatOf != "" })
	values := make([]int, len(order))
	for i, e := range order {
		values[i] = e.tab.Record.Order
	}
	from := slices.IndexFunc(order, func(e *entry) bool { return e.tab.Record.ID == id })
	moving := order[from]
	order = slices.Delete(order, from, from+1)
	to = min(max(to, 0), len(order))
	order = slices.Insert(order, to, moving)
	for i, e := range order {
		e.tab.Record.Order = values[i]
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
	slices.SortFunc(out, func(a, b *entry) int { return byOrder(a.tab.Record, b.tab.Record) })
	return out
}

func byOrder(a, b store.TabRecord) int {
	if a.Order != b.Order {
		return a.Order - b.Order
	}
	if a.ID < b.ID {
		return -1
	}
	if a.ID > b.ID {
		return 1
	}
	return 0
}

// DetachAll lets go of every tab without stopping its program, for a server
// restart: the next server reattaches to the holders. It waits for Start to
// finish the record it is on, saves tabs.json (with any records Start
// hadn't reached), and the Tabs is finished with afterwards.
func (ts *Tabs) DetachAll() {
	if !ts.beginClosing() {
		return
	}
	ts.mu.Lock()
	entries := ts.ordered()
	ts.mu.Unlock()
	for _, e := range entries {
		close(e.stop)
		ts.mu.Lock()
		tm := e.tab.Term
		ts.mu.Unlock()
		// Let go of the holder before waiting for watch: a holder that has
		// stopped reading leaves watch (asking it for Info) waiting on the
		// connection, and closing the connection ends that wait.
		tm.Detach()
		<-e.done
		ts.mu.Lock()
		if e.tab.Term != tm { // watch reconnected meanwhile
			tm = e.tab.Term
			ts.mu.Unlock()
			tm.Detach()
		} else {
			ts.mu.Unlock()
		}
		m := tm.Modes() // a change watch hadn't seen yet
		ts.mu.Lock()
		e.tab.Record.Modes = m
		ts.mu.Unlock()
	}
	ts.save()
	ts.mu.Lock()
	ts.tabs = map[string]*entry{}
	ts.mu.Unlock()
	ts.events.stop()
}

// CloseAll hangs up every tab's program and waits up to 3 s for them to
// exit. Each tab is removed as its program exits, so nothing is restored
// next time: this is for quitting InOut, not for the Mac shutting down.
// Records Start hadn't reached and those held aside are still saved.
func (ts *Tabs) CloseAll() {
	if !ts.beginClosing() {
		return
	}
	for _, tab := range ts.List() {
		ts.Close(tab.Record.ID)
	}
	deadline := time.Now().Add(closeAllWait)
	for len(ts.List()) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	ts.save()
	ts.events.stop()
}

// beginClosing marks the Tabs closed (no new tabs, no timed saves), then
// waits for Start to finish the record it is on. It reports false if the
// Tabs was already closed.
func (ts *Tabs) beginClosing() bool {
	ts.mu.Lock()
	if ts.closed {
		ts.mu.Unlock()
		return false
	}
	ts.closed = true
	if ts.saveTimer != nil {
		ts.saveTimer.Stop()
		ts.saveTimer = nil
	}
	ts.mu.Unlock()
	ts.startMu.Lock()
	ts.startMu.Unlock()
	return true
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
func (ts *Tabs) watch(e *entry) {
	defer close(e.done)
	id, tm := e.tab.Record.ID, e.tab.Term
	go ts.refreshProject(id) // git can be slow; never on this goroutine
	tick := time.NewTicker(infoEvery)
	defer tick.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-tm.Changed():
			ts.events.push(Event{EventOutput, id})
			ts.saveModes(id, tm)
		case <-tm.Exited():
			ts.exited(id)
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

// refreshInfo picks up the program's name (unless the tab was renamed) and
// folder, and whether something other than the tab's program has the pty.
func (ts *Tabs) refreshInfo(id string, tm *term.Term) {
	pid, name, cwd := tm.Info()
	busy := pid != 0 && pid != tm.ProgramPID()
	ts.mu.Lock()
	e := ts.tabs[id]
	busyChanged := e != nil && e.tab.Term == tm && e.tab.Busy != busy
	if busyChanged {
		e.tab.Busy = busy
	}
	ts.mu.Unlock()
	if busyChanged {
		ts.events.push(Event{EventChanged, id})
	}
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
	go ts.refreshProject(id)
}

// refreshProject works out the tab's project and its colour when the tab's
// folder isn't the one they were last worked out for. Running git is slow, so
// callers run this on its own goroutine, never the tab's watch; one lookup per
// tab runs at a time, and the answer is kept per folder.
func (ts *Tabs) refreshProject(id string) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e == nil || e.projectBusy || e.tab.Record.Cwd == "" || e.projectCwd == e.tab.Record.Cwd {
		ts.mu.Unlock()
		return
	}
	e.projectBusy = true
	cwd := e.tab.Record.Cwd
	ts.mu.Unlock()
	defer func() {
		ts.mu.Lock()
		e.projectBusy = false
		ts.mu.Unlock()
	}()
	ts.resolveProject(id, cwd)
}

// resolveProject sets the tab's project for cwd. Outside git a folder is not
// a project: the tab is named for the folder, takes no colour (the app draws
// it muted) and nothing is saved in projects.json.
func (ts *Tabs) resolveProject(id, cwd string) {
	root, answered := ts.projectRoot(cwd)
	ts.mu.Lock()
	e := ts.tabs[id]
	// A lookup that finishes after the tab went, or the server began
	// stopping, takes no colour and writes nothing: projects.json has one
	// writer, and a new server may already be running.
	if e == nil || ts.closed {
		ts.mu.Unlock()
		return
	}
	project, colour := cwd, ""
	if root != "" {
		ts.coloursOnce.Do(func() { ts.colours = projects.Load(paths.Projects()) })
		project, colour = root, ts.colours.For(root)
	}
	changed := e.tab.Record.Project != project || e.tab.Colour != colour
	e.tab.Record.Project, e.tab.Colour = project, colour
	if answered {
		e.projectCwd = cwd // otherwise it is asked again at the next refresh
	}
	ts.mu.Unlock()
	if changed {
		ts.events.push(Event{EventChanged, id})
		ts.markDirty()
	}
}

// projectRoot is the project root of dir. Real answers are kept per folder,
// so git runs once for each; a lookup git couldn't answer is not kept.
func (ts *Tabs) projectRoot(dir string) (string, bool) {
	ts.projMu.Lock()
	root, ok := ts.roots[dir]
	ts.projMu.Unlock()
	if ok {
		return root, true
	}
	root, answered := ts.rootOf(dir)
	if answered {
		ts.projMu.Lock()
		ts.roots[dir] = root
		ts.projMu.Unlock()
	}
	return root, answered
}

// exited drops a tab whose program has exited, with its exit file and log.
func (ts *Tabs) exited(id string) { ts.drop(id, false) }

// drop unlists a tab and deletes its exit file, and its log unless keepLog
// (a program that failed to start: the log says why, and the next Start
// prunes it).
func (ts *Tabs) drop(id string, keepLog bool) {
	ts.mu.Lock()
	e := ts.tabs[id]
	delete(ts.tabs, id)
	delete(ts.floatLocks, id) // a NewFloat still holding it finds the owner gone
	ts.mu.Unlock()
	go ts.Close(id) // its float, if it has one; Close writes to the holder, so never on watch
	os.Remove(paths.HolderExit(id))
	if !keepLog {
		os.Remove(paths.HolderLog(id))
	}
	if e == nil {
		return
	}
	if !e.hungUp && !e.resumedAt.IsZero() && time.Since(e.resumedAt) < quickExit {
		log.Printf("server: claude --resume %s exited straight away; the session may never have been used", e.tab.Record.ClaudeSession)
	}
	ts.events.push(Event{EventRemoved, id})
	ts.markDirty()
}

// holdAside unlists a tab whose holder runs but can't be spoken to. Its
// record stays in tabs.json for the next Start to try again.
func (ts *Tabs) holdAside(id string, why error) {
	ts.mu.Lock()
	e := ts.tabs[id]
	if e != nil {
		delete(ts.tabs, id)
		ts.heldAside[id] = e.tab.Record
	}
	ts.mu.Unlock()
	if e != nil {
		log.Printf("server: tab %s is held aside and will be tried again next start: %v", id, why)
		ts.events.push(Event{EventRemoved, id})
		ts.markDirty()
	}
}

// reconnect brings a tab back after its holder connection dropped: to the
// same holder if it still answers, otherwise in a new one. It reports false
// when the tab is no longer listed.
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
	tm, rec, launched, err := ts.bringBack(rec)
	switch {
	case errors.Is(err, errUnreachable):
		ts.holdAside(id, err)
		return nil, false
	case err == errGone: // its program exited while the connection was down
		ts.exited(id)
		return nil, false
	case err != nil:
		log.Printf("server: tab %s lost its holder and can't be restored: %v", id, err)
		ts.drop(id, true)
		return nil, false
	}
	ts.mu.Lock()
	if e = ts.tabs[id]; e != nil {
		// Keep anything changed meanwhile (a rename, a move); take what now runs.
		e.tab.Record.Kind, e.tab.Record.Argv, e.tab.Record.Cwd = rec.Kind, rec.Argv, rec.Cwd
		e.tab.Record.ClaudeSession, e.tab.Record.Modes = rec.ClaudeSession, rec.Modes
		e.tab.Term = tm
		if launched && rec.Kind == "claude" && slices.Contains(rec.Argv, "--resume") {
			e.resumedAt = time.Now()
		}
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

// save writes tabs.json: the listed tabs, the records Start hasn't reached,
// and those held aside.
func (ts *Tabs) save() {
	ts.saveMu.Lock()
	defer ts.saveMu.Unlock()
	ts.mu.Lock()
	var recs []store.TabRecord
	for _, e := range ts.tabs {
		recs = append(recs, e.tab.Record)
	}
	for _, r := range ts.pending {
		recs = append(recs, r)
	}
	for _, r := range ts.heldAside {
		recs = append(recs, r)
	}
	ts.mu.Unlock()
	slices.SortFunc(recs, byOrder)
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

// eventQueue hands events to one reader in order, holding only a bounded
// number: an output or changed event already waiting for a tab is not
// queued again, and a "removed" for a tab whose "added" is still waiting
// drops both (and anything else waiting for that tab). So what waits is at
// most an "added" per listed tab, a "removed" per tab the reader has seen,
// and one output and one changed per either.
type eventQueue struct {
	mu      sync.Mutex
	pending []Event
	waiting map[Event]bool // output and changed events in pending
	wake    chan struct{}
	out     chan Event
	done    chan struct{}
	stopped bool
}

func newEventQueue() *eventQueue {
	q := idleEventQueue()
	go q.run()
	return q
}

// idleEventQueue is an eventQueue that isn't delivering yet.
func idleEventQueue() *eventQueue {
	return &eventQueue{
		waiting: map[Event]bool{},
		wake:    make(chan struct{}, 1),
		out:     make(chan Event),
		done:    make(chan struct{}),
	}
}

func (q *eventQueue) push(e Event) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	switch e.Kind {
	case EventOutput, EventChanged:
		if q.waiting[e] {
			q.mu.Unlock()
			return
		}
		q.waiting[e] = true
	case EventRemoved:
		if slices.Contains(q.pending, Event{EventAdded, e.Tab}) {
			q.pending = slices.DeleteFunc(q.pending, func(p Event) bool {
				if p.Tab == e.Tab {
					delete(q.waiting, p)
					return true
				}
				return false
			})
			q.mu.Unlock()
			return
		}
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
			select {
			case <-q.wake:
				continue
			case <-q.done:
				return
			}
		}
		e := q.pending[0]
		q.pending = q.pending[1:]
		delete(q.waiting, e)
		q.mu.Unlock()
		select {
		case q.out <- e:
		case <-q.done:
			return
		}
	}
}

// stop ends delivery; later events are dropped.
func (q *eventQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.stopped {
		q.stopped = true
		q.pending = nil
		close(q.done)
	}
}
