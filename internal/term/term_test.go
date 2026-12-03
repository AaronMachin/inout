package term

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// startHolder runs a holder in this process on a short temp socket and kills
// its program when the test ends. It returns the socket path.
func startHolder(t *testing.T, cols, rows int, argv ...string) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	o := holder.Options{
		ID: "t1", Argv: argv, Cwd: dir, Cols: cols, Rows: rows,
		Env:    []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + dir, "PS1=$ "},
		Socket: filepath.Join(dir, "h.sock"), ServerSocket: filepath.Join(dir, "s.sock"),
		ExitFile: filepath.Join(dir, "h.exit"),
	}
	finished := make(chan struct{})
	go func() { holder.Run(o); close(finished) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(o.Socket); err == nil {
			break
		}
		select {
		case <-finished:
			t.Fatal("holder stopped before its socket appeared")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("holder socket did not appear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Cleanup(func() {
		if c, err := holder.Dial(o.Socket); err == nil {
			syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
			c.Close()
		}
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("holder did not stop")
		}
	})
	return o.Socket
}

// attach dials the holder at socket and attaches a Term to it.
func attach(t *testing.T, socket string, cols, rows int, m store.Modes) (*Term, *holder.Conn) {
	t.Helper()
	c, err := holder.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return Attach(c, cols, rows, 1000, m), c
}

// waitFor waits on Changed until ok is true or the timeout passes.
func waitFor(t *testing.T, tm *Term, timeout time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(timeout)
	for !ok() {
		select {
		case <-tm.Changed():
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			lines, _, _ := tm.Screen()
			t.Fatalf("timed out waiting for %s; screen:\n%s", what, ansi.Strip(strings.Join(lines, "\n")))
		}
	}
}

func screenText(tm *Term) string {
	lines, _, _ := tm.Screen()
	return ansi.Strip(strings.Join(lines, "\n"))
}

func screenHas(tm *Term, s string) func() bool {
	return func() bool { return strings.Contains(screenText(tm), s) }
}

func typeText(tm *Term, s string) {
	for _, r := range s {
		tm.SendKey(uv.Key{Code: r, Text: string(r)})
	}
}

func TestEchoReachesScreen(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	typeText(tm, "echo hi")
	tm.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm, 2*time.Second, "a line reading hi", func() bool {
		lines, _, _ := tm.Screen()
		for _, l := range lines {
			if strings.TrimSpace(ansi.Strip(l)) == "hi" {
				return true
			}
		}
		return false
	})
}

func TestKittyQueryAndShiftEnter(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?u'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the kitty query reply", screenHas(tm, "^[[?0u"))

	sock = startHolder(t, 80, 24, "sh", "-c", `printf '\033[>1u'; exec cat -v`)
	tm, _ = attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the pushed flags", func() bool { return len(tm.Modes().Kitty) == 1 })
	tm.SendKey(uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift})
	waitFor(t, tm, 2*time.Second, "Shift+Enter as CSI u", screenHas(tm, "^[[13;2u"))
}

func TestLegacyWhenNoFlags(t *testing.T) {
	sock := startHolder(t, 80, 24, "cat", "-v")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	tm.SendKey(uv.Key{Code: 'n', Mod: uv.ModCtrl})
	waitFor(t, tm, 2*time.Second, "Ctrl+N as ^N", screenHas(tm, "^N"))
}

func TestModesSurviveReattach(t *testing.T) {
	// 9 MB of output is more than the holder's 8 MB ring, so the push is
	// gone from the replay by the time we attach again.
	script := `printf '\033[>1u'; yes 0123456789012345678901234567890123456789012345678901234567890123456789 | head -c 9437184; echo; echo DO''NE; exec cat -v`
	sock := startHolder(t, 80, 24, "sh", "-c", script)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 60*time.Second, "the end of the output", screenHas(tm, "DONE"))
	saved := tm.Modes()
	if len(saved.Kitty) != 1 || saved.Kitty[0] != 1 {
		t.Fatalf("saved kitty stack = %v, want [1]", saved.Kitty)
	}
	tm.Detach()
	select {
	case <-tm.Detached():
		t.Fatal("Detached closed after a deliberate Detach, as if the holder had died")
	default:
	}

	tm2, c2 := attach(t, sock, 80, 24, saved)
	if !ringWrapped(c2) {
		t.Fatal("the holder says its ring has not wrapped after 9 MB")
	}
	waitFor(t, tm2, 60*time.Second, "the replay", screenHas(tm2, "DONE"))
	tm2.SendKey(uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift})
	waitFor(t, tm2, 2*time.Second, "Shift+Enter as CSI u after reattaching", screenHas(tm2, "^[[13;2u"))
}

// With the whole output still in the ring, the replay sets the kitty flags
// itself, so the saved ones must not be pushed again on top.
func TestModesNotDoubledWhenRingHasNotWrapped(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[>1u'; read x; printf '\033[<u'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the pushed flags", func() bool { return len(tm.Modes().Kitty) == 1 })
	saved := tm.Modes()
	tm.Detach()

	tm2, c2 := attach(t, sock, 80, 24, saved)
	if ringWrapped(c2) {
		t.Fatal("the holder says its ring has wrapped after a few bytes")
	}
	waitFor(t, tm2, 2*time.Second, "the replayed push", func() bool { return len(tm2.Modes().Kitty) > 0 })
	if k := tm2.Modes().Kitty; len(k) != 1 {
		t.Fatalf("kitty stack after reattaching = %v, want one entry", k)
	}
	typeText(tm2, "go")
	tm2.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm2, 2*time.Second, "the program's single pop to turn the flags off", func() bool {
		return len(tm2.Modes().Kitty) == 0
	})
}

// Once the ring has wrapped the saved flags are restored, but a push that is
// still in the replay must not be stacked on top of them.
func TestModesNotDoubledWhenPushIsInWrappedReplay(t *testing.T) {
	script := `yes 0123456789012345678901234567890123456789012345678901234567890123456789 | head -c 9437184; printf '\033[>1u'; echo; echo DO''NE; read x; printf '\033[<u'; exec cat -v`
	sock := startHolder(t, 80, 24, "sh", "-c", script)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 60*time.Second, "the end of the output", screenHas(tm, "DONE"))
	saved := tm.Modes()
	if len(saved.Kitty) != 1 {
		t.Fatalf("saved kitty stack = %v, want one entry", saved.Kitty)
	}
	tm.Detach()

	tm2, c2 := attach(t, sock, 80, 24, saved)
	if !ringWrapped(c2) {
		t.Fatal("the holder says its ring has not wrapped after 9 MB")
	}
	waitFor(t, tm2, 60*time.Second, "the replay", screenHas(tm2, "DONE"))
	if k := tm2.Modes().Kitty; len(k) != 1 {
		t.Fatalf("kitty stack after reattaching = %v, want one entry", k)
	}
	typeText(tm2, "go")
	tm2.SendKey(uv.Key{Code: uv.KeyEnter})
	waitFor(t, tm2, 2*time.Second, "the program's single pop to turn the flags off", func() bool {
		return len(tm2.Modes().Kitty) == 0
	})
}

func TestHistoryFillsOnScroll(t *testing.T) {
	sock := startHolder(t, 40, 10, "seq", "1", "200")
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 2*time.Second, "200 lines", screenHas(tm, "200"))
	if n := tm.HistoryLen(); n < 180 {
		t.Fatalf("HistoryLen() = %d, want at least 180", n)
	}
	if first := ansi.Strip(tm.History(0, 1)[0]); !strings.Contains(first, "1") {
		t.Fatalf("History(0,1)[0] = %q, want it to contain 1", first)
	}
}

func TestPlainLinesWrapped(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c", `printf '%090d\n' 0; exec cat`)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the long line", func() bool {
		_, cur, _ := tm.Screen()
		return cur.Y >= 3
	})
	got := tm.PlainLines(tm.HistoryLen(), 3)
	want := []bool{true, true, false}
	for i, w := range want {
		if got[i].Wrapped != w {
			t.Fatalf("row %d Wrapped = %v, want %v (rows %+v)", i, got[i].Wrapped, w, got)
		}
	}
	if got[2].Text != strings.Repeat("0", 10) {
		t.Fatalf("row 2 = %q, want ten zeros", got[2].Text)
	}
}

func TestWideCharacterWrapsWhole(t *testing.T) {
	sock := startHolder(t, 40, 10, "sh", "-c", `printf '%039d\360\237\230\200z\n' 0; exec cat`)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the emoji", screenHas(tm, "z"))
	rows := tm.PlainLines(tm.HistoryLen(), 2)
	if rows[0].Text != strings.Repeat("0", 39) {
		t.Fatalf("row 0 = %q, want 39 zeros", rows[0].Text)
	}
	if rows[1].Text != "😀z" {
		t.Fatalf("row 1 = %q, want the emoji whole at its start", rows[1].Text)
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if c := tm.emu.CellAt(0, 1); c == nil || c.Content != "😀" || c.Width != 2 {
		t.Fatalf("cell (0,1) = %+v, want the emoji two cells wide", c)
	}
	if c := tm.emu.CellAt(2, 1); c == nil || c.Content != "z" {
		t.Fatalf("cell (2,1) = %+v, want z straight after the emoji", c)
	}
}

func TestWheelAltScreenSendsArrows(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?1049h'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the alternate screen", tm.WantsWheel)
	if !tm.Modes().AltScreen {
		t.Fatal("Modes().AltScreen = false on the alternate screen")
	}
	tm.Wheel(true, 1, 1, 0)
	waitFor(t, tm, 2*time.Second, "three Up arrows", screenHas(tm, "^[[A^[[A^[[A"))
}

func TestWheelMouseTrackingSendsWheel(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", `printf '\033[?1000h\033[?1006h'; exec cat -v`)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "mouse tracking", tm.WantsWheel)
	if m := tm.Modes().Mouse; len(m) != 2 || m[0] != 1000 || m[1] != 1006 {
		t.Fatalf("Modes().Mouse = %v, want [1000 1006]", m)
	}
	tm.Wheel(false, 4, 2, 0)
	waitFor(t, tm, 2*time.Second, "an SGR wheel-down report", screenHas(tm, "^[[<65;5;3M"))
}

func TestWheelMainScreenNotWanted(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the prompt", screenHas(tm, "$"))
	if tm.WantsWheel() {
		t.Fatal("WantsWheel() = true for a plain shell")
	}
}

func TestExitCode(t *testing.T) {
	sock := startHolder(t, 80, 24, "sh", "-c", "sleep 0.2; exit 3")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	select {
	case code := <-tm.Exited():
		if code != 3 {
			t.Fatalf("exit code = %d, want 3", code)
		}
	case <-tm.Detached():
		t.Fatal("Detached before Exit")
	case <-time.After(5 * time.Second):
		t.Fatal("no Exit")
	}
}

func TestInfo(t *testing.T) {
	sock := startHolder(t, 80, 24, "/bin/sh")
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the prompt", screenHas(tm, "$"))
	// A busy machine can still make the first answer miss the 1 s wait; it
	// is kept when it comes, so ask again.
	var pid int
	var name, cwd string
	for deadline := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(deadline); {
		pid, name, cwd = tm.Info()
	}
	if pid <= 0 || name != "sh" || cwd == "" {
		t.Fatalf("Info() = %d, %q, %q; want the shell's pid, sh and its folder", pid, name, cwd)
	}
}

// slowHolder listens on a short temp socket as a holder whose Info answers
// take delay. It returns the socket path.
func slowHolder(t *testing.T, delay time.Duration) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		defer nc.Close()
		var wmu sync.Mutex
		send := func(typ byte, p []byte) {
			wmu.Lock()
			defer wmu.Unlock()
			holder.WriteFrame(nc, typ, p)
		}
		send(holder.Hello, []byte(`{"version":1,"pid":41,"started":"2026-12-03T10:00:00Z","wrapped":false}`))
		send(holder.Output, nil)
		for {
			typ, _, err := holder.ReadFrame(nc)
			if err != nil {
				return
			}
			if typ == holder.InfoRequest {
				go func() {
					time.Sleep(delay)
					send(holder.Info, []byte(`{"pid":42,"name":"sleep","cwd":"/tmp"}`))
				}()
			}
		}
	}()
	return sock
}

// An answer that comes after Info stopped waiting is still kept, so a holder
// slower than the timeout is never stuck reporting nothing.
func TestInfoKeepsAnAnswerThatCameLate(t *testing.T) {
	sock := slowHolder(t, infoTimeout+500*time.Millisecond)
	tm, _ := attach(t, sock, 80, 24, store.Modes{})
	if pid, _, _ := tm.Info(); pid != 0 {
		t.Fatalf("Info() pid %d before any answer came, want 0", pid)
	}
	time.Sleep(time.Second)
	if pid, name, cwd := tm.Info(); pid != 42 || name != "sleep" || cwd != "/tmp" {
		t.Fatalf("Info() = %d, %q, %q after the late answer came; want 42, sleep, /tmp", pid, name, cwd)
	}
}

func ringWrapped(c *holder.Conn) bool {
	w := c.Hello().Wrapped
	return w == nil || *w
}

// Wide and combined characters near the last column keep every later cell
// where it belongs, on screen and once scrolled into history.
func TestWideAndCombiningCharactersStayAligned(t *testing.T) {
	// Row A: 39 zeros then 中, which doesn't fit and wraps whole.
	// Row B: 38 zeros then e + U+0301 (one cell) then z in the last column.
	script := `printf '%039d\344\270\255a\n' 0; printf '%038de\314\201z\n' 0; seq 1 20; exec cat`
	sock := startHolder(t, 40, 10, "sh", "-c", script)
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 2*time.Second, "the numbers", screenHas(tm, "20"))
	if tm.HistoryLen() < 4 {
		t.Fatalf("HistoryLen() = %d, want the test rows scrolled into history", tm.HistoryLen())
	}
	rows := tm.PlainLines(0, 3)
	want := []Plain{
		{Text: strings.Repeat("0", 39), Wrapped: false}, // the last column is left blank
		{Text: "中a"},
		{Text: strings.Repeat("0", 38) + "e\u0301z", Wrapped: true},
	}
	for i, w := range want {
		if rows[i].Text != w.Text || rows[i].Wrapped != w.Wrapped {
			t.Fatalf("history row %d = %+v, want %+v", i, rows[i], w)
		}
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	sb := tm.emu.Scrollback()
	if c := sb.CellAt(0, 1); c == nil || c.Content != "中" || c.Width != 2 {
		t.Fatalf("history cell (0,1) = %+v, want 中 two cells wide", c)
	}
	if c := sb.CellAt(2, 1); c == nil || c.Content != "a" {
		t.Fatalf("history cell (2,1) = %+v, want a straight after 中", c)
	}
	if c := sb.CellAt(38, 2); c == nil || c.Content != "e\u0301" || c.Width != 1 {
		t.Fatalf("history cell (38,2) = %+v, want e with its accent in one cell", c)
	}
	if c := sb.CellAt(39, 2); c == nil || c.Content != "z" {
		t.Fatalf("history cell (39,2) = %+v, want z in the last column", c)
	}
}

// Line numbers stay put once the history is full: 1500 lines through a
// 1000-line history drop the oldest, and View and HistoryPage say so.
func TestHistoryPageByLineNumber(t *testing.T) {
	sock := startHolder(t, 40, 10, "seq", "1", "1500")
	tm, _ := attach(t, sock, 40, 10, store.Modes{})
	waitFor(t, tm, 5*time.Second, "1500 lines", screenHas(tm, "1500"))
	v := tm.View()
	if v.History != 1000 || v.Dropped < 400 {
		t.Fatalf("View: history %d, dropped %d", v.History, v.Dropped)
	}
	// seq prints line n on line number n-1.
	p := tm.HistoryPage(1199, 2, false)
	if p.From != 1199 || len(p.Styled) != 2 || ansi.Strip(p.Styled[0]) != "1200" {
		t.Fatalf("styled page from %d: %q", p.From, p.Styled)
	}
	p = tm.HistoryPage(1199, 1, true)
	if p.Plain[0].Text != "1200" || p.Held != 1010 {
		t.Fatalf("plain page: %+v", p)
	}
	// Lines that have dropped off aren't there: a page that starts among
	// them gives only the rows from the oldest one held.
	if p := tm.HistoryPage(0, 1, true); p.From != v.Dropped || len(p.Plain) != 0 {
		t.Fatalf("a dropped line: %+v", p)
	}
	if p := tm.HistoryPage(v.Dropped-1, 2, true); p.From != v.Dropped || len(p.Plain) != 1 || p.Plain[0].Text != strconv.Itoa(v.Dropped+1) {
		t.Fatalf("a page across the oldest line: %+v", p)
	}
	if first := strings.TrimSpace(ansi.Strip(v.Lines[0])); first != strconv.Itoa(v.Dropped+v.History+1) {
		t.Fatalf("screen row 0 %q is not line %d", first, v.Dropped+v.History)
	}
}
