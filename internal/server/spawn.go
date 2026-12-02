package server

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// spawnWait is how long SpawnHolder waits for a new holder's socket.
const spawnWait = 2 * time.Second

// SpawnHolder starts a holder for tab id running argv in cwd, detached from
// the server (its own session, stdin /dev/null, output to the tab's holder
// log), and returns once its socket is there. The binary is INOUT_BIN when
// set, otherwise this executable.
func SpawnHolder(id string, argv []string, cwd string, cols, rows int) error {
	_, err := spawnHolder(id, argv, cwd, cols, rows)
	return err
}

// spawnHolder is SpawnHolder, also returning the holder's pid, which is
// its process group too.
func spawnHolder(id string, argv []string, cwd string, cols, rows int) (int, error) {
	socket := paths.HolderSocket(id)
	if answers(socket) {
		return 0, fmt.Errorf("a holder for tab %s is already running", id)
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return 0, err
	}
	// What's left of an earlier holder for this tab: a socket nothing serves
	// and an exit file already dealt with.
	os.Remove(socket)
	os.Remove(paths.HolderExit(id))

	bin := os.Getenv("INOUT_BIN")
	if bin == "" {
		var err error
		if bin, err = os.Executable(); err != nil {
			return 0, err
		}
	}
	logPath := paths.HolderLog(id)
	// A file, never a pipe: a holder writing to a pipe the server has
	// closed would die of SIGPIPE.
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return 0, err
	}
	defer devNull.Close()

	args := []string{"hold", "--id", id, "--cols", strconv.Itoa(cols), "--rows", strconv.Itoa(rows),
		"--cwd", cwd, "--server-socket", paths.Socket(), "--"}
	cmd := exec.Command(bin, append(args, argv...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	stopped := make(chan struct{})
	go func() { cmd.Wait(); close(stopped) }() // reap it while it's our child

	// Wait for the socket file rather than connecting to it: a holder takes
	// the newest connection as its server, and a probe whose attach ran
	// after the real one would push the real one off.
	deadline := time.Now().Add(spawnWait)
	for !exists(socket) {
		select {
		case <-stopped:
			return 0, fmt.Errorf("the holder for tab %s stopped before it was ready (see %s)", id, logPath)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // the holder leads its own process group
			return 0, fmt.Errorf("the holder for tab %s wasn't ready after %v (see %s)", id, spawnWait, logPath)
		}
	}
	return cmd.Process.Pid, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// answers reports whether something is listening on socket.
func answers(socket string) bool {
	nc, err := net.DialTimeout("unix", socket, 500*time.Millisecond)
	if err != nil {
		return false
	}
	nc.Close()
	return true
}
