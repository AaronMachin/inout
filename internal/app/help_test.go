package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestHelpOpensAndCloses(t *testing.T) {
	for _, open := range [][]string{{"ctrl+shift+?"}, {"ctrl+shift+/"}, {"ctrl+b", "?"}, {"ctrl+alt+p", "h", "e", "l", "p", "enter"}} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		h.press(open...)
		if h.m.mode != modeHelp {
			t.Fatalf("%v didn't open help", open)
		}
		if p := h.plain(); !strings.Contains(p, "ON THEIR OWN") || !strings.Contains(p, "Help  ") {
			t.Fatalf("%v: no help page:\n%s", open, p)
		}
		for _, close := range []string{"esc", "q", "?"} {
			h.press(close)
			if h.m.mode != modeTab || h.m.help != nil {
				t.Fatalf("%q didn't close help", close)
			}
			h.press(open...)
		}
	}
}

func TestHelpShowsRebindsAndTheReadme(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n"}
	h := start(t, s, 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	page := strings.Join(h.m.helpLines().plain, "\n")
	rebound := false
	for _, l := range h.m.helpLines().plain {
		f := strings.Fields(l)
		rebound = rebound || len(f) == 3 && f[0] == "ctrl+n" && f[1] == "New"
	}
	if !rebound {
		t.Error("the page doesn't show new tab on ctrl+n")
	}
	for _, want := range []string{"AFTER CTRL+B · TABS", "Copy mode and scrolling back", "Settings and state"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, skipped := range []string{"make install", "What's coming", "| ---"} {
		if strings.Contains(page, skipped) {
			t.Errorf("the page has %q", skipped)
		}
	}
}

func TestHelpScrollsAndSearches(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+shift+?")
	p := h.m.helpLines()
	h.press("j", "j")
	if p.top != 2 {
		t.Fatalf("j j: top %d", p.top)
	}
	h.press("G")
	if p.top != h.m.helpLastTop() || p.top == 0 {
		t.Fatalf("G: top %d of %d", p.top, h.m.helpLastTop())
	}
	h.update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if p.top != h.m.helpLastTop()-3 {
		t.Fatalf("wheel up: top %d", p.top)
	}
	h.press("g", "g", "/", "s", "c", "r", "o", "l", "l", "enter")
	if p.hit < 0 || !strings.Contains(strings.ToLower(p.plain[p.hit]), "scroll") {
		t.Fatalf("search: hit %d", p.hit)
	}
	first := p.hit
	h.press("n")
	if p.hit == first {
		t.Fatal("n stayed on the same line")
	}
	h.press("N")
	if p.hit != first {
		t.Fatalf("N went to %d, not back to %d", p.hit, first)
	}
	if h.m.mode != modeHelp {
		t.Fatal("searching left help")
	}
}

func TestHelpWrapsToANarrowScreen(t *testing.T) {
	h := start(t, testSettings(t), 40, 20, threeTabs)
	h.press("ctrl+shift+?")
	for i, l := range h.view() {
		if w := lipgloss.Width(l); w > 40 {
			t.Fatalf("row %d is %d wide", i, w)
		}
	}
}

func TestStripGroupsAndShortKeys(t *testing.T) {
	h := start(t, testSettings(t), 200, 10, threeTabs)
	plain := h.plain()
	plain = plain[strings.LastIndex(plain, "\n")+1:]
	for _, want := range []string{"ctrl+b commands │ ^⇧? help │", " Tabs  ^t new  ^⇧n/p next/prev  ^⇧k/j move up/down", " View  ^\\ float"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("strip lacks %q: %q", want, plain)
		}
	}
	for k, want := range map[string]string{"ctrl+shift+n/p": "^⇧n/p", "ctrl+alt+p": "^⌥p", `ctrl+\`: `^\`, "f1": "f1", "super+k": "super+k"} {
		if got := shortKey(k); got != want {
			t.Errorf("shortKey(%q) = %q, want %q", k, got, want)
		}
	}
}
