package server

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/term"
)

// claudeGap is how far apart restored Claude tabs start, so a restore of
// many doesn't start them all at once.
const claudeGap = 1500 * time.Millisecond

// errGone means the tab's program has exited: there is nothing to bring back.
// Returned bare, it means the holder's exit file was found; launch wraps it
// when a program it just started exited at once.
var errGone = errors.New("the program has exited")

// errUnreachable means the tab's holder is running but this server can't
// talk to it (a protocol version it doesn't know, or no Hello in time).
// The program is still running, so the tab must not be restored over it.
var errUnreachable = errors.New("the holder is running but can't be spoken to")

// Start brings back the saved tabs when the server starts, in Order. A tab
// whose holder answers is reattached (its program kept running); one whose
// holder left an exit file is dropped; one whose holder runs but can't be
// spoken to is held aside (kept in tabs.json, tried again next Start); any
// other is restored with a new program. Restored Claude tabs start 1.5 s
// apart, so Start can take a while. Until Start reaches a record it is still
// saved as it was, and Start stops once DetachAll or CloseAll is called.
func Start(t *Tabs, records []store.TabRecord) { t.restore(prepareStart(t, records)) }

// prepareStart is the quick part of Start: it takes every record into
// pending, so a save (DetachAll's included) keeps them all from here on,
// and prunes the holder files of tabs no record names. It returns the
// records in Order, for restore to bring back.
func prepareStart(t *Tabs, records []store.TabRecord) []store.TabRecord {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b store.TabRecord) int { return a.Order - b.Order })
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	keep := map[string]bool{}
	for _, rec := range records {
		t.pending[rec.ID] = rec
		keep[rec.ID] = true
	}
	for id := range t.tabs {
		keep[id] = true
	}
	for id := range t.heldAside {
		keep[id] = true
	}
	t.mu.Unlock()
	pruneHolderFiles(keep)
	return records
}

// restore is the slow part of Start: it brings back the records
// prepareStart took, one at a time, stopping once the Tabs is finished with.
func (ts *Tabs) restore(records []store.TabRecord) {
	for _, rec := range records {
		if !ts.startOne(rec) {
			return
		}
	}
	ts.closeOrphanFloats()
	ts.markDirty()
}

// startOne brings back one of Start's records. It reports false once the
// Tabs is finished with.
func (ts *Tabs) startOne(saved store.TabRecord) bool {
	ts.startMu.Lock()
	defer ts.startMu.Unlock()
	if ts.isClosed() {
		return false
	}
	tm, rec, launched, err := ts.bringBack(saved)
	ts.mu.Lock()
	switch {
	case errors.Is(err, errUnreachable):
		delete(ts.pending, rec.ID)
		ts.heldAside[rec.ID] = saved
		ts.mu.Unlock()
		log.Printf("server: tab %s is held aside and will be tried again next start: %v", rec.ID, err)
		return true
	case err != nil:
		delete(ts.pending, rec.ID)
		ts.mu.Unlock()
		if err != errGone { // a bare errGone is a program that exited with no server; nothing to say
			log.Printf("server: tab %s can't be brought back, dropping it: %v", rec.ID, err)
		}
		return true
	case ts.closed:
		// DetachAll or CloseAll came while this one was starting: leave its
		// program running and save the record of what now runs, for the next server.
		ts.pending[rec.ID] = rec
		ts.mu.Unlock()
		tm.Detach()
		return false
	}
	delete(ts.pending, rec.ID)
	e := ts.insertLocked(rec, tm, launched)
	ts.mu.Unlock()
	ts.started(e)
	return true
}

// bringBack reconnects to rec's holder, or, when it has gone without an exit
// file, restores the tab in a new one. It returns errGone when the program
// exited (having deleted the exit file) and errUnreachable when the holder
// runs but can't be spoken to. The record returned is what now runs, and
// launched says whether its program was just started.
func (ts *Tabs) bringBack(rec store.TabRecord) (tm *term.Term, now store.TabRecord, launched bool, err error) {
	socket := paths.HolderSocket(rec.ID)
	c, err := holder.Dial(socket)
	if err == nil {
		return term.Attach(c, defaultCols, defaultRows, ts.settings.Scrollback, rec.Modes), rec, false, nil
	}
	if answers(socket) {
		return nil, rec, false, fmt.Errorf("%w: %v", errUnreachable, err)
	}
	exit := paths.HolderExit(rec.ID)
	if _, err := os.Stat(exit); err == nil {
		os.Remove(exit)
		return nil, rec, false, errGone
	}
	rec = ts.restored(rec)
	if rec.Kind == "claude" {
		ts.waitClaudeTurn()
	}
	tm, err = ts.launch(rec)
	return tm, rec, err == nil, err
}

// restored is rec as it comes back after its program was lost: Claude tabs
// resume their session, every other tab is a shell, and a folder that no
// longer exists becomes $HOME.
func (ts *Tabs) restored(rec store.TabRecord) store.TabRecord {
	rec.Cwd = usableDir(rec.Cwd)
	rec.Modes = store.Modes{}
	rec = asClaude(rec)
	switch {
	case rec.Kind == "claude" && rec.ClaudeSession != "":
		rec.Argv = []string{"claude", "--resume", rec.ClaudeSession}
	case rec.Kind == "claude":
		rec.ClaudeSession = newUUID()
		rec.Argv = []string{"claude", "--session-id", rec.ClaudeSession}
	default:
		rec.Kind = "shell"
		rec.Argv = ts.shellArgv()
	}
	return rec
}

// asClaude is rec as a Claude tab when it's a command tab running
// `claude --resume <session>`, so it's saved and brought back as that
// session rather than as a shell. Anything after the session (a first
// prompt) isn't sent again when it's brought back.
func asClaude(rec store.TabRecord) store.TabRecord {
	if rec.Kind == "command" && len(rec.Argv) >= 3 && filepath.Base(rec.Argv[0]) == "claude" &&
		rec.Argv[1] == "--resume" && rec.Argv[2] != "" {
		rec.Kind = "claude"
		rec.ClaudeSession = rec.Argv[2]
	}
	return rec
}

// waitClaudeTurn blocks until claudeGap has passed since the last restored
// Claude tab started.
func (ts *Tabs) waitClaudeTurn() {
	ts.claudeMu.Lock()
	defer ts.claudeMu.Unlock()
	if wait := claudeGap - time.Since(ts.lastClaude); wait > 0 {
		time.Sleep(wait)
	}
	ts.lastClaude = time.Now()
}

// launch starts rec's program in a new holder and attaches to it.
func (ts *Tabs) launch(rec store.TabRecord) (*term.Term, error) {
	pid, err := spawnHolder(rec.ID, rec.Argv, rec.Cwd, defaultCols, defaultRows)
	if err == nil {
		var c *holder.Conn
		if c, err = dialNew(paths.HolderSocket(rec.ID)); err == nil {
			return term.Attach(c, defaultCols, defaultRows, ts.settings.Scrollback, store.Modes{}), nil
		}
	}
	// The holder writes its exit file before it stops answering, so a
	// program that exited at once (or couldn't be run) has left one. Its
	// log stays until the next Start, so the reason can be read.
	exit := paths.HolderExit(rec.ID)
	if _, serr := os.Stat(exit); serr == nil {
		os.Remove(exit)
		return nil, fmt.Errorf("%s exited straight away (see %s): %w", rec.Argv[0], paths.HolderLog(rec.ID), errGone)
	}
	if pid != 0 {
		// It started but can't be spoken to (no Hello in time): stop it, as
		// no record will point to it.
		syscall.Kill(-pid, syscall.SIGKILL)
		err = fmt.Errorf("%w (see %s)", err, paths.HolderLog(rec.ID))
	}
	return nil, err
}

// dialNew connects to a holder that has just made its socket. The socket
// file appears a moment before the holder listens on it, so a refused
// connection is tried again for up to a second.
func dialNew(socket string) (*holder.Conn, error) {
	deadline := time.Now().Add(time.Second)
	for {
		c, err := holder.Dial(socket)
		if err == nil || !errors.Is(err, syscall.ECONNREFUSED) || time.Now().After(deadline) {
			return c, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pruneHolderFiles deletes holder logs and exit files of tabs not in keep.
// Sockets are left alone: one that answers belongs to a running program.
func pruneHolderFiles(keep map[string]bool) {
	dir := filepath.Dir(paths.HolderLog("x"))
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, f := range files {
		name := f.Name()
		for _, ext := range []string{".log", ".exit"} {
			if id, ok := strings.CutSuffix(name, ext); ok && !keep[id] {
				os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

// usableDir is dir if it is a folder that exists, otherwise $HOME.
func usableDir(dir string) string {
	if dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return "/"
}
