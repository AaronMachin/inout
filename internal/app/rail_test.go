package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// barColumns is the first n columns of each row of the plain view.
func barColumns(h *harness, n int) []string {
	var out []string
	for _, l := range strings.Split(h.plain(), "\n") {
		r := []rune(l)
		out = append(out, string(r[:min(n, len(r))]))
	}
	return out
}

func cols(t *testing.T, h *harness) int {
	t.Helper()
	return h.srv.last(t, protocol.TypeShow).Shown[0].Cols
}

func TestRailIsFourColumnsWithOneSymbolPerTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+space", "R")
	if got := cols(t, h); got != 114 {
		t.Fatalf("the tab is %d columns wide beside a rail and inside its frame, want 114", got)
	}
	bar := strings.Join(barColumns(h, 4), "\n")
	if n := strings.Count(bar, "›"); n != 2 {
		t.Errorf("%d shell symbols, want 2:\n%s", n, bar)
	}
	if n := strings.Count(bar, "✳"); n != 1 {
		t.Errorf("%d Claude symbols, want 1:\n%s", n, bar)
	}
	if strings.Contains(bar, "zsh") {
		t.Errorf("a rail has no names:\n%s", bar)
	}
	if w := lipgloss.Width(h.m.tabBar(h.m.barWidth(), 29)); w != 4 {
		t.Errorf("the rail is %d columns wide, want 4", w)
	}
}

func TestRailDrawsARuleOnlyBetweenProjects(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "a", Kind: "shell", Project: "/p/one", Colour: "#7dcfff", Order: 0},
		{ID: "b", Name: "b", Kind: "shell", Project: "/p/one", Colour: "#7dcfff", Order: 1},
		{ID: "c", Name: "c", Kind: "claude", Project: "/p/two", Colour: "#e0af68", Order: 2},
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+space", "R")
	rows := barColumns(h, 4)
	// Row 0 is the border and row 1 the app's initials; then a, b, rule, c.
	if !strings.Contains(rows[2], "›") || !strings.Contains(rows[3], "›") || strings.Contains(rows[3], "─") {
		t.Errorf("no rule inside a project:\n%s", strings.Join(rows[:7], "\n"))
	}
	if !strings.Contains(rows[4], "─") {
		t.Errorf("a rule between the projects:\n%s", strings.Join(rows[:7], "\n"))
	}
	if !strings.Contains(rows[5], "✳") {
		t.Errorf("the next project's tab follows the rule:\n%s", strings.Join(rows[:7], "\n"))
	}
}

func TestRailHighlightsTheFocusedTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+space", "R")
	rows := h.view()
	// The canvas merges attributes, so look for the accent, the selected background and bold before the symbol.
	if row := rows[2]; !strings.Contains(row, "38;2;169;139;255") || !strings.Contains(row, ";1m›") {
		t.Errorf("the focused tab's symbol isn't bold in the accent colour: %q", row)
	}
	if strings.Contains(rows[4], "38;2;169;139;255") {
		t.Errorf("an unfocused tab is highlighted: %q", rows[4])
	}
}

func TestZoomLeavesNoBarAndRestoresWhichWasShowing(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+space", "z")
	if got := cols(t, h); got != 118 {
		t.Errorf("zoomed, the tab is %d wide inside its frame, want 118", got)
	}
	for _, sym := range []string{"›", "✳", "InOut", "claude", "idle"} {
		if strings.Contains(h.plain(), sym) {
			t.Errorf("zoomed view still shows %q:\n%s", sym, h.plain())
		}
	}
	if !strings.HasPrefix(h.plain(), "╭─ 1 · zsh") {
		t.Errorf("zoomed, the frame starts at the window's edge:\n%s", h.plain())
	}
	h.press("ctrl+space", "z")
	if got := cols(t, h); got != 90 {
		t.Errorf("unzoomed with the full bar, the tab is %d wide, want 90", got)
	}

	h.press("ctrl+space", "R")
	h.srv.take()
	h.press("ctrl+space", "z", "ctrl+space", "z")
	shows := 0
	var last protocol.Message
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow {
			shows++
			last = m
		}
	}
	if shows != 2 || last.Shown[0].Cols != 114 {
		t.Errorf("zooming twice with a rail: %d shows, last %+v, want 2 and 114 columns", shows, last.Shown)
	}
	if !strings.Contains(strings.Join(barColumns(h, 4), "\n"), "›") {
		t.Errorf("the rail is back:\n%s", h.plain())
	}
}

func TestNarrowWindowsGetARailOrNothing(t *testing.T) {
	// Each less the frame's two columns.
	for _, c := range []struct{ w, tab int }{{100, 70}, {99, 93}, {60, 54}, {59, 57}} {
		h := start(t, testSettings(t), c.w, 30, threeTabs)
		if got := cols(t, h); got != c.tab {
			t.Errorf("%d columns: tab %d wide, want %d", c.w, got, c.tab)
		}
	}
	h := start(t, testSettings(t), 80, 30, threeTabs)
	if bar := strings.Join(barColumns(h, 4), "\n"); !strings.Contains(bar, "›") || strings.Contains(bar, "zsh") {
		t.Errorf("80 columns should show a rail:\n%s", h.plain())
	}
}

func TestRailChoiceStaysThroughResizes(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+space", "R")
	h.update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if got := cols(t, h); got != 134 {
		t.Errorf("a wide window keeps the rail the user chose: tab %d wide", got)
	}
	h.press("ctrl+space", "R")
	if got := cols(t, h); got != 110 {
		t.Errorf("choosing rail again goes back to the full bar: tab %d wide", got)
	}
}

func TestRailAndZoomSendNothingWhenTheSizeIsTheSame(t *testing.T) {
	h := start(t, testSettings(t), 50, 20, threeTabs) // too narrow for any bar
	h.srv.take()
	h.press("ctrl+space", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+space", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+space", "z")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+space", "z")
	h.srv.none(t, protocol.TypeShow)
	h = start(t, testSettings(t), 80, 20, threeTabs) // a rail already
	h.srv.take()
	h.press("ctrl+space", "R")
	h.srv.none(t, protocol.TypeShow)
}

func TestKeysStillGoToTheTabWhenZoomed(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+space", "z")
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Text != "x" {
		t.Errorf("sent %+v", k)
	}
}

func colourSeq(hex string) string {
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
}

func TestFullBarTabsHaveAProjectColouredEdge(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	rows := h.view()
	// Each tab is two rows below the border and the title; its first two columns after the bar's border are the edge.
	for i, want := range []string{"#7dcfff", "#e0af68", "#9ece6a"} {
		for _, row := range rows[2+2*i : 4+2*i] {
			if !strings.Contains(row, colourSeq(want)) {
				t.Errorf("tab %d: no %s edge in %q", i+1, want, row)
			}
		}
	}
	if edge := string([]rune(ansi.Strip(rows[2]))[1:3]); edge != "  " {
		t.Errorf("the edge is two columns of colour, not text: %q", edge)
	}
}

func TestTabBorderTakesTheActiveProjectColour(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	fg := strings.Replace(colourSeq("#7dcfff"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("the frame beside the terminal isn't in the focused tab's project colour")
	}
	h.press("ctrl+space", "2")
	fg = strings.Replace(colourSeq("#e0af68"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("after moving to tab 2 the frame should take its project colour")
	}
}

func TestRailScrollsToTheSelection(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := range 20 {
		tabs = append(tabs, protocol.TabInfo{ID: fmt.Sprintf("t%d", i), Name: "x", Kind: "shell", Project: "/p", Colour: "#7dcfff", Order: i})
	}
	tabs[19].Kind = "claude"
	h := start(t, testSettings(t), 120, testWinH, tabs)
	h.press("ctrl+space", "R", "ctrl+space", "9")
	h.press("ctrl+space", "b", "G")
	if !strings.Contains(strings.Join(barColumns(h, 4), "\n"), "✳") {
		t.Errorf("the selected last tab scrolls into view:\n%s", h.plain())
	}
}

func TestRailSymbolsAreOneCellWide(t *testing.T) {
	for _, kind := range []string{"shell", "claude", "command"} {
		if w := ansi.StringWidth(railSymbol(kind)); w != 1 {
			t.Errorf("%s symbol is %d cells wide", kind, w)
		}
	}
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+space", "R")
	for i, row := range strings.Split(h.m.tabBar(4, 29), "\n") {
		if w := ansi.StringWidth(row); w != 4 {
			t.Errorf("rail row %d is %d wide", i, w)
		}
	}
}

func TestFullBarRowsStayTheSameWidthWithWideNames(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "日本語のとても長いタブの名前です", Kind: "shell", Cwd: "/home/me/日本語のフォルダ/さらに深い", Project: "/p", Colour: "#7dcfff", Running: true, Order: 0},
		{ID: "b", Name: "x", Kind: "claude", Order: 1},
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	for i, row := range strings.Split(h.m.tabBar(28, 29), "\n") {
		if w := ansi.StringWidth(row); w != 28 {
			t.Errorf("row %d is %d wide: %q", i, w, ansi.Strip(row))
		}
	}
	if edge := string([]rune(ansi.Strip(strings.Split(h.m.tabBar(28, 29), "\n")[2]))[1:3]); edge != "  " {
		t.Errorf("edge %q", edge)
	}
}
