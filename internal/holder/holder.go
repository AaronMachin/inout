package holder

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// ringSize is how much recent output a holder keeps for replay.
const ringSize = 8 << 20

// inputQueue is how many Input frames wait for the program before more are dropped.
const inputQueue = 64

// sendTimeout is how long one write to a server may take before the holder
// drops that server. What it missed is in the ring for the next replay.
var sendTimeout = 10 * time.Second

// Options says what a holder runs and where it listens.
type Options struct {
	ID           string
	Argv         []string
	Cwd          string
	Env          []string // base environment; programEnv's rules are applied on top
	Cols, Rows   int
	Socket       string // where this holder listens
	ServerSocket string // the server's socket, given to the program as INOUT_SOCKET
	ExitFile     string
}

type holder struct {
	ptmx  *os.File
	pid   int
	hello HelloInfo // sent on attach, with Wrapped filled in then

	mu     sync.Mutex
	ring   *Ring
	client *client
	exited bool
	newest uint64 // seq of the newest connection that has attached

	cwds cwdCache
}

type client struct {
	conn  net.Conn
	wmu   sync.Mutex  // keeps the replay ahead of live output
	input chan []byte // Input frames waiting to be written to the pty
}

// send writes one frame, giving up after sendTimeout.
func (c *client) send(t byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.write(t, p)
}

// write is send without the lock, for callers that already hold wmu.
func (c *client) write(t byte, p []byte) error {
	c.conn.SetWriteDeadline(time.Now().Add(sendTimeout))
	return WriteFrame(c.conn, t, p)
}

// programEnv drops what the program must not inherit, then sets the terminal
// type and which tab and server the program belongs to.
func programEnv(base []string, id, serverSocket string) []string {
	out := make([]string, 0, len(base)+4)
	for _, kv := range base {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "TERM", "COLORTERM", "FLOATTERM_TAB_ID", "NVIM", "INOUT_TAB_ID", "INOUT_SOCKET":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor",
		"INOUT_TAB_ID="+id, "INOUT_SOCKET="+serverSocket)
}

// Run starts the program in a pty, serves it on o.Socket and returns once the
// program has exited and its exit code is in o.ExitFile.
func Run(o Options) error {
	if len(o.Argv) == 0 {
		return errors.New("no program to run")
	}
	if o.Cols <= 0 || o.Rows <= 0 {
		o.Cols, o.Rows = 80, 24
	}
	// A socket that answers belongs to a live holder; replacing it would orphan that tab.
	if nc, err := net.DialTimeout("unix", o.Socket, time.Second); err == nil {
		nc.Close()
		return fmt.Errorf("a holder is already serving %s", o.Socket)
	}
	os.Remove(o.Socket)
	ln, err := net.Listen("unix", o.Socket)
	if err != nil {
		return err
	}
	defer os.Remove(o.Socket)
	defer ln.Close()

	cmd := exec.Command(o.Argv[0], o.Argv[1:]...)
	cmd.Dir = o.Cwd
	cmd.Env = programEnv(o.Env, o.ID, o.ServerSocket)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(o.Cols), Rows: uint16(o.Rows)})
	if err != nil {
		writeExitFile(o.ExitFile, []byte(`{"code":127}`)) // as a shell reports a program it can't run
		return err
	}
	defer ptmx.Close()
	h := &holder{ptmx: ptmx, pid: cmd.Process.Pid, ring: NewRing(ringSize)}
	h.hello = HelloInfo{Version: WireVersion, PID: h.pid, Started: time.Now().Truncate(time.Second)}

	drained := make(chan struct{})
	go h.pump(drained)
	go h.accept(ln)

	cmd.Wait()
	code := exitCode(cmd.ProcessState)
	// Let the last output reach the ring, unless something else still holds the pty open.
	select {
	case <-drained:
	case <-time.After(2 * time.Second):
	}
	result, _ := json.Marshal(struct {
		Code int `json:"code"`
	}{code})
	// The exit file comes first, so a server that gets Exit can clean it up.
	werr := writeExitFile(o.ExitFile, result)

	h.mu.Lock()
	h.exited = true
	c := h.client
	h.client = nil
	h.mu.Unlock()
	if c != nil {
		c.send(Exit, result)
		c.conn.Close()
	}
	return werr
}

// exitCode is the program's exit status, or 128+signal if a signal ended it.
func exitCode(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}

func writeExitFile(path string, data []byte) error {
	if path == "" {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// pump drains the pty whether or not a server is connected, so the program
// never blocks on a full pty. A server that reads slowly slows the program,
// and one that stops reading for sendTimeout is dropped.
func (h *holder) pump(done chan<- struct{}) {
	defer close(done)
	buf := make([]byte, 32<<10)
	for {
		n, err := h.ptmx.Read(buf)
		if n > 0 {
			h.mu.Lock()
			h.ring.Write(buf[:n])
			c := h.client
			h.mu.Unlock()
			if c != nil && c.send(Output, buf[:n]) != nil {
				h.drop(c)
			}
		}
		if err != nil {
			return
		}
	}
}

// beforeAttach lets tests delay one connection's attach. Nil outside tests.
var beforeAttach func(seq uint64)

func (h *holder) accept(ln net.Listener) {
	var seq uint64
	for {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		seq++
		go h.attach(nc, seq)
	}
}

// attach makes nc the one connected server, replacing any other, unless a
// connection accepted after it has already attached: then nc is closed.
func (h *holder) attach(nc net.Conn, seq uint64) {
	if beforeAttach != nil {
		beforeAttach(seq)
	}
	c := &client{conn: nc, input: make(chan []byte, inputQueue)}
	h.mu.Lock()
	if h.exited || seq < h.newest {
		h.mu.Unlock()
		nc.Close()
		return
	}
	h.newest = seq
	old := h.client
	h.client = c
	replay := h.ring.Bytes()
	hello := h.hello
	wrapped := h.ring.Wrapped()
	hello.Wrapped = &wrapped
	if sz, err := pty.GetsizeFull(h.ptmx); err == nil {
		hello.Cols, hello.Rows = int(sz.Cols), int(sz.Rows)
	}
	c.wmu.Lock()
	h.mu.Unlock()
	if old != nil {
		old.conn.Close()
	}
	helloJSON, _ := json.Marshal(hello)
	err := c.write(Hello, helloJSON)
	if err == nil {
		err = c.write(Output, replay)
	}
	c.wmu.Unlock()
	if err != nil {
		h.drop(c)
		return
	}
	go h.serve(c)
}

func (h *holder) drop(c *client) {
	h.mu.Lock()
	if h.client == c {
		h.client = nil
	}
	h.mu.Unlock()
	c.conn.Close()
}

// serve handles what one server sends; unknown frame types are ignored.
// Input goes through a queue so a program that stops reading can't hold up
// Close, Resize or InfoRequest.
func (h *holder) serve(c *client) {
	go func() {
		for p := range c.input {
			h.ptmx.Write(p)
		}
	}()
	defer close(c.input)
	defer h.drop(c)
	for {
		t, p, err := ReadFrame(c.conn)
		if err != nil {
			return
		}
		switch t {
		case Input:
			select {
			case c.input <- p:
			default:
				log.Printf("holder: the program is not reading input, dropped %d bytes", len(p))
			}
		case Resize:
			var sz struct {
				Cols int `json:"cols"`
				Rows int `json:"rows"`
			}
			if json.Unmarshal(p, &sz) == nil && sz.Cols > 0 && sz.Rows > 0 {
				pty.Setsize(h.ptmx, &pty.Winsize{Cols: uint16(sz.Cols), Rows: uint16(sz.Rows)})
			}
		case InfoRequest:
			go func() {
				if c.send(Info, h.info()) != nil {
					h.drop(c)
				}
			}()
		case Close:
			h.hangup()
		}
	}
}

// hangup sends SIGHUP as a terminal hangup would: to the program's session
// leader and the foreground process group.
func (h *holder) hangup() {
	syscall.Kill(-h.pid, syscall.SIGHUP)
	if fg, err := unix.IoctlGetInt(int(h.ptmx.Fd()), unix.TIOCGPGRP); err == nil && fg != h.pid {
		syscall.Kill(-fg, syscall.SIGHUP)
	}
}

// info describes the pty's foreground process: its pid, command name and
// folder. The pid comes from the pty and the name and folder from the
// kernel, so it answers at once; see procinfo_darwin.go.
func (h *holder) info() []byte {
	pid, err := unix.IoctlGetInt(int(h.ptmx.Fd()), unix.TIOCGPGRP)
	if err != nil || pid <= 0 {
		pid = h.pid
	}
	var info struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
		Cwd  string `json:"cwd"`
	}
	info.PID = pid
	info.Name = strings.TrimPrefix(processName(pid), "-")
	info.Cwd = h.cwds.of(pid)
	b, _ := json.Marshal(info)
	return b
}

// lsofEvery is how long a folder found by lsof is reused for the same pid.
const lsofEvery = 10 * time.Second

// cwdCache finds a process's folder. It asks the kernel, and only when that
// fails runs lsof, which takes about half a second and slows every other
// lsof running at the time: one at a time per holder, reused for lsofEvery.
type cwdCache struct {
	mu      sync.Mutex
	pid     int
	cwd     string
	at      time.Time
	running bool
}

// procCwd and lsofCwd are variables so tests can stand in for them.
var (
	procCwd = processCwd
	lsofCwd = lsofProcessCwd
)

// of is pid's folder, or "" when it isn't known yet. While lsof runs for
// another request, it answers with what it last found for pid.
func (cc *cwdCache) of(pid int) string {
	if cwd, err := procCwd(pid); err == nil {
		return cwd
	}
	cc.mu.Lock()
	known := ""
	if cc.pid == pid {
		known = cc.cwd
	}
	if cc.running || (cc.pid == pid && time.Since(cc.at) < lsofEvery) {
		cc.mu.Unlock()
		return known
	}
	cc.running = true
	cc.mu.Unlock()
	cwd := lsofCwd(pid)
	cc.mu.Lock()
	cc.pid, cc.cwd, cc.at, cc.running = pid, cwd, time.Now(), false
	cc.mu.Unlock()
	return cwd
}

func lsofProcessCwd(pid int) string {
	out, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	cwd := ""
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n") {
			cwd = line[1:]
		}
	}
	return cwd
}
