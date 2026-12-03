package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func TestAppNameShowsAtTheStripsRightEndOnlyWhenItFits(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want bool
	}{{120, true}, {80, true}, {68, true}, {67, false}, {60, false}, {40, false}} {
		h := start(t, testSettings(t), tc.w, 30, lookTabs)
		h.press("ctrl+alt+p")
		if h.m.mode != modePalette {
			t.Fatalf("mode %v, want the palette", h.m.mode)
		}
		lines := strings.Split(h.plain(), "\n")
		last := lines[len(lines)-1]
		if got := strings.Contains(last, "InOut Term"); got != tc.want {
			t.Errorf("width %d: app name shown %v, want %v: %q", tc.w, got, tc.want, last)
		}
		if tc.want && !strings.HasSuffix(last, "InOut Term") {
			t.Errorf("width %d: the app name isn't at the right end: %q", tc.w, last)
		}
		if !strings.HasPrefix(last, "Palette  ctrl+j/k move") || strings.Contains(last, "…") && !tc.want && tc.w >= 60 {
			t.Errorf("width %d: the strip's own keys were cut: %q", tc.w, last)
		}
	}
}

func TestAppNameIsLeftOutWhenTheKeysFillTheStrip(t *testing.T) {
	h := lookHarness(t)
	lines := strings.Split(h.plain(), "\n")
	if strings.Contains(lines[len(lines)-1], "InOut Term") {
		t.Errorf("the app name was squeezed in beside a full strip: %q", lines[len(lines)-1])
	}
}

func TestTabBarHasNoTitleRowAndTabNumbersAlign(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := 0; i < 12; i++ {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("name%d", i+1), Kind: "shell", Project: "/p", Colour: "#ff7eb6", Order: i})
	}
	h := start(t, testSettings(t), 120, 40, tabs)
	lines := strings.Split(h.plain(), "\n")
	if !strings.Contains(lines[1], "name1") {
		t.Fatalf("the first tab isn't on the first row inside the border: %q", lines[1])
	}
	col := func(name string) int {
		for _, l := range lines {
			if i := strings.Index(l, name); i >= 0 && i < 20 {
				return ansi.StringWidth(l[:i])
			}
		}
		t.Fatalf("%s isn't on screen", name)
		return 0
	}
	one, ten, twelve := col("name1 "), col("name10"), col("name12")
	if one != ten || one != twelve {
		t.Errorf("names start at columns %d (1), %d (10), %d (12), want the same", one, ten, twelve)
	}
	if !strings.Contains(lines[1], "▎  1  name1") && !strings.Contains(lines[1], "▎  1  ") {
		t.Errorf("a single digit isn't right-aligned in the number column: %q", lines[1])
	}
}
