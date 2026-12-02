// Package client is the app's side of the server's socket: it connects,
// starting the server if none runs, and swaps a server from another build for
// this one without touching any tab.
package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/version"
)

const (
	// startWait is how long Connect keeps trying a server it has just started.
	startWait = 3 * time.Second
	// goneWait is how long a restarting server has to remove its socket.
	goneWait = 3 * time.Second
	// helloWait is how long a server has to answer hello.
	helloWait = 5 * time.Second
)

// Conn is a connection to the server after hello and welcome.
type Conn struct {
	nc    net.Conn
	enc   *protocol.Encoder
	dec   *protocol.Decoder
	build string // the server's build, from welcome
	msgs  chan protocol.Message
}

// Send sends a message to the server.
func (c *Conn) Send(m protocol.Message) error { return c.enc.Send(m) }

// Messages delivers what the server sends after welcome (tabs, screens,
// errors). The channel is closed when the connection ends: the server went
// away, a message couldn't be read, or Close was called.
func (c *Conn) Messages() <-chan protocol.Message { return c.msgs }

// Close ends the connection; Messages is then closed.
func (c *Conn) Close() error { return c.nc.Close() }

// Connect connects to the server, starting one if nothing answers. A server
// from another build than this one is asked to restart and replaced; its
// tabs' programs keep running throughout.
func Connect(ctx context.Context) (*Conn, error) {
	c, err := dialHello(ctx)
	if err != nil {
		if !isNoServer(err) {
			return nil, err
		}
		if c, err = startAndDial(ctx); err != nil {
			return nil, err
		}
	}
	if c.build == version.Version {
		go c.read()
		return c, nil
	}
	// A server from another build. Swap it, once.
	if err := c.restartAndWait(); err != nil {
		c.Close()
		return nil, err
	}
	c, err = startAndDial(ctx)
	if err != nil {
		return nil, err
	}
	if c.build != version.Version {
		got := c.build
		c.Close()
		return nil, fmt.Errorf("the server that started is build %q, not %q", got, version.Version)
	}
	go c.read()
	return c, nil
}

// Restart asks a running server to restart (every tab's program keeps
// running) and waits for its socket to go. It reports false, having done
// nothing, when no server is running.
func Restart(ctx context.Context) (bool, error) {
	c, err := dialHello(ctx)
	if err != nil {
		if isNoServer(err) {
			return false, nil
		}
		return false, err
	}
	defer c.Close()
	return true, c.restartAndWait()
}

// restartAndWait sends restart and waits for the socket file to be removed.
func (c *Conn) restartAndWait() error {
	if err := c.Send(protocol.Message{Type: protocol.TypeRestart}); err != nil {
		return err
	}
	deadline := time.Now().Add(goneWait)
	for {
		if _, err := os.Stat(paths.Socket()); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the server didn't stop within %v", goneWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// errNoServer wraps a failure to reach the socket, as opposed to a server
// that answered badly.
type errNoServer struct{ err error }

func (e errNoServer) Error() string { return e.err.Error() }
func (e errNoServer) Unwrap() error { return e.err }

func isNoServer(err error) bool { return errors.As(err, new(errNoServer)) }

// dialHello connects and says hello, returning once the server's welcome
// arrives. It does not start reading Messages.
func dialHello(ctx context.Context) (*Conn, error) {
	d := net.Dialer{Timeout: time.Second}
	nc, err := d.DialContext(ctx, "unix", paths.Socket())
	if err != nil {
		return nil, errNoServer{err}
	}
	c := &Conn{nc: nc, enc: protocol.NewEncoder(nc), msgs: make(chan protocol.Message, 256)}
	if err := c.handshake(ctx); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

// handshake sends hello and waits for welcome. A server that answers with an
// error (a different protocol version) gives that error back.
func (c *Conn) handshake(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { c.nc.Close() })
	defer stop()
	c.nc.SetDeadline(time.Now().Add(helloWait))
	defer c.nc.SetDeadline(time.Time{})
	if err := c.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version}); err != nil {
		return err
	}
	dec := protocol.NewDecoder(c.nc)
	c.dec = dec
	for {
		m, err := dec.Next()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("waiting for the server's welcome: %w", err)
		}
		switch m.Type {
		case protocol.TypeWelcome:
			c.build = m.Build
			return nil
		case protocol.TypeError:
			return fmt.Errorf("the server refused hello: %s", m.Text)
		}
	}
}

// read passes the server's messages on until the connection ends.
func (c *Conn) read() {
	defer close(c.msgs)
	for {
		m, err := c.dec.Next()
		if err != nil {
			return
		}
		c.msgs <- m
	}
}
