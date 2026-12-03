package server

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
)

// fakeClaude puts a claude on PATH that writes its arguments and folder to
// <dir>/args/<tab id>, then waits.
func fakeClaude(t *testing.T, dir string) {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	argsDir := filepath.Join(dir, "args")
	for _, d := range []string{bin, argsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\n{ echo \"$@\"; pwd -P; } > \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID.tmp\"\n" +
		"mv \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID.tmp\" \"$CLAUDE_ARGS_DIR/$INOUT_TAB_ID\"\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("CLAUDE_ARGS_DIR", argsDir)
}

// claudeArgs returns the fake claude's arguments and folder for tab id.
func claudeArgs(t *testing.T, dir, id string) []string {
	t.Helper()
	p := filepath.Join(dir, "args", id)
	eventually(t, 5*time.Second, "claude to start", func() bool { _, err := os.Stat(p); return err == nil })
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestStartReattachesLiveHolder(t *testing.T) {
	dir := setup(t)
	first := newTabs(t)
	tab, err := first.New("command", dir, "", []string{"sh", "-c", "echo before-restart; exec sleep 60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	eventually(t, 5*time.Second, "the program's output", func() bool { return screenHas(tab, "before-restart") })
	pid, _, _ := tab.Term.Info()
	first.DetachAll()

	recs := saved(t)
	if len(recs) != 1 || recs[0].ID != id {
		t.Fatalf("saved %+v", recs)
	}
	second := newTabs(t)
	Start(second, recs)
	again := second.Get(id)
	if again == nil {
		t.Fatal("tab not reattached")
	}
	if p, _, _ := again.Term.Info(); p != pid {
		t.Fatalf("pid %d, was %d: the program was restarted", p, pid)
	}
	eventually(t, 5*time.Second, "the earlier output", func() bool { return screenHas(again, "before-restart") })
}

func TestStartDropsExitedRecord(t *testing.T) {
	setup(t)
	exit := paths.HolderExit("gone1")
	if err := os.MkdirAll(filepath.Dir(exit), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exit, []byte(`{"code":0}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	recs := []store.TabRecord{{ID: "gone1", Kind: "shell", Argv: []string{"/bin/sh", "-l"}}}
	if err := store.Save(paths.Tabs(), recs); err != nil {
		t.Fatal(err)
	}
	stray := paths.HolderLog("stray1")
	if err := os.WriteFile(stray, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := newTabs(t)
	Start(ts, recs)
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatalf("log of an unknown tab still there: %v", err)
	}
	if len(ts.List()) != 0 {
		t.Fatalf("listed %v", ids(ts.List()))
	}
	if _, err := os.Stat(exit); !os.IsNotExist(err) {
		t.Fatalf("exit file still there: %v", err)
	}
	savedSoon(t, "the record dropped", func(r []store.TabRecord) bool { return len(r) == 0 })
}

func TestStartRestoresAfterMacRestart(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	home := filepath.Join(dir, "home")
	work := filepath.Join(dir, "work")
	for _, d := range []string{home, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	recs := []store.TabRecord{
		{ID: "c1", Kind: "claude", ClaudeSession: "sess-1", Cwd: filepath.Join(dir, "deleted"),
			Argv: []string{"claude", "--session-id", "sess-1"}, Order: 0},
		{ID: "k1", Kind: "command", Cwd: work, Argv: []string{"sleep", "60"}, Name: "logs", Renamed: true, Order: 1},
		{ID: "c2", Kind: "claude", ClaudeSession: "sess-2", Cwd: work,
			Argv: []string{"claude", "--session-id", "sess-2"}, Order: 2},
		// Opened as a command running an earlier Claude session, with a first prompt.
		{ID: "c3", Kind: "command", Cwd: work, Name: "SD-616 · triage", Renamed: true,
			Argv: []string{"claude", "--resume", "sess-3", "resume"}, Order: 3},
	}
	ts := newTabs(t)
	began := time.Now()
	Start(ts, recs)
	if took := time.Since(began); took < 3000*time.Millisecond {
		t.Fatalf("three Claude tabs restored in %v, want 1.5 s apart", took)
	}
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{"c1", "k1", "c2", "c3"}) {
		t.Fatalf("restored %v", got)
	}

	c1 := claudeArgs(t, dir, "c1")
	if c1[0] != "--resume sess-1" || c1[1] != realPath(t, home) {
		t.Fatalf("c1 ran %q in %q", c1[0], c1[1])
	}
	c2 := claudeArgs(t, dir, "c2")
	if c2[0] != "--resume sess-2" || c2[1] != realPath(t, work) {
		t.Fatalf("c2 ran %q in %q", c2[0], c2[1])
	}
	c3 := claudeArgs(t, dir, "c3")
	if c3[0] != "--resume sess-3" || c3[1] != realPath(t, work) {
		t.Fatalf("c3 ran %q in %q", c3[0], c3[1])
	}
	if r := ts.Get("c3").Record; r.Kind != "claude" || r.ClaudeSession != "sess-3" || r.Name != "SD-616 · triage" {
		t.Fatalf("c3 record %+v", r)
	}
	if got := ts.Get("c1").Record.Cwd; got != home {
		t.Fatalf("c1 cwd %q", got)
	}

	k1 := ts.Get("k1")
	if k1.Record.Kind != "shell" || !reflect.DeepEqual(k1.Record.Argv, []string{"/bin/sh", "-l"}) ||
		k1.Record.Name != "logs" {
		t.Fatalf("k1 record %+v", k1.Record)
	}
	eventually(t, 5*time.Second, "a shell in the work folder", func() bool {
		_, name, cwd := k1.Term.Info()
		return name == "sh" && cwd == realPath(t, work)
	})
	savedSoon(t, "the restored records", func(r []store.TabRecord) bool {
		return len(r) == 4 && r[1].Kind == "shell" && r[0].Argv[1] == "--resume" && r[3].Kind == "claude"
	})
}

// fakeHolder listens on tab id's socket and greets every connection with a
// protocol version no build knows.
func fakeHolder(t *testing.T, id string) {
	t.Helper()
	socket := paths.HolderSocket(id)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	hello, _ := json.Marshal(holder.HelloInfo{Version: 99, PID: 1})
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			holder.WriteFrame(nc, holder.Hello, hello)
			go func() { time.Sleep(time.Second); nc.Close() }()
		}
	}()
}

func TestUnreachableHolderIsHeldAside(t *testing.T) {
	dir := setup(t)
	held := store.TabRecord{ID: "v99", Kind: "claude", ClaudeSession: "sess-9", Cwd: dir, Name: "kept",
		Argv: []string{"claude", "--session-id", "sess-9"}, Order: 4,
		Modes: store.Modes{Kitty: []int{1}, Mouse: []int{}}}
	fakeHolder(t, held.ID)
	ts := newTabs(t)
	began := time.Now()
	Start(ts, []store.TabRecord{held})
	if took := time.Since(began); took > time.Second {
		t.Fatalf("Start took %v: it waited for a restore that could only fail", took)
	}
	if ts.Get(held.ID) != nil {
		t.Fatal("a tab it can't speak to is listed")
	}
	tab, err := ts.New("command", dir, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Record.Order <= held.Order {
		t.Fatalf("new tab's Order %d collides with the held-aside one's %d", tab.Record.Order, held.Order)
	}
	savedSoon(t, "the held-aside record kept as it was", func(r []store.TabRecord) bool {
		return len(r) == 2 && reflect.DeepEqual(r[0], held)
	})
}

// threeClaudes is three saved Claude tabs, which Start restores 1.5 s apart.
func threeClaudes(dir string) []store.TabRecord {
	var recs []store.TabRecord
	for i, id := range []string{"c1", "c2", "c3"} {
		recs = append(recs, store.TabRecord{ID: id, Kind: "claude", ClaudeSession: "sess-" + id, Cwd: dir,
			Argv: []string{"claude", "--session-id", "sess-" + id}, Order: i})
	}
	return recs
}

func savedIDs(r []store.TabRecord) []string {
	var out []string
	for _, rec := range r {
		out = append(out, rec.ID)
	}
	return out
}

func TestSaveDuringStartKeepsEveryRecord(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	recs := threeClaudes(dir)
	ts := newTabs(t)
	finished := make(chan struct{})
	go func() { Start(ts, recs); close(finished) }()
	eventually(t, 5*time.Second, "the first tab", func() bool { return ts.Get("c1") != nil })
	ts.Rename("c1", "first") // saves while Start waits to start the next Claude tab
	savedSoon(t, "every record with the rename", func(r []store.TabRecord) bool {
		return reflect.DeepEqual(savedIDs(r), []string{"c1", "c2", "c3"}) && r[0].Name == "first"
	})
	select {
	case <-finished:
		t.Fatal("Start had already finished, so this didn't test a save during it")
	default:
	}
	<-finished
}

func TestDetachAllDuringStartKeepsEveryRecord(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	recs := threeClaudes(dir)
	ts := newTabs(t)
	finished := make(chan struct{})
	go func() { Start(ts, recs); close(finished) }()
	eventually(t, 5*time.Second, "the first tab", func() bool { return ts.Get("c1") != nil })
	ts.DetachAll()
	<-finished
	if got := savedIDs(saved(t)); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("saved %v", got)
	}
	if ts.Get("c3") != nil {
		t.Fatal("Start kept adding tabs after DetachAll")
	}
	// The next server picks up where this one left off.
	next := newTabs(t)
	Start(next, saved(t))
	if got := ids(next.List()); !reflect.DeepEqual(got, []string{"c1", "c2", "c3"}) {
		t.Fatalf("next server has %v", got)
	}
}
