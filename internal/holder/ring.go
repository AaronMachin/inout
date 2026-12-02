package holder

// Ring keeps the newest size bytes written to it. It is not safe for
// concurrent use.
type Ring struct {
	buf     []byte
	next    int // where the next byte goes
	full    bool
	written int64 // bytes ever written
}

func NewRing(size int) *Ring { return &Ring{buf: make([]byte, size)} }

func (r *Ring) Write(p []byte) {
	r.written += int64(len(p))
	if len(p) >= len(r.buf) {
		copy(r.buf, p[len(p)-len(r.buf):])
		r.next, r.full = 0, true
		return
	}
	n := copy(r.buf[r.next:], p)
	copy(r.buf, p[n:])
	if r.next+len(p) >= len(r.buf) {
		r.full = true
	}
	r.next = (r.next + len(p)) % len(r.buf)
}

// Wrapped reports whether the ring has dropped any bytes, so its contents
// are no longer everything ever written.
func (r *Ring) Wrapped() bool { return r.written > int64(len(r.buf)) }

// Bytes returns a copy of what the ring holds, oldest first.
func (r *Ring) Bytes() []byte {
	if !r.full {
		return append([]byte(nil), r.buf[:r.next]...)
	}
	out := make([]byte, 0, len(r.buf))
	out = append(out, r.buf[r.next:]...)
	return append(out, r.buf[:r.next]...)
}
