package holder

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

// HelloInfo is what a holder says when a server connects.
type HelloInfo struct {
	Version int       `json:"version"`
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
	// Wrapped is true when the replay that follows is not the program's whole
	// output: the ring has dropped its oldest bytes. Nil means the holder
	// didn't say, which a server must treat as wrapped.
	Wrapped *bool `json:"wrapped,omitempty"`
	// Cols and Rows are the pty's size when the server connected, so the
	// server can rebuild the screen at the size the program drew for. Zero
	// means the holder didn't say.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
}

// Frame is one message from the holder.
type Frame struct {
	Type    byte
	Payload []byte
}

// Conn is the server side of a connection to a holder.
type Conn struct {
	conn   net.Conn
	hello  HelloInfo
	frames chan Frame
	done   chan struct{}
	wmu    sync.Mutex
	once   sync.Once
}

// Dial connects to the holder at socket and reads its Hello.
func Dial(socket string) (*Conn, error) {
	nc, err := net.Dial("unix", socket)
	if err != nil {
		return nil, err
	}
	nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	t, p, err := ReadFrame(nc)
	if err == nil && t != Hello {
		err = fmt.Errorf("holder sent frame type %d before Hello", t)
	}
	c := &Conn{conn: nc, frames: make(chan Frame, 16), done: make(chan struct{})}
	if err == nil {
		err = json.Unmarshal(p, &c.hello)
	}
	if err == nil && c.hello.Version != WireVersion {
		err = fmt.Errorf("holder speaks protocol version %d, this build knows %d", c.hello.Version, WireVersion)
	}
	if err != nil {
		nc.Close()
		return nil, err
	}
	nc.SetReadDeadline(time.Time{})
	go c.read()
	return c, nil
}

func (c *Conn) read() {
	defer close(c.frames)
	for {
		t, p, err := ReadFrame(c.conn)
		if err != nil {
			return
		}
		select {
		case c.frames <- Frame{t, p}:
		case <-c.done:
			return
		}
	}
}

func (c *Conn) Hello() HelloInfo { return c.hello }

// Frames delivers frames after Hello; it closes when the connection ends.
func (c *Conn) Frames() <-chan Frame { return c.frames }

func (c *Conn) Send(t byte, p []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return WriteFrame(c.conn, t, p)
}

func (c *Conn) Close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}
