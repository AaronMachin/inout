package holder

import (
	"bytes"
	"testing"
)

func TestRingKeepsNewest(t *testing.T) {
	data := make([]byte, 10*1024)
	for i := range data {
		data[i] = byte(i % 251)
	}
	r := NewRing(4 * 1024)
	for i := 0; i < len(data); i += 700 {
		r.Write(data[i:min(i+700, len(data))])
	}
	if got := r.Bytes(); !bytes.Equal(got, data[len(data)-4*1024:]) {
		t.Fatalf("got %d bytes, not the last 4 KB", len(got))
	}
}

func TestRingPartlyFull(t *testing.T) {
	r := NewRing(16)
	r.Write([]byte("abc"))
	r.Write([]byte("def"))
	if got := string(r.Bytes()); got != "abcdef" {
		t.Fatalf("got %q", got)
	}
	r.Write([]byte("0123456789abcdefXYZ"))
	if got := string(r.Bytes()); got != "3456789abcdefXYZ" {
		t.Fatalf("got %q", got)
	}
}
