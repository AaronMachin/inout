package protocol

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func roundTrip(t *testing.T, m Message) Message {
	t.Helper()
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Send(m); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("not one line: %q", buf.String())
	}
	got, err := NewDecoder(&buf).Next()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRoundTripEveryType(t *testing.T) {
	key := KeyFrom(uv.Key{Code: 'n', Mod: uv.ModCtrl | uv.ModShift, Text: "N"})
	msgs := []Message{
		{Type: TypeHello, Version: Version},
		{Type: TypeShow, Shown: []ShownTab{{Tab: "a", Cols: 80, Rows: 24}, {Tab: "b", Cols: 40, Rows: 10}}, Focused: "a"},
		{Type: TypeKey, Tab: "a", Key: &key},
		{Type: TypePaste, Tab: "a", Text: "héllo\nworld"},
		{Type: TypeWheel, Tab: "a", Up: true, X: 3, Y: 4, Mod: 1},
		{Type: TypeHistory, ID: "h1", Tab: "a", From: 10, Count: 50, Plain: true},
		{Type: TypeNew, Kind: "shell", Argv: []string{"zsh", "-l"}, Cwd: "/tmp", Name: "x"},
		{Type: TypeClose, Tab: "a"},
		{Type: TypeRename, Tab: "a", Name: "renamed"},
		{Type: TypeMove, Tab: "a", To: 2},
		{Type: TypeRestart},
		{Type: TypeShutdown},
		{Type: TypeWelcome, Version: Version},
		{Type: TypeTabs, Tabs: []TabInfo{{ID: "a", Name: "n", Kind: "shell", Cwd: "/", Running: true, Order: 1}}},
		{Type: TypeScreen, Tab: "a", Rows: 24, Lines: map[int]string{0: "\x1b[1mhi\x1b[m", 5: "x"}, Full: true,
			Cursor: &Cursor{X: 2, Y: 3, Hidden: true}, WantsWheel: true},
		{Type: TypeHistory, ID: "h1", Total: 100, Lines: map[int]string{10: "a", 11: "b"}},
		{Type: TypeHistory, ID: "h2", Total: 100, From: 7, PlainLines: []PlainLine{{Text: "a", Wrapped: true}, {Text: "b"}, {Text: ""}}},
		{Type: TypeScreen, Tab: "a", Rows: 2, Lines: map[int]string{0: "", 1: "x"}},
		{Type: TypeError, ID: "h1", Text: "no such tab"},
	}
	for _, m := range msgs {
		if got := roundTrip(t, m); !reflect.DeepEqual(got, m) {
			t.Errorf("%s: got %+v want %+v", m.Type, got, m)
		}
	}
}

func TestEmptyShow(t *testing.T) {
	got := roundTrip(t, Message{Type: TypeShow, Shown: []ShownTab{}})
	if got.Type != TypeShow || len(got.Shown) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestSendRefusesOverlongLine(t *testing.T) {
	var buf bytes.Buffer
	err := NewEncoder(&buf).Send(Message{Type: TypePaste, Text: strings.Repeat("x", MaxLine)})
	if err != ErrTooLong || buf.Len() != 0 {
		t.Fatalf("err %v, wrote %d bytes", err, buf.Len())
	}
}

func TestKeyRoundTrip(t *testing.T) {
	for _, k := range []uv.Key{
		{Code: uv.KeyEnter, Mod: uv.ModShift},
		{Code: 'n', Mod: uv.ModCtrl | uv.ModShift, Text: "N", ShiftedCode: 'N', BaseCode: 'n'},
	} {
		if got := KeyFrom(k).UV(); got != k {
			t.Errorf("got %+v want %+v", got, k)
		}
		m := Message{Type: TypeKey, Tab: "a"}
		kk := KeyFrom(k)
		m.Key = &kk
		if got := roundTrip(t, m).Key.UV(); got != k {
			t.Errorf("over the wire: got %+v want %+v", got, k)
		}
	}
}

func TestLargeScreenLine(t *testing.T) {
	m := Message{Type: TypeScreen, Tab: "a", Lines: map[int]string{0: strings.Repeat("x", 1<<20)}}
	if got := roundTrip(t, m); len(got.Lines[0]) != 1<<20 {
		t.Fatalf("got %d bytes", len(got.Lines[0]))
	}
}

func TestDecoderStreamAndEOF(t *testing.T) {
	d := NewDecoder(strings.NewReader("{\"type\":\"restart\"}\n\n{\"type\":\"shutdown\"}\n"))
	for _, want := range []string{TypeRestart, TypeShutdown} {
		m, err := d.Next()
		if err != nil || m.Type != want {
			t.Fatalf("got %v %v want %s", m, err, want)
		}
	}
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("got %v want EOF", err)
	}
	if _, err := NewDecoder(strings.NewReader("nope\n")).Next(); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestConcurrentSendKeepsLinesWhole(t *testing.T) {
	var buf bytes.Buffer
	e := NewEncoder(&buf)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Send(Message{Type: TypePaste, Tab: "a", Text: strings.Repeat("y", 5000)})
		}()
	}
	wg.Wait()
	d := NewDecoder(&buf)
	for i := 0; i < 50; i++ {
		if m, err := d.Next(); err != nil || len(m.Text) != 5000 {
			t.Fatalf("message %d: %v", i, err)
		}
	}
}
