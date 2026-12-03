package server

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/projects"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
)

// TestMain builds inout once and points SpawnHolder at it.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "iobin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bin := filepath.Join(dir, "inout")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/AaronMachin/inout/cmd/inout").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		os.Exit(1)
	}
	os.Setenv("INOUT_BIN", bin)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// setup gives the test its own short state and config folders (holder
// socket paths must stay under macOS's 104 bytes) and returns the folder.
func setup(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_CONFIG_DIR", dir)
	return dir
}

// newTabs makes a Tabs whose programs are hung up when the test ends.
func newTabs(t *testing.T) *Tabs {
	t.Helper()
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	t.Cleanup(ts.CloseAll)
	return ts
}

func eventually(t *testing.T, within time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", within, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitEvent reads events until one of kind for tab arrives.
func waitEvent(t *testing.T, ts *Tabs, kind, tab string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e := <-ts.Events():
			if e.Kind == kind && e.Tab == tab {
				return
			}
		case <-timeout:
			t.Fatalf("no %q event for %s", kind, tab)
		}
	}
}

func saved(t *testing.T) []store.TabRecord {
	t.Helper()
	recs, err := store.LoadTabs(paths.Tabs())
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// savedSoon checks tabs.json matches within the 1 s save window.
func savedSoon(t *testing.T, what string, ok func([]store.TabRecord) bool) {
	t.Helper()
	eventually(t, time.Second, what, func() bool { return ok(saved(t)) })
}

func ids(tabs []*Tab) []string {
	var out []string
	for _, tab := range tabs {
		out = append(out, tab.Record.ID)
	}
	return out
}

func screenHas(tab *Tab, s string) bool {
	lines, _, _ := tab.Term.Screen()
	return strings.Contains(strings.Join(lines, "\n"), s)
}

func TestNewRenameMoveClose(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var made []*Tab
	for range 3 {
		tab, err := ts.New("command", "", "", []string{"sleep", "60"})
		if err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ts, "added", tab.Record.ID)
		made = append(made, tab)
	}
	a, b, c := made[0].Record.ID, made[1].Record.ID, made[2].Record.ID
	savedSoon(t, "three saved tabs", func(r []store.TabRecord) bool { return len(r) == 3 })
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{a, b, c}) {
		t.Fatalf("list order %v", got)
	}
	if tab := ts.Get(a); tab.Record.Name != "sleep" || tab.Record.Renamed || tab.Record.Kind != "command" {
		t.Fatalf("new record %+v", tab.Record)
	}

	ts.Rename(b, "build")
	waitEvent(t, ts, "changed", b)
	savedSoon(t, "the rename", func(r []store.TabRecord) bool {
		for _, rec := range r {
			if rec.ID == b {
				return rec.Name == "build" && rec.Renamed
			}
		}
		return false
	})

	ts.Move(c, 0)
	waitEvent(t, ts, "changed", c)
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{c, a, b}) {
		t.Fatalf("after move %v", got)
	}
	savedSoon(t, "the move", func(r []store.TabRecord) bool {
		order := map[string]int{}
		for _, rec := range r {
			order[rec.ID] = rec.Order
		}
		return order[c] < order[a] && order[a] < order[b]
	})

	ts.Close(a)
	waitEvent(t, ts, "removed", a)
	if ts.Get(a) != nil {
		t.Fatal("closed tab still listed")
	}
	savedSoon(t, "the close", func(r []store.TabRecord) bool { return len(r) == 2 })
}

func TestSavesOncePerBurst(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", "", "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	savedSoon(t, "the new tab", func(r []store.TabRecord) bool { return len(r) == 1 })
	for i := range 20 {
		ts.Rename(tab.Record.ID, "n"+strconv.Itoa(i))
	}
	savedSoon(t, "the last rename", func(r []store.TabRecord) bool { return r[0].Name == "n19" })
	if ts.saves.Load() > 3 { // one for New, one for the burst, and slack for a burst split by the timer
		t.Fatalf("%d saves for a burst of renames", ts.saves.Load())
	}
}

func TestNewKinds(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)

	sh, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sh.Record.Argv, []string{"/bin/sh", "-l"}) {
		t.Fatalf("shell argv %v", sh.Record.Argv)
	}

	cl, err := ts.New("claude", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Record.ClaudeSession) != 36 ||
		!reflect.DeepEqual(cl.Record.Argv, []string{"claude", "--session-id", cl.Record.ClaudeSession}) {
		t.Fatalf("claude record %+v", cl.Record)
	}
	args := claudeArgs(t, dir, cl.Record.ID)
	if args[0] != "--session-id "+cl.Record.ClaudeSession {
		t.Fatalf("claude ran with %q", args[0])
	}

	resumed, err := ts.New("command", dir, "", []string{"claude", "--resume", "sess-9", "resume"})
	if err != nil {
		t.Fatal(err)
	}
	if r := resumed.Record; r.Kind != "claude" || r.ClaudeSession != "sess-9" ||
		!reflect.DeepEqual(r.Argv, []string{"claude", "--resume", "sess-9", "resume"}) {
		t.Fatalf("resumed record %+v", r)
	}

	named, err := ts.New("command", dir, "logs", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if named.Record.Name != "logs" || !named.Record.Renamed {
		t.Fatalf("named record %+v", named.Record)
	}
}

func TestProgramExitRemovesTabAndExitFile(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", "", "", []string{"sh", "-c", "sleep 0.5; exit 3"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	waitEvent(t, ts, "removed", id)
	if ts.Get(id) != nil {
		t.Fatal("tab still listed")
	}
	if _, err := os.Stat(paths.HolderExit(id)); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	if _, err := os.Stat(paths.HolderLog(id)); !os.IsNotExist(err) {
		t.Fatalf("holder log still there: %v", err)
	}
	savedSoon(t, "no tabs", func(r []store.TabRecord) bool { return len(r) == 0 })
}

func TestModesSaved(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	// Turn on the alternate screen and SGR mouse once a file appears.
	script := `while [ ! -e go ]; do sleep 0.05; done; printf '\033[?1049h\033[?1006h'; exec sleep 60`
	tab, err := ts.New("command", dir, "", []string{"sh", "-c", script})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "modes on the term", func() bool { return tab.Term.Modes().AltScreen })
	savedSoon(t, "the modes", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Modes.AltScreen && reflect.DeepEqual(r[0].Modes.Mouse, []int{1006})
	})
}

// holderPID finds the holder process for tab id.
func holderPID(t *testing.T, id string) int {
	t.Helper()
	out, err := exec.Command("pgrep", "-f", "hold --id "+id+" ").Output()
	if err != nil {
		t.Fatalf("pgrep: %v", err)
	}
	pid, err := strconv.Atoi(strings.Fields(string(out))[0])
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func TestKilledHolderIsRestored(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	oldTerm := tab.Term
	oldPID, _, _ := oldTerm.Info()
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the tab to come back", func() bool {
		got := ts.Get(id)
		return got != nil && got.Term != oldTerm
	})
	got := ts.Get(id)
	if got.Record.Kind != "shell" || !reflect.DeepEqual(got.Record.Argv, []string{"/bin/sh", "-l"}) {
		t.Fatalf("restored record %+v", got.Record)
	}
	eventually(t, 5*time.Second, "a new program", func() bool {
		pid, name, _ := got.Term.Info()
		return pid != 0 && pid != oldPID && name == "sh"
	})
	savedSoon(t, "the restored shell", func(r []store.TabRecord) bool {
		return len(r) == 1 && r[0].Kind == "shell"
	})
}

func TestDetachedWhileHolderAnswersReattaches(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	pid, _, _ := tab.Term.Info()
	// A second connection takes the holder over, so the server's drops
	// while the holder carries on: the same thing the server sees when a
	// holder drops it for reading too slowly.
	nc, err := net.Dial("unix", paths.HolderSocket(id))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	eventually(t, 5*time.Second, "the tab to reattach", func() bool {
		got := ts.Get(id)
		return got != nil && got.Term != tab.Term
	})
	got := ts.Get(id)
	if got.Record.Kind != "command" || !reflect.DeepEqual(got.Record.Argv, []string{"sleep", "60"}) {
		t.Fatalf("record changed to %+v: it was restored, not reattached", got.Record)
	}
	if p, _, _ := got.Term.Info(); p != pid {
		t.Fatalf("pid %d, was %d", p, pid)
	}
}

func TestEventQueueDropsTabsTheReaderNeverSaw(t *testing.T) {
	q := idleEventQueue() // nothing delivered, so the test sees all that waits
	for i := range 1000 {
		id := strconv.Itoa(i)
		q.push(Event{EventAdded, id})
		q.push(Event{EventOutput, id})
		q.push(Event{EventChanged, id})
		q.push(Event{EventRemoved, id})
	}
	q.push(Event{EventAdded, "kept"})
	q.push(Event{EventOutput, "kept"})
	q.push(Event{EventOutput, "kept"})
	q.mu.Lock()
	got := slices.Clone(q.pending)
	q.mu.Unlock()
	want := []Event{{EventAdded, "kept"}, {EventOutput, "kept"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pending %v", got)
	}
}

// logBuffer collects what the package logs, safely across goroutines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestFailedRestoreKeepsItsLog(t *testing.T) {
	dir := setup(t)
	logs := &logBuffer{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	// The tab comes back as a shell after its holder dies, and this shell can't be run.
	ts := NewTabs(settings.Settings{Shell: filepath.Join(dir, "no-such-shell"), Scrollback: 1000})
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	if err := syscall.Kill(holderPID(t, id), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ts, "removed", id)
	logPath := paths.HolderLog(id)
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("the holder log of the failed restore is gone: %v", err)
	}
	if !strings.Contains(string(b), "no-such-shell") {
		t.Fatalf("holder log doesn't say why: %q", b)
	}
	if !strings.Contains(logs.String(), "(see "+logPath+")") {
		t.Fatalf("server log doesn't point to the holder log: %q", logs.String())
	}
	if _, err := os.Stat(paths.HolderExit(id)); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	savedSoon(t, "the tab dropped", func(r []store.TabRecord) bool { return len(r) == 0 })
}

// repoIn makes an empty git repository under dir and returns its path.
func repoIn(t *testing.T, name string) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(repo, name)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return repo
}

func TestTabsGetProjectAndColour(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	one, two := repoIn(t, "one"), repoIn(t, "two")
	a, err := ts.New("shell", filepath.Join(one), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ts.New("shell", two, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, 5*time.Second, "both tabs to get a project and a colour", func() bool {
		ta, tb := ts.Get(a.Record.ID), ts.Get(b.Record.ID)
		return ta.Colour != "" && tb.Colour != ""
	})
	ta, tb := ts.Get(a.Record.ID), ts.Get(b.Record.ID)
	if ta.Record.Project != one || tb.Record.Project != two {
		t.Errorf("projects %q and %q, want %q and %q", ta.Record.Project, tb.Record.Project, one, two)
	}
	if ta.Colour == tb.Colour {
		t.Errorf("both projects are %s", ta.Colour)
	}
	msg := tabsMessage(ts.List())
	for _, info := range msg.Tabs {
		tab := ts.Get(info.ID)
		if info.Project != tab.Record.Project || info.Colour != tab.Colour {
			t.Errorf("tabs message has %q %q for %s, want %q %q", info.Project, info.Colour, info.ID, tab.Record.Project, tab.Colour)
		}
	}
	savedSoon(t, "the project in tabs.json", func(recs []store.TabRecord) bool {
		got := map[string]string{}
		for _, r := range recs {
			got[r.ID] = r.Project
		}
		return got[a.Record.ID] == one && got[b.Record.ID] == two
	})
	cols := projects.Load(paths.Projects())
	if cols.For(one) != ta.Colour || cols.For(two) != tb.Colour {
		t.Errorf("projects.json doesn't hold the colours the tabs have")
	}
}

func TestTabsProjectFollowsFolderAndColourStays(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	one, two := repoIn(t, "one"), repoIn(t, "two")
	tab, err := ts.New("shell", one, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a colour", func() bool { return ts.Get(id).Colour != "" })
	first := ts.Get(id).Colour
	// Called straight in, so the info refresh putting the real folder back can't get in the way.
	ts.resolveProject(id, two)
	got := ts.Get(id)
	if got.Record.Project != two || got.Colour == first {
		t.Errorf("after cd: project %q colour %q (was %q), want project %q and a new colour", got.Record.Project, got.Colour, first, two)
	}
	ts.resolveProject(id, one)
	if got := ts.Get(id); got.Colour != first {
		t.Errorf("back in the first project its colour is %q, want %q again", got.Colour, first)
	}
}

func resolved(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTabsProjectLookupRunsOncePerFolder(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var runs atomic.Int64
	ts.rootOf = func(dir string) (string, bool) { runs.Add(1); return "", true }
	dir := resolved(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a project", func() bool { return ts.Get(id).Record.Project != "" })
	for range 5 {
		ts.refreshProject(id)
	}
	if n := runs.Load(); n != 1 {
		t.Errorf("looked up the project %d times for one folder, want 1", n)
	}
}

func TestTabsOutsideGitIsNotAProject(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	dir := resolved(t)
	tab, err := ts.New("shell", dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "a project", func() bool { return ts.Get(id).Record.Project != "" })
	for _, d := range []string{resolved(t), resolved(t), resolved(t)} {
		ts.resolveProject(id, d)
		got := ts.Get(id)
		if got.Colour != "" || got.Record.Project != d {
			t.Errorf("in %s: project %q colour %q, want the folder itself and no colour", d, got.Record.Project, got.Colour)
		}
	}
	time.Sleep(2 * saveDelay)
	if _, err := os.Stat(paths.Projects()); !os.IsNotExist(err) {
		t.Errorf("projects.json written for folders outside git (stat err %v)", err)
	}
	repo := repoIn(t, "r")
	ts.resolveProject(id, repo)
	if got := ts.Get(id).Colour; got != theme.ProjectColours[0] {
		t.Errorf("the first repository got %q, want the first colour, as no plain folder used one", got)
	}
}

func TestSlowProjectLookupHoldsUpNeitherOutputNorDetach(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	release := make(chan struct{})
	ts.rootOf = func(dir string) (string, bool) { <-release; return "", true }
	t.Cleanup(ts.CloseAll)
	t.Cleanup(func() { close(release) }) // runs first, so a stuck lookup can't hold CloseAll
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	tab.Term.Paste("echo hello\n")
	waitEvent(t, ts, EventOutput, id)
	done := make(chan struct{})
	go func() { ts.DetachAll(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("DetachAll waited on a project lookup")
	}
}

func TestLookupFinishingAfterDetachWritesNothing(t *testing.T) {
	dir := setup(t)
	// DetachAll leaves the holder running, so CloseAll can't stop it.
	t.Cleanup(func() { killHolders(dir) })
	ts := NewTabs(settings.Settings{Shell: "/bin/sh", Scrollback: 1000})
	repo := repoIn(t, "late")
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	ts.rootOf = func(dir string) (string, bool) {
		once.Do(func() { close(started) })
		<-release
		return repo, true
	}
	t.Cleanup(ts.CloseAll)
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	ts.DetachAll()
	late := make(chan struct{})
	go func() { ts.resolveProject(tab.Record.ID, tab.Record.Cwd); close(late) }()
	close(release)
	<-late
	time.Sleep(2 * saveDelay)
	if _, err := os.Stat(paths.Projects()); !os.IsNotExist(err) {
		t.Errorf("projects.json written after DetachAll (stat err %v)", err)
	}
	if ts.colours != nil && ts.colours.For("/probe") != theme.ProjectColours[0] {
		t.Errorf("the late lookup used up a colour")
	}
}

func TestLookupGitCouldNotAnswerIsAskedAgain(t *testing.T) {
	setup(t)
	ts := newTabs(t)
	var calls atomic.Int64
	repo := repoIn(t, "slow")
	ts.rootOf = func(dir string) (string, bool) {
		if calls.Add(1) == 1 {
			return "", false // timed out
		}
		return repo, true
	}
	tab, err := ts.New("shell", resolved(t), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 10*time.Second, "the tab to get the repo's project after the retry", func() bool {
		return ts.Get(id).Record.Project == repo && ts.Get(id).Colour != ""
	})
}

// floatsOf is the listed tabs that are floats.
func floatsOf(ts *Tabs) []*Tab {
	var out []*Tab
	for _, tab := range ts.List() {
		if tab.Record.FloatOf != "" {
			out = append(out, tab)
		}
	}
	return out
}

func TestNewFloatIsOnePerOwner(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := ts.NewFloat(owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.Record.FloatOf != owner.Record.ID || f.Record.Kind != "shell" || f.Record.Cwd != dir {
		t.Fatalf("float %+v", f.Record)
	}
	again, err := ts.NewFloat(owner.Record.ID, dir)
	if err != nil || again.Record.ID != f.Record.ID {
		t.Fatalf("second NewFloat gave %v, %v; want the same float", again, err)
	}
	if n := len(ts.List()); n != 2 {
		t.Fatalf("%d tabs, want the owner and its float", n)
	}
	if _, err := ts.NewFloat(f.Record.ID, dir); err == nil {
		t.Fatal("a float of a float was made")
	}
	if _, err := ts.NewFloat("nosuchtab", dir); err == nil {
		t.Fatal("a float of no tab was made")
	}
}

func TestClosingOwnerClosesItsFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	other, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ts.NewFloat(other.Record.ID, dir)
	if _, err := ts.NewFloat(owner.Record.ID, dir); err != nil {
		t.Fatal(err)
	}
	ts.Close(owner.Record.ID)
	eventually(t, 5*time.Second, "the owner and its float to go", func() bool { return len(ts.List()) == 2 })
	if fs := floatsOf(ts); len(fs) != 1 || fs[0].Record.FloatOf != other.Record.ID {
		t.Fatalf("floats left %+v", fs)
	}
}

func TestOwnerExitingClosesItsFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "1"})
	if _, err := ts.NewFloat(owner.Record.ID, dir); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "the owner and its float to go", func() bool { return len(ts.List()) == 0 })
}

func TestMoveCountsOwnersOnly(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	a, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ts.NewFloat(a.Record.ID, dir)
	b, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	// a is 1st and b 2nd among owners; moving a to 2nd puts it after b.
	ts.Move(a.Record.ID, 1)
	var owners []string
	for _, tab := range ts.List() {
		if tab.Record.FloatOf == "" {
			owners = append(owners, tab.Record.ID)
		}
	}
	if want := []string{b.Record.ID, a.Record.ID}; !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners %v, want %v", owners, want)
	}
}

func TestFloatsSurviveStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, err := first.NewFloat(owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()

	second := newTabs(t)
	Start(second, saved(t))
	back := second.Get(f.Record.ID)
	if back == nil || back.Record.FloatOf != owner.Record.ID || second.Get(owner.Record.ID) == nil {
		t.Fatalf("after Start: %v", ids(second.List()))
	}
}

func TestFloatWithoutItsOwnerIsClosedAtStart(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	owner, _ := first.New("command", dir, "", []string{"sleep", "60"})
	f, err := first.NewFloat(owner.Record.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	first.DetachAll()
	// The owner's program exited while no server ran.
	var recs []store.TabRecord
	for _, r := range saved(t) {
		if r.ID != owner.Record.ID {
			recs = append(recs, r)
		}
	}
	second := newTabs(t)
	Start(second, recs)
	eventually(t, 5*time.Second, "the orphaned float to close", func() bool { return second.Get(f.Record.ID) == nil })
	eventually(t, 5*time.Second, "the orphaned float's program to stop", func() bool { return !holderRunning(f.Record.ID) })
}

func TestNewFloatOverTheProtocol(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	owner := c.newTab("command", "sleep", "60")
	c.send(protocol.Message{Type: protocol.TypeNew, Kind: "shell", FloatOf: owner})
	var float string
	c.next("tabs with the float", func(m protocol.Message) bool {
		for _, tab := range m.Tabs {
			if tab.FloatOf == owner {
				float = tab.ID
			}
		}
		return m.Type == protocol.TypeTabs && float != ""
	})
	c.newTab("command", "sleep", "60") // after the float by order, so not who it hands back to
	c.show(float, 60, 15, owner, float)
	c.next("a screen of the float", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == float })

	// Asking again makes no second float: by the time a tab asked for
	// after it comes, there is still one.
	c.send(protocol.Message{Type: protocol.TypeNew, Kind: "shell", FloatOf: owner})
	c.newTab("command", "sleep", "60")
	c.mu.Lock()
	floats := 0
	for _, tab := range c.tabs {
		if tab.FloatOf != "" {
			floats++
		}
	}
	c.mu.Unlock()
	if floats != 1 {
		t.Fatalf("%d floats, want one", floats)
	}

	// The float's shell exits: focus goes back to its owner.
	c.typeText(float, "exit\r")
	s := c.next("a screen that moves focus", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Focused != "" })
	if s.Tab != owner || s.Focused != owner {
		t.Fatalf("screen %+v, want the owner with focus", s)
	}
}

func TestTwoNewFloatsAtOnceMakeOne(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	var wg sync.WaitGroup
	got := make([]string, 2)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f, err := ts.NewFloat(owner.Record.ID, dir); err == nil {
				got[i] = f.Record.ID
			}
		}()
	}
	wg.Wait()
	if got[0] == "" || got[0] != got[1] || len(floatsOf(ts)) != 1 {
		t.Fatalf("floats %v, listed %d", got, len(floatsOf(ts)))
	}
}

func TestOwnerClosingWhileItsFloatStartsLeavesNoFloat(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	for range 3 {
		owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
		done := make(chan struct{})
		go func() { ts.NewFloat(owner.Record.ID, dir); close(done) }()
		ts.Close(owner.Record.ID)
		<-done
		eventually(t, 5*time.Second, "the owner and any float to go", func() bool { return len(ts.List()) == 0 })
	}
}

func TestNoSecondFloatWhileOneIsHeldAside(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	owner, _ := ts.New("command", dir, "", []string{"sleep", "60"})
	ts.mu.Lock()
	ts.heldAside["f1"] = store.TabRecord{ID: "f1", Kind: "shell", FloatOf: owner.Record.ID}
	ts.mu.Unlock()
	if _, err := ts.NewFloat(owner.Record.ID, dir); err == nil {
		t.Fatal("a second float was made")
	}
	if n := len(floatsOf(ts)); n != 0 {
		t.Fatalf("%d floats listed", n)
	}
}
