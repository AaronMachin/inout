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

func TestConnectSwapsAnOldServerWithoutTouchingTabs(t *testing.T) {
	setup(t)
	oldBin, err := build(binDir, "old")
	if err != nil {
		t.Fatal(err)
	}
	newBin, err := build(binDir, "new")
	if err != nil {
		t.Fatal(err)
	}
	// An old server, started by hand, with a tab running sleep.
	t.Setenv("INOUT_BIN", oldBin)
	srv := exec.Command(oldBin, "server")
	srv.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	go srv.Wait()
	old, err := dialHello(ctx(t))
	for i := 0; err != nil && i < 100; i++ {
		time.Sleep(50 * time.Millisecond)
		old, err = dialHello(ctx(t))
	}
	if err != nil {
		t.Fatal(err)
	}
	if old.build != "old" {
		t.Fatalf("server build %q, want old", old.build)
	}
	old.Send(protocol.Message{Type: protocol.TypeNew, Kind: "command", Argv: []string{"sleep", "3071"}, Cwd: os.TempDir()})
	var before int
	for i := 0; i < 100 && before == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		before = sleepPid("3071")
	}
	if before == 0 {
		t.Fatal("the tab's sleep never started")
	}
	old.Close()

	// This app is the new build.
	t.Setenv("INOUT_BIN", newBin)
	was := version.Version
	version.Version = "new"
	defer func() { version.Version = was }()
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
	// And the server now answering is the new one.
	again, err := dialHello(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.build != "new" {
		t.Errorf("server build %q, want new", again.build)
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
