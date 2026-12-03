package holder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// shortDir returns a temp dir short enough for a Unix socket path on macOS.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// baseEnv is what a server would pass, including values inherited from a
// parent tab that the holder must replace.
func baseEnv(home string) []string {
	return []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + home,
		"INOUT_TAB_ID=parent-tab", "INOUT_SOCKET=/parent/inout.sock"}
}

type running struct {
	opts     Options
	finished chan struct{} // closed when Run returns
	err      error         // what Run returned, once finished is closed
}

// start runs a holder in this process and stops its program when the test ends.
func start(t *testing.T, cwd string, argv ...string) *running {
	t.Helper()
	dir := shortDir(t)
	if cwd == "" {
		cwd = dir
	}
	o := Options{
		ID: "t1", Argv: argv, Cwd: cwd, Env: baseEnv(dir), Cols: 80, Rows: 24,
		Socket: filepath.Join(dir, "h.sock"), ServerSocket: filepath.Join(dir, "server.sock"),
		ExitFile: filepath.Join(dir, "h.exit"),
	}
	r := &running{opts: o, finished: make(chan struct{})}
	go func() { r.err = Run(o); close(r.finished) }()
	waitFor(t, func() bool {
		select {
		case <-r.finished:
			return true // a program that exits at once may remove its socket before we look
		default:
		}
		_, err := os.Stat(o.Socket)
		return err == nil
	}, "socket to appear")
	t.Cleanup(func() {
		if c, err := Dial(o.Socket); err == nil {
			syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
			c.Close()
		}
		select {
		case <-r.finished:
		case <-time.After(5 * time.Second):
			t.Error("holder did not stop")
		}
	})
	return r
}

func waitFor(t *testing.T, ok func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func dial(t *testing.T, socket string) *Conn {
	t.Helper()
	c, err := Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// nextOutput returns the payload of the next Output frame.
func nextOutput(t *testing.T, c *Conn) []byte {
	t.Helper()
	for {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				t.Fatal("connection closed")
			}
			if f.Type == Output {
				return f.Payload
			}
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for output")
		}
	}
}

// readUntil collects Output until it contains want.
func readUntil(t *testing.T, c *Conn, want string) string {
	t.Helper()
	var got bytes.Buffer
	for !strings.Contains(got.String(), want) {
		got.Write(nextOutput(t, c))
	}
	return got.String()
}

func TestReplayOnConnect(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo one; sleep 5")
	time.Sleep(200 * time.Millisecond)
	c := dial(t, r.opts.Socket)
	if c.Hello().Version != WireVersion || c.Hello().PID == 0 ||
		c.Hello().Wrapped == nil || *c.Hello().Wrapped {
		t.Fatalf("hello: %+v", c.Hello())
	}
	if got := nextOutput(t, c); !strings.Contains(string(got), "one") {
		t.Fatalf("first output %q has no 'one'", got)
	}
}

func TestHelloSaysWhenTheRingHasWrapped(t *testing.T) {
	dir := shortDir(t)
	done := filepath.Join(dir, "done")
	r := start(t, dir, "sh", "-c", "head -c 9437184 /dev/zero; touch done; sleep 30")
	waitFor(t, func() bool { _, err := os.Stat(done); return err == nil }, "9 MB of output")
	time.Sleep(200 * time.Millisecond) // let the pump take the last of it
	c := dial(t, r.opts.Socket)
	if w := c.Hello().Wrapped; w == nil || !*w {
		t.Fatalf("hello after 9 MB into an 8 MB ring: %+v, want Wrapped", c.Hello())
	}
}

func TestOutputWhileNobodyConnected(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo two; sleep 0.6; echo three; sleep 5")
	time.Sleep(300 * time.Millisecond)
	c := dial(t, r.opts.Socket)
	if got := nextOutput(t, c); !strings.Contains(string(got), "two") {
		t.Fatalf("replay %q has no 'two'", got)
	}
	c.Close()
	time.Sleep(600 * time.Millisecond)
	c = dial(t, r.opts.Socket)
	if got := string(nextOutput(t, c)); !strings.Contains(got, "two") || !strings.Contains(got, "three") {
		t.Fatalf("replay after a gap %q is missing output", got)
	}
}

func TestReconnectReplacesOld(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo old; sleep 5")
	time.Sleep(200 * time.Millisecond)
	first := dial(t, r.opts.Socket)
	nextOutput(t, first)
	second := dial(t, r.opts.Socket)
	if got := nextOutput(t, second); !strings.Contains(string(got), "old") {
		t.Fatalf("second replay %q has no 'old'", got)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-first.Frames():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("first connection was not closed")
		}
	}
}

func TestInputAndResize(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Input, []byte("echo h''i\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "hi\r\n")
	size, _ := json.Marshal(map[string]int{"cols": 50, "rows": 12})
	if err := c.Send(Resize, size); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Input, []byte("stty size\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "12 50")
}

// A server that connects after a resize is told the pty's size, so it can
// rebuild the screen at the size the program drew for.
func TestHelloSaysThePtySize(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if h := c.Hello(); h.Cols != 80 || h.Rows != 24 {
		t.Fatalf("hello %+v, want 80x24", h)
	}
	size, _ := json.Marshal(map[string]int{"cols": 120, "rows": 30})
	if err := c.Send(Resize, size); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Input, []byte("stty size\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, c, "30 120")
	c = dial(t, r.opts.Socket)
	if h := c.Hello(); h.Cols != 120 || h.Rows != 30 {
		t.Fatalf("hello after a resize %+v, want 120x30", h)
	}
}

func TestProgramEnvironment(t *testing.T) {
	r := start(t, "", "sh", "-c", `echo "[$TERM][$COLORTERM][$HOME][$INOUT_TAB_ID][$INOUT_SOCKET]"; sleep 5`)
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "[xterm-256color][truecolor]["+filepath.Dir(r.opts.Socket)+"][t1]["+r.opts.ServerSocket+"]")
}

func TestProgramEnvironmentRules(t *testing.T) {
	got := programEnv([]string{"TERM=dumb", "NVIM=/tmp/n", "INOUT_SOCKET=/old.sock", "FLOATTERM_TAB_ID=3",
		"COLORTERM=no", "KEEP=1", "INOUT_TAB_ID=parent"}, "t2", "/s/inout.sock")
	want := []string{"KEEP=1", "TERM=xterm-256color", "COLORTERM=truecolor", "INOUT_TAB_ID=t2", "INOUT_SOCKET=/s/inout.sock"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Review Focus 2: a program exits while no server is connected.
func TestExitWithNobodyConnected(t *testing.T) {
	r := start(t, "", "sh", "-c", "exit 4")
	select {
	case <-r.finished:
		if r.err != nil {
			t.Fatal(r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("holder did not stop")
	}
	b, err := os.ReadFile(r.opts.ExitFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(b)) != `{"code":4}` {
		t.Fatalf("exit file is %q", b)
	}
	if _, err := os.Stat(r.opts.Socket); !os.IsNotExist(err) {
		t.Fatalf("socket still there: %v", err)
	}
}

func TestExitWithServerConnected(t *testing.T) {
	r := start(t, "", "sh", "-c", "sleep 0.3; exit 7")
	c := dial(t, r.opts.Socket)
	for f := range c.Frames() {
		if f.Type == Exit {
			if string(f.Payload) != `{"code":7}` {
				t.Fatalf("exit frame %q", f.Payload)
			}
			return
		}
	}
	t.Fatal("no Exit frame before the connection closed")
}

func TestCloseHangsUpProgram(t *testing.T) {
	r := start(t, "", "sh")
	c := dial(t, r.opts.Socket)
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.finished:
	case <-time.After(10 * time.Second):
		t.Fatal("program was not hung up")
	}
}

// Review Focus 4: a burst of output with no server reading it.
func TestBurstWithNobodyReading(t *testing.T) {
	dir := shortDir(t)
	big := bytes.Repeat([]byte("0123456789abcdefghijklmnopqrstuvwxyz"), 5*1024*1024/36+1)[:5*1024*1024]
	if err := os.WriteFile(filepath.Join(dir, "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, dir, "sh", "-c", "cat big; touch done; sleep 30")
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "done")); return err == nil }, "cat to finish")
	c := dial(t, r.opts.Socket)
	if got := nextOutput(t, c); !bytes.Equal(got, big) {
		t.Fatalf("replay is %d bytes, want all %d", len(got), len(big))
	}
}

func TestInfo(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh")
	c := dial(t, r.opts.Socket)
	want, _ := filepath.EvalSymlinks(dir)
	info := requestInfo(t, c)
	if info.Name != "sh" || info.Cwd != want || info.PID != c.Hello().PID {
		t.Fatalf("info %+v, want sh in %s", info, want)
	}
	// The foreground process, not the shell, once the shell runs something.
	if err := c.Send(Input, []byte("sleep 30\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		info = requestInfo(t, c)
		return info.Name == "sleep"
	}, "sleep to be in the foreground")
	if info.Cwd != want || info.PID == c.Hello().PID {
		t.Fatalf("info %+v, want sleep's own process group in %s", info, want)
	}
}

// Info is answered straight away, without running ps or lsof, so a server
// asking several holders at once gets every answer inside its timeout.
func TestInfoIsQuick(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh")
	c := dial(t, r.opts.Socket)
	want, _ := filepath.EvalSymlinks(dir)
	for range 5 {
		at := time.Now()
		info := requestInfo(t, c)
		if took := time.Since(at); took > 100*time.Millisecond {
			t.Fatalf("info took %v, want well under 100ms", took)
		}
		if info.Name != "sh" || info.Cwd != want {
			t.Fatalf("info %+v, want sh in %s", info, want)
		}
	}
}

// When the kernel can't say a process's folder, lsof is run for it, but one
// at a time, and its answer is reused rather than asked for again.
func TestFolderFallsBackToOneLsofAtATime(t *testing.T) {
	oldProc, oldLsof := procCwd, lsofCwd
	t.Cleanup(func() { procCwd, lsofCwd = oldProc, oldLsof })
	procCwd = func(int) (string, error) { return "", errors.New("no answer") }
	var runs atomic.Int32
	release := make(chan struct{})
	lsofCwd = func(pid int) string {
		runs.Add(1)
		<-release
		return "/folder"
	}
	var cc cwdCache
	first := make(chan string)
	go func() { first <- cc.of(7) }()
	waitFor(t, func() bool { return runs.Load() == 1 }, "lsof to start")
	if got := cc.of(7); got != "" {
		t.Fatalf("folder while lsof runs = %q, want none yet", got)
	}
	close(release)
	if got := <-first; got != "/folder" {
		t.Fatalf("folder from lsof = %q", got)
	}
	if got := cc.of(7); got != "/folder" || runs.Load() != 1 {
		t.Fatalf("folder asked again = %q after %d lsof runs, want /folder from the one run", got, runs.Load())
	}
}

type infoReply struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

func requestInfo(t *testing.T, c *Conn) infoReply {
	t.Helper()
	if err := c.Send(InfoRequest, nil); err != nil {
		t.Fatal(err)
	}
	for f := range c.Frames() {
		if f.Type != Info {
			continue
		}
		var info infoReply
		if err := json.Unmarshal(f.Payload, &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	t.Fatal("no Info frame")
	return infoReply{}
}

// A server that stays connected but stops reading must not freeze the program.
func TestStuckServerIsDropped(t *testing.T) {
	old := sendTimeout
	sendTimeout = 500 * time.Millisecond
	t.Cleanup(func() { sendTimeout = old })
	dir := shortDir(t)
	big := bytes.Repeat([]byte("0123456789abcdefghijklmnopqrstuvwxyz"), 5*1024*1024/36+1)[:5*1024*1024]
	if err := os.WriteFile(filepath.Join(dir, "big"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	r := start(t, dir, "sh", "-c", "sleep 0.3; cat big; touch done; sleep 30")
	dial(t, r.opts.Socket) // never reads Frames()
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "done")); return err == nil }, "cat to finish")
	c := dial(t, r.opts.Socket)
	if got := nextOutput(t, c); !bytes.Equal(got, big) {
		t.Fatalf("replay is %d bytes, want all %d", len(got), len(big))
	}
}

// A program that stops reading input must not hold up Close.
func TestCloseWhileInputIsStuck(t *testing.T) {
	dir := shortDir(t)
	r := start(t, dir, "sh", "-c", "stty raw -echo; touch ready; sleep 30")
	c := dial(t, r.opts.Socket)
	waitFor(t, func() bool { _, err := os.Stat(filepath.Join(dir, "ready")); return err == nil }, "raw mode")
	chunk := bytes.Repeat([]byte("x"), 64<<10)
	for range 200 {
		if err := c.Send(Input, chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("program was not hung up within 2 s")
	}
}

func TestRefusesLiveSocket(t *testing.T) {
	r := start(t, "", "sh", "-c", "echo first; sleep 5")
	o := r.opts
	o.ExitFile = o.ExitFile + "2"
	if err := Run(o); err == nil {
		t.Fatal("a second holder started on a live socket")
	}
	c := dial(t, r.opts.Socket)
	readUntil(t, c, "first")
}

func TestStartFailureWritesExitFile(t *testing.T) {
	dir := shortDir(t)
	o := Options{ID: "t1", Argv: []string{"/nonexistent/program"}, Cwd: dir, Env: baseEnv(dir),
		Socket: filepath.Join(dir, "h.sock"), ExitFile: filepath.Join(dir, "h.exit")}
	if err := Run(o); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(o.ExitFile); strings.TrimSpace(string(b)) != `{"code":127}` {
		t.Fatalf("exit file is %q", b)
	}
	if _, err := os.Stat(o.Socket); !os.IsNotExist(err) {
		t.Fatalf("socket still there: %v", err)
	}
}

func TestSurvivesParentExit(t *testing.T) {
	dir := shortDir(t)
	bin := filepath.Join(dir, "inout")
	build := exec.Command("go", "build", "-o", bin, "github.com/AaronMachin/inout/cmd/inout")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	state := filepath.Join(dir, "s")
	parent := exec.Command("sh", "-c", `"$0" hold --id p1 --cols 80 --rows 24 --cwd "$1" -- sh -c 'echo alive; sleep 30' >/dev/null 2>&1 &`, bin, dir)
	parent.Env = append(os.Environ(), "INOUT_STATE_DIR="+state)
	if out, err := parent.CombinedOutput(); err != nil {
		t.Fatalf("parent: %v\n%s", err, out)
	}
	socket := filepath.Join(state, "holders", "p1.sock")
	waitFor(t, func() bool { _, err := os.Stat(socket); return err == nil }, "holder socket")
	time.Sleep(200 * time.Millisecond)
	c := dial(t, socket)
	defer syscall.Kill(-c.Hello().PID, syscall.SIGKILL)
	readUntil(t, c, "alive")
	if err := c.Send(Close, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, err := os.Stat(socket); return os.IsNotExist(err) }, "holder to stop")
}

// Ruling H: an older connection that finishes attaching after a newer one is
// closed, and the newer one stays attached.
func TestNewestAcceptedWins(t *testing.T) {
	t.Cleanup(func() { beforeAttach = nil }) // runs after the holder below has stopped
	beforeAttach = func(seq uint64) {
		if seq == 1 {
			time.Sleep(300 * time.Millisecond)
		}
	}
	r := start(t, "", "sh")
	older := make(chan error, 1)
	go func() {
		c, err := Dial(r.opts.Socket)
		if err == nil {
			c.Close()
		}
		older <- err
	}()
	time.Sleep(100 * time.Millisecond) // the first connection is accepted first
	newer := dial(t, r.opts.Socket)
	nextOutput(t, newer) // replay
	if err := <-older; err == nil {
		t.Fatal("the older connection attached after the newer one")
	}
	if err := newer.Send(Input, []byte("echo st''ill\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, newer, "still\r\n")
}
