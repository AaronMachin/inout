// Package holder runs one tab's program in a pty, keeps its recent output and
// serves it to one server connection at a time over a Unix socket.
package holder

import (
	"encoding/binary"
	"fmt"
	"io"
)

// WireVersion is the holder protocol version sent in Hello.
const WireVersion = 1

// Frame types, holder to server.
const (
	Hello  byte = 1 // JSON {"version","pid","started","wrapped","cols","rows"}
	Output byte = 2 // raw bytes from the program
	Info   byte = 3 // JSON {"pid","name","cwd"} of the foreground process
	Exit   byte = 4 // JSON {"code"}
)

// Frame types, server to holder.
const (
	Input       byte = 16 // raw bytes for the program
	Resize      byte = 17 // JSON {"cols","rows"}
	InfoRequest byte = 18 // empty
	Close       byte = 19 // empty: hang up the program
)

// maxPayload is the largest payload ReadFrame accepts.
const maxPayload = 16 << 20

// WriteFrame writes [type][4-byte big-endian length][payload] in one write.
func WriteFrame(w io.Writer, t byte, p []byte) error {
	if len(p) > maxPayload {
		return fmt.Errorf("frame payload of %d bytes is over the 16 MB limit", len(p))
	}
	buf := make([]byte, 5+len(p))
	buf[0] = t
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(p)))
	copy(buf[5:], p)
	_, err := w.Write(buf)
	return err
}

// ReadFrame reads one frame, refusing payloads over 16 MB.
func ReadFrame(r io.Reader) (t byte, p []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxPayload {
		return 0, nil, fmt.Errorf("frame payload of %d bytes is over the 16 MB limit", n)
	}
	p = make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return 0, nil, err
	}
	return head[0], p, nil
}
