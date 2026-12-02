package server

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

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
	ts := newTabs(t)
	Start(ts, recs)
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
	}
	ts := newTabs(t)
	began := time.Now()
	Start(ts, recs)
	if took := time.Since(began); took < 1500*time.Millisecond {
		t.Fatalf("two Claude tabs restored %v apart, want 1.5 s", took)
	}
	if got := ids(ts.List()); !reflect.DeepEqual(got, []string{"c1", "k1", "c2"}) {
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
		return len(r) == 3 && r[1].Kind == "shell" && r[0].Argv[1] == "--resume"
	})
}
