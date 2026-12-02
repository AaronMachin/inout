package holder

import (
	"bytes"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	frames := []struct {
		t byte
		p []byte
	}{
		{Hello, []byte(`{"version":1}`)},
		{Output, []byte("one\r\ntwo")},
		{InfoRequest, nil},
		{Close, []byte{}},
	}
	for _, f := range frames {
		if err := WriteFrame(&buf, f.t, f.p); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range frames {
		typ, p, err := ReadFrame(&buf)
		if err != nil {
			t.Fatal(err)
		}
		if typ != f.t || !bytes.Equal(p, f.p) {
			t.Fatalf("got %d %q, want %d %q", typ, p, f.t, f.p)
		}
	}
	if _, _, err := ReadFrame(&buf); err == nil {
		t.Fatal("expected an error at the end of the stream")
	}
}

func TestFrameTooLarge(t *testing.T) {
	r := bytes.NewReader([]byte{Output, 0x01, 0x00, 0x00, 0x01})
	if _, _, err := ReadFrame(r); err == nil {
		t.Fatal("expected a frame over 16 MB to be refused")
	}
}
