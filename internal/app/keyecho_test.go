package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestKeyEchoNamesKeys(t *testing.T) {
	for msg, want := range map[tea.Msg]string{
		key("shift+enter"):  "shift+enter",
		key("ctrl+shift+n"): "ctrl+shift+n",
		key("a"):            "a",
		wheel(true, 3, 4):   "wheel up",
	} {
		if got, ok := describe(msg); !ok || got != want {
			t.Errorf("describe(%v) = %q, %v; want %q", msg, got, ok, want)
		}
	}
	if _, ok := describe(tea.WindowSizeMsg{Width: 80, Height: 24}); ok {
		t.Error("a window size isn't a key")
	}
}

func TestKeyEchoQuitsOnCtrlCTwice(t *testing.T) {
	m := NewKeyEcho()
	_, cmd := m.Update(key("ctrl+c"))
	if quits(cmd) {
		t.Fatal("one ctrl+c quit")
	}
	if !strings.Contains(m.View().Content, "ctrl+c again") {
		t.Fatalf("view %q", m.View().Content)
	}
	m.Update(key("x"))
	if _, cmd := m.Update(key("ctrl+c")); quits(cmd) {
		t.Fatal("ctrl+c, x, ctrl+c quit")
	}
	if _, cmd := m.Update(key("ctrl+c")); !quits(cmd) {
		t.Fatal("ctrl+c twice didn't quit")
	}
}
