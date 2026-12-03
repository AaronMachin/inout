package server

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

var testSettings = settings.Settings{Shell: "/bin/sh", Scrollback: 1000}

// running is a Run in progress.
type running struct {
	done chan struct{} // closed when Run returns
	err  error
}

// runServer starts Run on the test's socket. When the test ends the server
// is stopped and every holder it started is killed.
func runServer(t *testing.T, dir string) *running {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	r := &running{done: make(chan struct{})}
	go func() { r.err = Run(ctx, paths.Socket(), testSettings, "test"); close(r.done) }()
	t.Cleanup(func() {
		stop()
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			t.Error("Run didn't return")
		}
		killHolders(dir)
	})
	return r
}

// killHolders kills every holder started with a socket in dir.
func killHolders(dir string) {
	exec.Command("pkill", "-KILL", "-f", dir+"/").Run()
}

// waitRun waits for Run to return.
func waitRun(t *testing.T, r *running) {
	t.Helper()
	select {
	case <-r.done:
		if r.err != nil {
			t.Fatalf("Run: %v", r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run didn't return")
	}
}

// testClient is an app window: it keeps each shown tab's screen from the
// screen messages it is sent.
type testClient struct {
	t    *testing.T
	conn net.Conn
	enc  *protocol.Encoder
	msgs chan protocol.Message

	mu      sync.Mutex
	tabs    []protocol.TabInfo // from the last tabs message
	screens map[string][]string
	times   map[string][]time.Time // when each screen arrived
}

func dial(t *testing.T) *testClient {
	t.Helper()
	var nc net.Conn
	eventually(t, 5*time.Second, "the server to listen", func() bool {
		var err error
		nc, err = net.Dial("unix", paths.Socket())
		return err == nil
	})
	return newTestClient(t, nc)
}

func newTestClient(t *testing.T, nc net.Conn) *testClient {
	c := &testClient{t: t, conn: nc, enc: protocol.NewEncoder(nc), msgs: make(chan protocol.Message, 100000),
		screens: map[string][]string{}, times: map[string][]time.Time{}}
	t.Cleanup(func() { nc.Close() })
	go c.read()
	return c
}

func (c *testClient) read() {
	defer close(c.msgs)
	dec := protocol.NewDecoder(c.conn)
	for {
		m, err := dec.Next()
		if err != nil {
			return
		}
		if m.Type == protocol.TypeTabs {
			c.mu.Lock()
			c.tabs = m.Tabs
			c.mu.Unlock()
		}
		if m.Type == protocol.TypeScreen {
			c.mu.Lock()
			rows := c.screens[m.Tab]
			if m.Full || len(rows) != m.Rows {
				rows = make([]string, m.Rows)
			}
			for y, l := range m.Lines {
				if y >= 0 && y < len(rows) {
					rows[y] = l
				}
			}
			c.screens[m.Tab] = rows
			c.times[m.Tab] = append(c.times[m.Tab], time.Now())
			c.mu.Unlock()
		}
		c.msgs <- m
	}
}

func (c *testClient) send(m protocol.Message) {
	c.t.Helper()
	if err := c.enc.Send(m); err != nil {
		c.t.Fatal(err)
	}
}

// next returns the next message that matches, skipping the rest.
func (c *testClient) next(what string, match func(protocol.Message) bool) protocol.Message {
	c.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.t.Fatalf("connection closed waiting for %s", what)
			}
			if match(m) {
				return m
			}
		case <-timeout:
			c.t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (c *testClient) hello() []protocol.TabInfo {
	c.t.Helper()
	c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	c.next("welcome", func(m protocol.Message) bool { return m.Type == protocol.TypeWelcome && m.Version == protocol.Version })
	return c.next("tabs", isType(protocol.TypeTabs)).Tabs
}

func isType(typ string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == typ }
}

// newTab asks for a tab and returns its id once a tabs message lists it.
func (c *testClient) newTab(kind string, argv ...string) string {
	c.t.Helper()
	before := map[string]bool{}
	c.mu.Lock()
	for _, tab := range c.tabs {
		before[tab.ID] = true
	}
	c.mu.Unlock()
	c.send(protocol.Message{Type: protocol.TypeNew, Kind: kind, Argv: argv, Cwd: os.TempDir()})
	var id string
	c.next("a tabs message with the new tab", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		for _, tab := range m.Tabs {
			if !before[tab.ID] {
				id = tab.ID
			}
		}
		return id != ""
	})
	return id
}

func (c *testClient) show(focused string, cols, rows int, tabs ...string) {
	var shown []protocol.ShownTab
	for _, tab := range tabs {
		shown = append(shown, protocol.ShownTab{Tab: tab, Cols: cols, Rows: rows})
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: shown, Focused: focused})
}

// typeText sends s a key at a time; \r is Enter.
func (c *testClient) typeText(tab, s string) {
	for _, r := range s {
		k := protocol.Key{Text: string(r), Code: r}
		if r == '\r' {
			k = protocol.Key{Code: uv.KeyEnter}
		}
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: tab, Key: &k})
	}
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;:?]*[A-Za-z]`)

// screenText is the client's copy of tab's screen, without styles.
func (c *testClient) screenText(tab string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, l := range c.screens[tab] {
		out = append(out, strings.TrimRight(ansiSeq.ReplaceAllString(l, ""), " "))
	}
	return out
}

func (c *testClient) waitScreen(tab, what string, ok func(rows []string) bool) {
	c.t.Helper()
	eventually(c.t, 10*time.Second, what, func() bool { return ok(c.screenText(tab)) })
}

func hasRow(rows []string, want string) bool {
	for _, r := range rows {
		if strings.TrimSpace(r) == want {
			return true
		}
	}
	return false
}

func tabIDs(tabs []protocol.TabInfo) []string {
	out := []string{}
	for _, tab := range tabs {
		out = append(out, tab.ID)
	}
	return out
}

func TestHelloThenShowGetsFullScreen(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	if tabs := c.hello(); len(tabs) != 0 {
		t.Fatalf("tabs %+v, want none", tabs)
	}
	id := c.newTab("shell")
	c.show(id, 80, 24, id)
	full := c.next("a full screen", isType(protocol.TypeScreen))
	if !full.Full || full.Tab != id || full.Rows != 24 || len(full.Lines) != 24 {
		t.Fatalf("first screen %+v, want a full 24-row screen of %s", full, id)
	}
	c.typeText(id, "echo hi\r")
	c.waitScreen(id, "hi on the screen", func(rows []string) bool { return hasRow(rows, "hi") })
}

func TestRestartKeepsProgramAndHistory(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	// About 2 s of output, so the restart lands while it streams, then a
	// last line to wait for with plenty of headroom.
	id := c.newTab("command", "sh", "-c",
		"echo pid $$; seq 1 400 | while read i; do echo line $i; [ $((i % 20)) = 0 ] && sleep 0.1; done; echo finished; sleep 30")
	c.show(id, 80, 24, id)
	c.waitScreen(id, "the program's pid", func(rows []string) bool { return programPID(rows) != 0 })
	pid := programPID(c.screenText(id))
	holder := holderPID(t, id)
	time.Sleep(time.Second)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServer(t, dir)
	c = dial(t)
	if got := tabIDs(c.hello()); !reflect.DeepEqual(got, []string{id}) {
		t.Fatalf("tabs %v after restart, want [%s]", got, id)
	}
	if h := holderPID(t, id); h != holder {
		t.Fatalf("holder pid %d, was %d", h, holder)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("program %d is no longer running", pid)
	}
	c.show(id, 80, 24, id)
	eventually(t, 30*time.Second, "finished", func() bool { return hasRow(c.screenText(id), "finished") })
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "h", Tab: id, Count: 2000, Plain: true})
	h := c.next("the history reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "h" })
	if got := programPID(plainTexts(h.PlainLines)); got != pid {
		t.Fatalf("history has pid %d, want %d: it was restored, not reattached", got, pid)
	}
	next := 1
	for _, l := range h.PlainLines {
		if n, ok := strings.CutPrefix(l.Text, "line "); ok {
			if got, _ := strconv.Atoi(strings.TrimSpace(n)); got != next {
				t.Fatalf("history has line %d where line %d should be", got, next)
			}
			next++
		}
	}
	if next != 401 {
		t.Fatalf("history ends at line %d, want 400", next-1)
	}
}

// TestRestartKeepsTheTabsSize: a tab shown at 120 columns keeps its 100
// character line on one row after a restart. The new server has to build the
// tab's screen at the pty's size: the window shows it at that same size, so
// the program gets no SIGWINCH and never redraws.
func TestRestartKeepsTheTabsSize(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", "echo ready; read x; printf '%0100d\\n' 0; echo done; sleep 30")
	c.show(id, 120, 30, id)
	c.waitScreen(id, "ready", func(rows []string) bool { return hasRow(rows, "ready") })
	c.typeText(id, "\r")
	zeros := strings.Repeat("0", 100)
	unsplit := func(rows []string) bool {
		for i, r := range rows {
			if strings.TrimSpace(r) == zeros {
				return i+1 < len(rows) && strings.TrimSpace(rows[i+1]) == "done"
			}
		}
		return false
	}
	c.waitScreen(id, "the 100 zeros on one row", unsplit)
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)

	runServer(t, dir)
	c = dial(t)
	c.hello()
	c.show(id, 120, 30, id)
	c.waitScreen(id, "done after the restart", func(rows []string) bool { return hasRow(rows, "done") })
	if rows := c.screenText(id); !unsplit(rows) {
		t.Fatalf("after the restart the line is split:\n%s", strings.Join(rows, "\n"))
	}
}

func plainTexts(lines []protocol.PlainLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text)
	}
	return out
}

// programPID finds "pid N" among rows.
func programPID(rows []string) int {
	for _, r := range rows {
		if n, ok := strings.CutPrefix(strings.TrimSpace(r), "pid "); ok {
			pid, _ := strconv.Atoi(n)
			return pid
		}
	}
	return 0
}

func TestVanishedTabRefocusesNeighbour(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	a, b := dial(t), dial(t)
	a.hello()
	b.hello()
	first := a.newTab("command", "sleep", "60")
	second := a.newTab("command", "sh", "-c", "read x") // exits on Enter
	third := a.newTab("command", "sleep", "60")
	for _, c := range []*testClient{a, b} {
		c.show(second, 70, 20, second)
		c.next("a screen of the second tab", func(m protocol.Message) bool { return m.Type == protocol.TypeScreen && m.Tab == second })
	}

	// Its program exits, and the next by order takes over.
	a.typeText(second, "\r")
	for _, c := range []*testClient{a, b} {
		tabs := c.next("tabs without the second tab", func(m protocol.Message) bool {
			return m.Type == protocol.TypeTabs && len(m.Tabs) == 2
		})
		if got := tabIDs(tabs.Tabs); !reflect.DeepEqual(got, []string{first, third}) {
			t.Fatalf("tabs %v", got)
		}
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != third || s.Focused != third || !s.Full || s.Rows != 20 {
			t.Fatalf("screen %+v, want a full 20-row screen of the third tab with focus", s)
		}
	}

	// With nothing after it, the previous one does.
	a.send(protocol.Message{Type: protocol.TypeClose, Tab: third})
	for _, c := range []*testClient{a, b} {
		c.next("tabs with only the first tab", func(m protocol.Message) bool {
			return m.Type == protocol.TypeTabs && reflect.DeepEqual(tabIDs(m.Tabs), []string{first})
		})
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != first || s.Focused != first || !s.Full {
			t.Fatalf("screen %+v, want a full screen of the first tab with focus", s)
		}
	}

	// With none left, tabs is empty and no screen follows.
	a.send(protocol.Message{Type: protocol.TypeClose, Tab: first})
	for _, c := range []*testClient{a, b} {
		c.next("empty tabs", func(m protocol.Message) bool { return m.Type == protocol.TypeTabs && len(m.Tabs) == 0 })
	}
	time.Sleep(200 * time.Millisecond)
	for _, c := range []*testClient{a, b} {
		for len(c.msgs) > 0 {
			if m := <-c.msgs; m.Type == protocol.TypeScreen {
				t.Fatalf("a screen after the last tab went: %+v", m)
			}
		}
	}
}

func TestFloodStaysResponsive(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	big := filepath.Join(dir, "big")
	var sb strings.Builder
	for i := 0; sb.Len() < 5<<20; i++ {
		fmt.Fprintf(&sb, "flood line %d with some more text to fill it out\n", i)
	}
	if err := os.WriteFile(big, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	c := dial(t)
	c.hello()
	flood := c.newTab("command", "sh", "-c", "sleep 0.5; cat "+big+"; echo flood done; sleep 60")
	echo := c.newTab("command", "cat")
	c.show(echo, 80, 24, flood, echo)
	c.waitScreen(flood, "the flood to start", func(rows []string) bool {
		return strings.Contains(strings.Join(rows, "\n"), "flood line")
	})
	start := time.Now()
	c.typeText(echo, "z")
	c.waitScreen(echo, "the key to come back", func(rows []string) bool { return strings.Contains(strings.Join(rows, ""), "z") })
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("a key took %v to come back during the flood", took)
	}
	if hasRow(c.screenText(flood), "flood done") {
		t.Fatal("the flood had finished before the key, so this didn't test a key during it")
	}
	c.waitScreen(flood, "the flood to finish", func(rows []string) bool { return hasRow(rows, "flood done") })

	c.mu.Lock()
	times := c.times[flood]
	c.mu.Unlock()
	// At most one screen per 16 ms: the gaps between them add up to no less
	// than 16 ms each, allowing for one arriving late against the next.
	span := times[len(times)-1].Sub(times[0])
	if most := int(span/screenEvery) + 2; len(times) > most {
		t.Fatalf("%d screens in %v, more than one per %v", len(times), span, screenEvery)
	}
}

func TestEmojiInLastColumnSendsWholeRow(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", `sleep 1; printf '\033[H\033[2J%18s\360\237\230\200' a; sleep 0.5; printf '\rB'; sleep 60`)
	c.show(id, 20, 5, id)
	c.waitScreen(id, "the emoji", func(rows []string) bool { return len(rows) > 0 && strings.HasSuffix(rows[0], "a😀") })
	diff := c.next("the row's change", func(m protocol.Message) bool {
		return m.Type == protocol.TypeScreen && !m.Full && strings.Contains(m.Lines[0], "B")
	})
	row := ansiSeq.ReplaceAllString(diff.Lines[0], "")
	if want := "B" + strings.Repeat(" ", 16) + "a😀"; row != want {
		t.Fatalf("row 0 sent as %q, want the whole row %q", row, want)
	}
}

func TestSizingFollowsLastUser(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	a, b := dial(t), dial(t)
	a.hello()
	b.hello()
	id := a.newTab("shell")
	a.show(id, 72, 29, id)
	a.next("a screen", isType(protocol.TypeScreen))
	a.typeText(id, "clear; stty size\r")
	a.waitScreen(id, "29 72", func(rows []string) bool { return len(rows) == 29 && hasRow(rows, "29 72") })

	b.show(id, 52, 19, id)
	b.next("a screen", isType(protocol.TypeScreen))
	b.typeText(id, "clear; stty size\r")
	b.waitScreen(id, "19 52", func(rows []string) bool { return len(rows) == 19 && hasRow(rows, "19 52") })
	// A's copy follows the tab's new size too.
	a.waitScreen(id, "A's screen at 19 rows", func(rows []string) bool { return len(rows) == 19 })
}

// holderRunning reports whether tab id's holder process is running.
func holderRunning(id string) bool {
	return exec.Command("pgrep", "-f", "hold --id "+id+" ").Run() == nil
}

func TestRestartLeavesHoldersShutdownStopsThem(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	ids := []string{c.newTab("command", "sleep", "60"), c.newTab("shell")}
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	time.Sleep(200 * time.Millisecond)
	for _, id := range ids {
		if !holderRunning(id) {
			t.Fatalf("restart stopped the holder of %s", id)
		}
	}

	srv = runServer(t, dir)
	c = dial(t)
	if got := tabIDs(c.hello()); len(got) != 2 {
		t.Fatalf("tabs %v after restart, want both", got)
	}
	c.send(protocol.Message{Type: protocol.TypeShutdown})
	waitRun(t, srv)
	for _, id := range ids {
		if holderRunning(id) {
			t.Fatalf("shutdown left the holder of %s running", id)
		}
	}
	if recs := saved(t); len(recs) != 0 {
		t.Fatalf("tabs.json after shutdown has %v", savedIDs(recs))
	}
	if _, err := os.Stat(paths.Socket()); err == nil {
		t.Fatal("the socket was left behind")
	}
}

func TestRestartDuringStartKeepsEveryRecord(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	if err := store.Save(paths.Tabs(), threeClaudes(dir)); err != nil {
		t.Fatal(err)
	}
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeRestart}) // Start restores Claude tabs 1.5 s apart
	waitRun(t, srv)
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v", got)
	}

	// The earliest a restart can come: ctx has already ended when Run
	// starts, so it detaches straight away, before Start has brought back
	// a single tab.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, paths.Socket(), testSettings, "test"); err != nil {
		t.Fatal(err)
	}
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v after a restart as Run started", got)
	}
}

func TestSecondServerRefusedWhileFirstAnswers(t *testing.T) {
	dir := setup(t)
	t.Cleanup(shortLockWait(200 * time.Millisecond)) // set before any server runs, restored after they stop
	runServer(t, dir)
	dial(t)
	err := Run(context.Background(), paths.Socket(), testSettings, "test")
	if err == nil {
		t.Fatal("a second server ran on a socket the first one answers on")
	}
	// The first is still there.
	c := dial(t)
	c.hello()
}

func shortLockWait(d time.Duration) (restore func()) {
	was := lockWait
	lockWait = d
	return func() { lockWait = was }
}

// Two servers started at the same moment, as two windows opening together
// would: exactly one may run, and it must be the one answering the socket.
func TestTwoServersStartedTogetherOneRuns(t *testing.T) {
	t.Cleanup(shortLockWait(300 * time.Millisecond))
	for round := 0; round < 10; round++ {
		dir := setup(t)
		results := make(chan error, 2)
		start := make(chan struct{})
		for range 2 {
			go func() {
				<-start
				results <- Run(context.Background(), paths.Socket(), testSettings, "test")
			}()
		}
		close(start)
		// The loser returns an error once the lock wait is up.
		if err := <-results; err == nil {
			t.Fatalf("round %d: a server stopped without an error while two were starting", round)
		}
		c := dial(t)
		c.hello()
		select {
		case err := <-results:
			t.Fatalf("round %d: the second server returned too (%v)", round, err)
		default:
		}
		c.send(protocol.Message{Type: protocol.TypeRestart})
		if err := <-results; err != nil {
			t.Fatalf("round %d: the winner: %v", round, err)
		}
		killHolders(dir)
	}
}

// Server A has the lock but isn't listening yet (the moment two servers used
// to collide in). Server B must not listen, delete A's socket or restore tabs.
func TestServerWaitsForTheLockAndThenGivesUp(t *testing.T) {
	setup(t)
	t.Cleanup(shortLockWait(200 * time.Millisecond))
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := Run(context.Background(), paths.Socket(), testSettings, "test"); err == nil {
		t.Fatal("a server ran while another held the lock")
	}
	if exists(paths.Socket()) {
		t.Error("the refused server made a socket")
	}
}

// A server that starts while the old one is still stopping waits for it.
func TestServerStartingDuringAStopWaits(t *testing.T) {
	dir := setup(t)
	t.Cleanup(shortLockWait(3 * time.Second))
	unlock, err := lockServer(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, unlock)
	runServer(t, dir)
	c := dial(t)
	c.hello()
}

func TestStaleSocketIsReplaced(t *testing.T) {
	dir := setup(t)
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close() // the file stays, nothing answers
	runServer(t, dir)
	c := dial(t)
	c.hello()
}

// pipeClient connects a test client to srv without a socket.
func pipeClient(t *testing.T, srv *Server) *testClient {
	ours, theirs := net.Pipe()
	if !srv.addClient(theirs) {
		t.Fatal("the server refused a client")
	}
	return newTestClient(t, ours)
}

func TestTwoTabsGoingTogetherKeepFocus(t *testing.T) {
	dir := setup(t)
	ts := newTabs(t)
	srv := newServer(ts)
	t.Cleanup(srv.close)
	waitForGo := []string{"sh", "-c", "while [ ! -e " + dir + "/go ]; do sleep 0.05; done"}
	var made []string
	for _, argv := range [][]string{{"sleep", "60"}, waitForGo, waitForGo} {
		tab, err := ts.New("command", dir, "", argv)
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, tab.Record.ID)
	}
	// The event reader isn't running: the test hands the server its events,
	// so it can hold both removals back until both programs have gone.
	handleUntil := func(what string, done func(Event) bool) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case e := <-ts.Events():
				srv.handle(e)
				if done(e) {
					return
				}
			case <-timeout:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}
	added := 0
	handleUntil("the tabs to be added", func(e Event) bool {
		if e.Kind == EventAdded {
			added++
		}
		return added == 3
	})
	one, two := pipeClient(t, srv), pipeClient(t, srv)
	one.hello()
	two.hello()
	one.show(made[1], 60, 15, made[1])
	two.show(made[2], 60, 15, made[2])
	one.next("a screen", isType(protocol.TypeScreen))
	two.next("a screen", isType(protocol.TypeScreen))

	// Both programs exit before the server hears of either.
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "both programs to exit", func() bool {
		return reflect.DeepEqual(ids(ts.List()), made[:1])
	})
	removed := 0
	handleUntil("both removals", func(e Event) bool {
		if e.Kind == EventRemoved {
			removed++
		}
		return removed == 2
	})
	for _, c := range []*testClient{one, two} {
		s := c.next("a screen", isType(protocol.TypeScreen))
		if s.Tab != made[0] || s.Focused != made[0] || !s.Full {
			t.Fatalf("screen %+v, want a full screen of the first tab with focus", s)
		}
	}
}

func TestWrongVersionAlwaysGetsItsError(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	for range 20 {
		c := dial(t)
		c.send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version + 1})
		m := c.next("the error", func(protocol.Message) bool { return true })
		if m.Type != protocol.TypeError || !strings.Contains(m.Text, "protocol version") {
			t.Fatalf("got %+v, want the version error", m)
		}
		c.conn.Close()
	}
}

// TestStuckTabHoldsUpNothingElse stops a tab's holder, so the server's
// writes to it fill the socket and block, then pastes a lot into it.
func TestStuckTabHoldsUpNothingElse(t *testing.T) {
	dir := setup(t)
	srv := runServer(t, dir)
	c := dial(t)
	c.hello()
	stuck := c.newTab("command", "sleep", "600")
	other := c.newTab("shell")
	c.show(stuck, 80, 24, stuck)
	c.next("a screen", isType(protocol.TypeScreen))
	pid := holderPID(t, stuck)
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGCONT) })
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: stuck, Text: strings.Repeat("x", 4<<20)})
	c.typeText(stuck, "more")

	// The window shows both, at a new size, and types into the other one.
	c.show(other, 70, 20, stuck, other)
	c.typeText(other, "echo ok\r")
	c.waitScreen(other, "ok in the other tab", func(rows []string) bool { return hasRow(rows, "ok") })

	// Long enough for the tab's watcher to ask the stuck holder for its
	// folder (every 2 s), which waits too.
	time.Sleep(2500 * time.Millisecond)
	start := time.Now()
	c.send(protocol.Message{Type: protocol.TypeRestart})
	waitRun(t, srv)
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("restart took %v", took)
	}
	if syscall.Kill(pid, 0) != nil {
		t.Fatal("restart stopped the stuck tab's holder")
	}
}

// TestRunningFollowsTheForegroundProgram: a shell at its prompt is idle; a
// program it runs makes the tab running, and the tabs message says so.
func TestRunningFollowsTheForegroundProgram(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("shell")
	c.show(id, 80, 24, id)
	running := func(want bool) func(protocol.Message) bool {
		return func(m protocol.Message) bool {
			if m.Type != protocol.TypeTabs {
				return false
			}
			for _, tab := range m.Tabs {
				if tab.ID == id {
					return tab.Running == want
				}
			}
			return false
		}
	}
	c.mu.Lock()
	for _, tab := range c.tabs {
		if tab.ID == id && tab.Running {
			t.Error("a new shell at its prompt is listed as running")
		}
	}
	c.mu.Unlock()
	// Within one refresh, plus the holder's answer and some slack.
	within := infoEvery + time.Second
	c.typeText(id, "sleep 30\r")
	at := time.Now()
	c.next("the tab running sleep", running(true))
	if took := time.Since(at); took > within {
		t.Errorf("running took %v to show, more than %v", took, within)
	}
	ctrlC := protocol.Key{Code: 'c', Mod: int(uv.ModCtrl)}
	c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &ctrlC})
	at = time.Now()
	c.next("idle again after ctrl+c", running(false))
	if took := time.Since(at); took > within {
		t.Errorf("idle took %v to show, more than %v", took, within)
	}
}

// TestSeveralTabsAllShowRunning: four shells each running sleep are all
// listed as running. Every tab asks its holder at the same refresh, so the
// answers must not slow each other past the server's wait.
func TestSeveralTabsAllShowRunning(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	var ids []string
	for range 4 {
		ids = append(ids, c.newTab("shell"))
	}
	c.show(ids[0], 80, 24, ids...)
	for _, id := range ids {
		c.typeText(id, "sleep 30\r")
	}
	c.next("every tab running sleep", func(m protocol.Message) bool {
		if m.Type != protocol.TypeTabs {
			return false
		}
		running := 0
		for _, tab := range m.Tabs {
			if tab.Running && tab.Name == "sleep" {
				running++
			}
		}
		return running == len(ids)
	})
}

// Screens say where they sit among the tab's lines, and history is asked
// for by line number, which still names the same line once the 1000-line
// history is full and lines drop off its top.
func TestScreensCarryTheirLineNumbers(t *testing.T) {
	dir := setup(t)
	runServer(t, dir)
	c := dial(t)
	c.hello()
	id := c.newTab("command", "sh", "-c", "seq 1 1500; sleep 10")
	c.show(id, 80, 24, id)
	s := c.next("the screen with 1500", func(m protocol.Message) bool {
		if m.Type != protocol.TypeScreen || m.Tab != id {
			return false
		}
		for _, l := range m.Lines {
			if strings.TrimSpace(ansi.Strip(l)) == "1500" {
				return true
			}
		}
		return false
	})
	if s.History != 1000 || s.Dropped == 0 {
		t.Fatalf("screen history %d dropped %d, want a full 1000-line history", s.History, s.Dropped)
	}
	// The screen's first row is line Dropped+History, which seq printed as
	// that number plus one; the line above it is that number.
	above := s.Dropped + s.History - 1
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "h", Tab: id, From: above, Count: 1, Plain: true})
	h := c.next("the history reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "h" })
	if h.From != above || h.Dropped != s.Dropped || len(h.PlainLines) != 1 || h.PlainLines[0].Text != strconv.Itoa(above+1) {
		t.Fatalf("history at line %d: %+v", above, h)
	}
	c.send(protocol.Message{Type: protocol.TypeHistory, ID: "s", Tab: id, From: above, Count: 1})
	h = c.next("the styled reply", func(m protocol.Message) bool { return m.Type == protocol.TypeHistory && m.ID == "s" })
	if got := strings.TrimSpace(ansi.Strip(h.Lines[above])); got != strconv.Itoa(above+1) {
		t.Fatalf("styled line %d = %q", above, got)
	}
}
