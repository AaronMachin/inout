package client

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// startAndDial starts a server, unless one answers by the time it looks,
// and connects to it, retrying for startWait while it comes up.
func startAndDial(ctx context.Context) (*Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Another app may have started one since we last tried.
	c, err := dialHello(ctx)
	if err == nil || !isNoServer(err) {
		return c, err
	}
	if err := startServer(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(startWait)
	for {
		c, err := dialHello(ctx)
		if err == nil || !isNoServer(err) {
			return c, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("started a server but it didn't answer within %v (see %s)", startWait, paths.ServerLog())
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// serverBinary is the binary a new server is started from: INOUT_BIN when set
// (the tests', and how a build is chosen), otherwise this executable.
func serverBinary() (string, error) {
	if bin := os.Getenv("INOUT_BIN"); bin != "" {
		return bin, nil
	}
	return os.Executable()
}

// startServer runs `inout server` detached: its own session, stdin
// /dev/null, output appended to the server log. A stale socket file is left
// for the server, which removes it when nothing answers on it. If another app
// starts a server at the same moment, whichever second one finds the
// socket answering exits at once.
func startServer() error {
	bin, err := serverBinary()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(paths.ServerLog()), 0o700); err != nil {
		return err
	}
	// A file, never a pipe: a server writing to a pipe nobody reads would
	// die of SIGPIPE once this app closed it.
	logFile, err := os.OpenFile(paths.ServerLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer devNull.Close()
	cmd := exec.Command(bin, "server")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting the server: %w", err)
	}
	go cmd.Wait() // reap it if it exits while we are still running
	return nil
}
