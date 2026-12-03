package vt

import (
	"strings"
	"testing"
)

// InOut patch, see PATCHES.md. "✳" is E2 9C B3 in UTF-8, and a bare 0x9C is
// the 8-bit string terminator. Claude Code sets titles like "✳ Greeting
// reply": before the patch the 9C ended the title early and " Greeting
// reply" was printed on the screen at the cursor, under Claude Code's prompt.
func TestStringKeepsUTF8WithByte9C(t *testing.T) {
	for _, ref := range []bool{false, true} {
		for _, chunks := range [][]string{
			{"\x1b]0;✳ Greeting reply\x07"},
			{"\x1b]0;\xe2\x9c", "\xb3 Greeting reply\x1b\\"},
			{"\x1b]0;\xe2", "\x9c\xb3 Greeting reply\x07"},
			{"\x1b]2;✻ x ✳\x07"},
		} {
			e := NewEmulator(30, 2)
			if ref {
				e = newReferenceEmulator(30, 2)
			}
			var title string
			e.SetCallbacks(Callbacks{Title: func(s string) { title = s }})
			for _, c := range chunks {
				_, _ = e.Write([]byte(c))
			}
			if got := strings.TrimSpace(e.String()); got != "" {
				t.Errorf("reference=%v %q: screen = %q, want nothing printed", ref, chunks, got)
			}
			want := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(strings.Join(chunks, ""), "\x07"), "\x1b\\"), "\x1b]0;")
			want = strings.TrimPrefix(want, "\x1b]2;")
			if title != want {
				t.Errorf("reference=%v %q: title = %q, want %q", ref, chunks, title, want)
			}
		}
	}

	// A DCS takes UTF-8 the same way.
	e := NewEmulator(30, 2)
	_, _ = e.Write([]byte("\x1bP1$r✳ abc\x1b\\"))
	if got := strings.TrimSpace(e.String()); got != "" {
		t.Errorf("DCS: screen = %q, want nothing printed", got)
	}

	// A bare 0x9C that isn't part of a character still ends the string.
	e = NewEmulator(30, 2)
	_, _ = e.Write([]byte("\x1b]0;plain\x9cok"))
	if got := strings.TrimSpace(e.String()); got != "ok" {
		t.Errorf("bare ST: screen = %q, want %q", got, "ok")
	}
}
