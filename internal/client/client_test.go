package client

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/version"
)

// build compiles inout with the given version into dir and returns its path.
func build(dir, ver string) (string, error) {
	bin := filepath.Join(dir, "inout-"+ver)
	ld := "-X github.com/AaronMachin/inout/internal/version.Version=" + ver
	out, err := exec.Command("go", "build", "-ldflags", ld, "-o", bin, "github.com/AaronMachin/inout/cmd/inout").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build: %v\n%s", err, out)
	}
	return bin, nil
}

var binDir string

// TestMain builds inout once, for INOUT_BIN, unless INOUT_BIN is already set.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "iobin")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	binDir = dir
	if os.Getenv("INOUT_BIN") == "" {
		bin, err := build(dir, "dev")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Setenv("INOUT_BIN", bin)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// setup gives the test its own short config and state folder and, when the
// test ends, shuts down whatever server is left and kills its holders.
func setup(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("INOUT_STATE_DIR", dir)
	t.Setenv("INOUT_CONFIG_DIR", dir)
	t.Cleanup(func() {
		shutdown()
		exec.Command("pkill", "-KILL", "-f", dir+"/").Run()
		os.RemoveAll(dir)
	})
	return dir
}

// shutdown asks a running server to close every tab and exit.
func shutdown() {
	nc, err := net.DialTimeout("unix", paths.Socket(), time.Second)
	if err != nil {
		return
	}
	defer nc.Close()
	enc := protocol.NewEncoder(nc)
	enc.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version})
	enc.Send(protocol.Message{Type: protocol.TypeShutdown})
	nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	dec := protocol.NewDecoder(nc)
	for {
		if _, err := dec.Next(); err != nil {
			return
		}
	}
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return c
}

// next returns the next message of the type, failing if none comes.
func next(t *testing.T, c *Conn, typ string) protocol.Message {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-c.Messages():
			if !ok {
				t.Fatalf("connection closed waiting for %s", typ)
			}
			if m.Type == typ {
				return m
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s", typ)
		}
	}
}

func TestConnectStartsAServer(t *testing.T) {
	setup(t)
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next(t, c, protocol.TypeTabs) // the first thing the server sends after welcome
	if _, err := os.Stat(paths.ServerLog()); err != nil {
		t.Errorf("the server's log isn't there: %v", err)
	}
}

func TestConnectReplacesAStaleSocket(t *testing.T) {
	setup(t)
	// A socket file nothing listens on, as a crashed server leaves.
	ln, err := net.Listen("unix", paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if _, err := os.Stat(paths.Socket()); err != nil {
		t.Fatal("the stale socket isn't there")
	}
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	next(t, c, protocol.TypeTabs)
}

func TestTwoConnectsShareOneServer(t *testing.T) {
	setup(t)
	type result struct {
		c   *Conn
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { c, err := Connect(ctx(t)); results <- result{c, err} }()
	}
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		defer r.c.Close()
	}
	out, _ := exec.Command("pgrep", "-f", "^"+os.Getenv("INOUT_BIN")+" server$").Output()
	if n := len(strings.Fields(string(out))); n != 1 {
		t.Errorf("%d servers running, want 1", n)
	}
}

func TestMessagesCloseWhenTheServerGoes(t *testing.T) {
	setup(t)
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Send(protocol.Message{Type: protocol.TypeShutdown})
	timeout := time.After(10 * time.Second)
	for {
		select {
		case _, ok := <-c.Messages():
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("Messages never closed")
		}
	}
}

// sleepPid is the pid of the program running `sleep n`, or 0.
func sleepPid(n string) int {
	out, _ := exec.Command("pgrep", "-f", "^sleep "+n+"$").Output()
	var pid int
	fmt.Sscan(string(out), &pid)
	return pid
}

// startServerBy starts `bin server` by hand, as a window of that build would,
// and returns a connection to it.
func startServerBy(t *testing.T, bin string) *Conn {
	t.Helper()
	t.Setenv("INOUT_BIN", bin)
	srv := exec.Command(bin, "server")
	srv.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	go srv.Wait()
	c, err := dialHello(ctx(t))
	for i := 0; err != nil && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
		c, err = dialHello(ctx(t))
	}
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// openSleepTab opens a tab running sleep n and returns the sleep's pid.
func openSleepTab(t *testing.T, c *Conn, n string) int {
	t.Helper()
	c.Send(protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", n}, Cwd: os.TempDir()})
	for i := 0; i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
		if pid := sleepPid(n); pid != 0 {
			return pid
		}
	}
	t.Fatal("the tab's sleep never started")
	return 0
}

func setBuild(t *testing.T, v string) {
	was := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = was })
}

// swapKeepsTab opens a tab on an old server, waits settle, then connects as
// the new build: the tab must be there, with the same program running.
func swapKeepsTab(t *testing.T, settle time.Duration) {
	setup(t)
	oldBin, err := build(binDir, "old")
	if err != nil {
		t.Fatal(err)
	}
	newBin, err := build(binDir, "new")
	if err != nil {
		t.Fatal(err)
	}
	old := startServerBy(t, oldBin)
	if old.build != "old" {
		t.Fatalf("server build %q, want old", old.build)
	}
	before := openSleepTab(t, old, "3071")
	old.Close()
	time.Sleep(settle)

	t.Setenv("INOUT_BIN", newBin)
	setBuild(t, "new")
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tabs := next(t, c, protocol.TypeTabs)
	if len(tabs.Tabs) != 1 || !tabs.Tabs[0].Running {
		t.Errorf("tabs after the swap: %+v", tabs.Tabs)
	}
	if after := sleepPid("3071"); after != before {
		t.Errorf("the tab's program had pid %d, now %d", before, after)
	}
	again, err := dialHello(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.build != "new" {
		t.Errorf("server build %q, want new", again.build)
	}
}

func TestConnectSwapsAnOldServerWithoutTouchingTabs(t *testing.T) {
	swapKeepsTab(t, 500*time.Millisecond)
}

// The swap comes straight after the tab opens, before anything has had time
// to save it by itself.
func TestSwapRightAfterANewTabKeepsIt(t *testing.T) { swapKeepsTab(t, 0) }

func TestOlderAppUsesTheNewerServer(t *testing.T) {
	setup(t)
	newBin, err := build(binDir, "new")
	if err != nil {
		t.Fatal(err)
	}
	srv := startServerBy(t, newBin) // INOUT_BIN is now the newly installed binary
	pid := openSleepTab(t, srv, "3072")
	srv.Close()

	setBuild(t, "old") // this window is still the old build
	c, err := Connect(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.build != "new" {
		t.Errorf("connected to build %q, want the running server, new", c.build)
	}
	next(t, c, protocol.TypeTabs)
	if after := sleepPid("3072"); after != pid {
		t.Errorf("the tab's program had pid %d, now %d", pid, after)
	}
}

func TestConnectWithACancelledContextStartsNothing(t *testing.T) {
	setup(t)
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Connect(c); err == nil {
		t.Fatal("Connect succeeded with a cancelled context")
	}
	if _, err := os.Stat(paths.ServerLog()); err == nil {
		t.Error("a server was started")
	}
}

func TestRestartWithNoServer(t *testing.T) {
	setup(t)
	running, err := Restart(ctx(t))
	if err != nil || running {
		t.Fatalf("Restart = %v, %v; want false, nil", running, err)
	}
	if _, err := os.Stat(paths.Socket()); err == nil {
		t.Error("Restart started a server")
	}
}

// TestRestartWithAWindowThatReconnectsAtOnce: a window that calls Connect
// the moment its server goes starts a successor straight away; Restart must
// still see its own server stop.
func TestRestartWithAWindowThatReconnectsAtOnce(t *testing.T) {
	for i := range 3 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			setup(t)
			window, err := Connect(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			reconnected := make(chan *Conn, 1)
			go func() {
				for range window.Messages() {
				}
				c, err := Connect(ctx(t)) // no pause
				if err != nil {
					t.Error(err)
				}
				reconnected <- c
			}()
			running, err := Restart(ctx(t))
			if err != nil || !running {
				t.Fatalf("Restart = %v, %v; want true, nil", running, err)
			}
			select {
			case c := <-reconnected:
				if c != nil {
					c.Close()
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the window never reconnected")
			}
		})
	}
}
