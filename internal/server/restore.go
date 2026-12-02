package server

import (
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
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
var errGone = errors.New("the program has exited")

// Start brings back the saved tabs when the server starts, in Order. A tab
// whose holder answers is reattached (its program kept running); one whose
// holder left an exit file is dropped; any other is restored with a new
// program. Restored Claude tabs start 1.5 s apart, so Start can take a while.
func Start(t *Tabs, records []store.TabRecord) {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b store.TabRecord) int { return a.Order - b.Order })
	for _, rec := range records {
		tm, rec, err := t.bringBack(rec)
		if err != nil {
			if !errors.Is(err, errGone) {
				log.Printf("server: tab %s can't be brought back, dropping it: %v", rec.ID, err)
			}
			continue
		}
		t.add(rec, tm)
	}
	t.markDirty()
}

// bringBack reconnects to rec's holder, or, when it has gone without an exit
// file, restores the tab in a new one. It returns errGone when the program
// exited, having deleted the exit file. The record returned is what now runs.
func (ts *Tabs) bringBack(rec store.TabRecord) (*term.Term, store.TabRecord, error) {
	if c, err := holder.Dial(paths.HolderSocket(rec.ID)); err == nil {
		return term.Attach(c, defaultCols, defaultRows, ts.settings.Scrollback, rec.Modes), rec, nil
	}
	exit := paths.HolderExit(rec.ID)
	if _, err := os.Stat(exit); err == nil {
		os.Remove(exit)
		return nil, rec, errGone
	}
	rec = ts.restored(rec)
	if rec.Kind == "claude" {
		ts.waitClaudeTurn()
	}
	tm, err := ts.launch(rec)
	return tm, rec, err
}

// restored is rec as it comes back after its program was lost: Claude tabs
// resume their session, every other tab is a shell, and a folder that no
// longer exists becomes $HOME.
func (ts *Tabs) restored(rec store.TabRecord) store.TabRecord {
	rec.Cwd = usableDir(rec.Cwd)
	rec.Modes = store.Modes{}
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
	err := SpawnHolder(rec.ID, rec.Argv, rec.Cwd, defaultCols, defaultRows)
	if err == nil {
		c, derr := holder.Dial(paths.HolderSocket(rec.ID))
		if derr == nil {
			return term.Attach(c, defaultCols, defaultRows, ts.settings.Scrollback, store.Modes{}), nil
		}
		err = derr
	}
	// The holder writes its exit file before it stops answering, so a
	// program that exited at once has left one.
	exit := paths.HolderExit(rec.ID)
	if _, serr := os.Stat(exit); serr == nil {
		os.Remove(exit)
		return nil, fmt.Errorf("%s exited straight away (see %s): %w", rec.Argv[0], paths.HolderLog(rec.ID), errGone)
	}
	return nil, err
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
