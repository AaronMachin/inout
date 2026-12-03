package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// floatOf is a float tab of owner.
func floatOf(id, owner string, order int) protocol.TabInfo {
	return protocol.TabInfo{ID: id, Name: "sh", Kind: "shell", Cwd: "/home/me/one", FloatOf: owner, Order: order}
}

// withFloats is threeTabs with the floats given.
func withFloats(floats ...protocol.TabInfo) []protocol.TabInfo {
	return append(threeTabs[:3:3], floats...)
}

// openFloat presses ctrl+\ on tab a and has the server make its float fa.
func openFloat(t *testing.T, h *harness) {
	t.Helper()
	h.srv.take()
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" {
		t.Fatalf(`ctrl+\ sent %+v, want new with floatOf a`, n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
}

func TestFloatOpensAndHides(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	// Tab area 90×29 inside its frame: the box is inset 7 columns each side,
	// 2 rows at the top and 2 at the bottom, so 76×25; inside its border and
	// its top and bottom rows, the float is 74×21.
	show := h.srv.last(t, protocol.TypeShow)
	want := []protocol.ShownTab{{Tab: "a", Cols: 90, Rows: 29}, {Tab: "fa", Cols: 74, Rows: 21}}
	if show.Focused != "fa" || len(show.Shown) != 2 || show.Shown[0] != want[0] || show.Shown[1] != want[1] {
		t.Fatalf("show %+v, want %+v focused on fa", show, want)
	}
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" {
		t.Fatalf("a key went to %q, want the float", k.Tab)
	}

	h.press(`ctrl+\`)
	show = h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 || show.Shown[0] != want[0] {
		t.Fatalf("after hiding: show %+v", show)
	}
	// Showing it again makes no second float.
	h.press(`ctrl+\`)
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeNew {
			t.Fatalf("a second new: %+v", m)
		}
	}
	if s := sent[len(sent)-1]; s.Type != protocol.TypeShow || s.Focused != "fa" || len(s.Shown) != 2 {
		t.Fatalf("showing it again: %+v", sent)
	}
}

func TestNextAndPreviousMoveBetweenFloats(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3), floatOf("fc", "c", 4))})
	h.srv.take()
	// b has no float yet: the main tab moves to b and b's float is made.
	h.press("ctrl+shift+n")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "b" || h.m.focused != "b" {
		t.Fatalf("ctrl+shift+n: sent %+v, focused %q", n, h.m.focused)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3), floatOf("fc", "c", 4), floatOf("fb", "b", 5))})
	h.srv.take()
	h.press("ctrl+shift+n")
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "fc" || show.Shown[0].Tab != "c" || show.Shown[1].Tab != "fc" {
		t.Fatalf("ctrl+shift+n: %+v", show)
	}
	h.srv.none(t, protocol.TypeNew)
	h.press("ctrl+shift+n")
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fa" {
		t.Fatalf("ctrl+shift+n wraps round: %+v", show)
	}
	h.press("ctrl+shift+p")
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fc" {
		t.Fatalf("ctrl+shift+p: %+v", show)
	}
}

func TestChangingTabWhileFloatShowsMakesItsFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	// Go to tab 2 counts tabs, not floats, and takes the float along.
	h.press("ctrl+space", "2")
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "b" {
		t.Fatalf("going to tab 2 sent %+v, want new with floatOf b", n)
	}
	if h.m.focused != "b" {
		t.Fatalf("focused %q", h.m.focused)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3), floatOf("fb", "b", 4))})
	if show := h.srv.last(t, protocol.TypeShow); show.Focused != "fb" || len(show.Shown) != 2 || show.Shown[0].Tab != "b" {
		t.Fatalf("show %+v", show)
	}
}

func TestFloatExitingHidesIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 {
		t.Fatalf("show %+v", show)
	}
	h.srv.none(t, protocol.TypeNew)
	// The next ctrl+\ makes a new one.
	h.press(`ctrl+\`)
	if n := h.srv.last(t, protocol.TypeNew); n.FloatOf != "a" {
		t.Fatalf("sent %+v", n)
	}
}

func TestTabBarListsOwnersAndMarksTheirFloats(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(
		protocol.TabInfo{ID: "fb", Name: "floaty", Kind: "shell", FloatOf: "b", Order: 3})})
	bar := barColumns(h, 28)
	all := strings.Join(bar, "\n")
	if strings.Contains(all, "floaty") {
		t.Fatalf("the bar lists a float:\n%s", all)
	}
	for _, row := range bar {
		has := strings.Contains(row, "⌗")
		if strings.Contains(row, "claude") != has {
			t.Fatalf("only b's row should have ⌗:\n%s", all)
		}
	}
	if !strings.Contains(all, " 3  logs") {
		t.Fatalf("logs is still tab 3:\n%s", all)
	}
}

func TestPrefixThenFloatKeySendsItToTheTerminal(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+space", `ctrl+\`)
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Code != '\\' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("sent %+v", k)
	}
	openFloat(t, h)
	h.press("ctrl+space", `ctrl+\`)
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "fa" || k.Key.Code != '\\' {
		t.Fatalf("with the float showing, sent %+v", k)
	}
}

func TestFloatViewDrawsBothTerminals(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-top", 28: "main-bottom"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-first"}))
	rows := strings.Split(h.plain(), "\n")
	// The tab starts a row down, inside its frame.
	if !strings.Contains(rows[1], "main-top") || !strings.Contains(rows[29], "main-bottom") {
		t.Fatalf("the main tab shows round the box:\n%s", strings.Join(rows, "\n"))
	}
	// The box starts 2 rows into the tab: its border, its row of floats, then the float.
	if !strings.Contains(rows[4], "⌗ 1 zsh") || !strings.Contains(rows[5], "float-first") || !strings.Contains(rows[26], "hide") {
		t.Fatalf("the box:\n%s", strings.Join(rows, "\n"))
	}
	// The main tab keeps updating under it.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 29, Lines: map[int]string{0: "main-new"}})
	if !strings.Contains(h.plain(), "main-new") {
		t.Fatal("the main tab didn't update")
	}
	// The cursor is in the float.
	if c := h.m.View().Cursor; c == nil || c.X != 29+7+1 || c.Y != 1+2+2 {
		t.Fatalf("cursor %+v, want the float's top left", c)
	}
	// The border is a's project colour.
	if !strings.Contains(h.view()[3], "38;2;125;207;255") {
		t.Fatalf("border row %q", h.view()[3])
	}
}

func TestFloatFitsASmallWindow(t *testing.T) {
	h := start(t, testSettings(t), 40, 8, threeTabs)
	openFloat(t, h)
	show := h.srv.last(t, protocol.TypeShow)
	if len(show.Shown) != 2 || show.Shown[1].Cols < 1 || show.Shown[1].Rows < 1 {
		t.Fatalf("show %+v", show)
	}
	h.server(screenOf("fa", show.Shown[1].Rows, map[int]string{0: "small"}))
	rows := h.view()
	if len(rows) != 8 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > 40 {
			t.Fatalf("row %d is %d wide: %q", i, w, ansi.Strip(r))
		}
	}
	p := h.plain()
	if !strings.Contains(p, "small") || !strings.Contains(p, "hide") || !strings.Contains(p, "⌗") {
		t.Fatalf("small window:\n%s", p)
	}
}

func TestCopyModeWorksOnTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 32, threeTabs)
	openFloat(t, h)
	h.server(screenOf("a", 29, map[int]string{0: "main-line"}))
	h.server(screenOf("fa", 21, map[int]string{0: "float-line"}))
	h.press("ctrl+x")
	if h.m.copy == nil || !strings.Contains(h.m.copy.snapshot[0], "float-line") || len(h.m.copy.snapshot) != 21 {
		t.Fatalf("copy mode didn't freeze the float: %+v", h.m.copy)
	}
	if h.m.scroll.tab != "fa" {
		t.Fatalf("scrolled back in %q", h.m.scroll.tab)
	}
}

func TestPasteGoesToTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.update(tea.PasteMsg{Content: "hello"})
	if p := h.srv.last(t, protocol.TypePaste); p.Tab != "fa" {
		t.Fatalf("paste went to %q", p.Tab)
	}
}

func TestLineNumbersAndScrollingBackWorkOnTheFloat(t *testing.T) {
	h := start(t, withLineNumbers(t, "always"), 120, 32, threeTabs)
	openFloat(t, h)
	// Each terminal gives up the gutter's 6 columns (5 digits and a space).
	show := h.srv.last(t, protocol.TypeShow)
	if show.Shown[0].Cols != 90-6 || show.Shown[1].Cols != 74-6 {
		t.Fatalf("show %+v", show)
	}
	msg := screenOf("fa", 21, map[int]string{0: "float-line"})
	msg.History = 50
	h.server(msg)
	h.update(wheel(true, 60, 10))
	if !h.m.scroll.on || h.m.scroll.tab != "fa" {
		t.Fatalf("the wheel scrolled %q back (on %v)", h.m.scroll.tab, h.m.scroll.on)
	}
	if q := h.srv.last(t, protocol.TypeHistory); q.Tab != "fa" {
		t.Fatalf("history asked of %q", q.Tab)
	}
}

func TestKeysTypedWhileTheFloatStartsReachIt(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`, "l", "s", "enter")
	h.update(tea.PasteMsg{Content: "pasted"})
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
			t.Fatalf("sent before the float came: %+v", m)
		}
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	var got []string
	showFirst := false
	for _, m := range h.srv.take() {
		switch m.Type {
		case protocol.TypeShow:
			showFirst = len(got) == 0
		case protocol.TypeKey:
			if m.Tab != "fa" {
				t.Fatalf("key went to %q", m.Tab)
			}
			got = append(got, m.Key.Text+string(m.Key.Code))
		case protocol.TypePaste:
			if m.Tab != "fa" {
				t.Fatalf("paste went to %q", m.Tab)
			}
			got = append(got, "paste:"+m.Text)
		}
	}
	want := []string{"ll", "ss", string(tea.KeyEnter), "paste:pasted"}
	if !showFirst || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("sent %q (show first %v), want %q", got, showFirst, want)
	}
}

func TestKeysHeldForAFloatAreDroppedWhenItHides(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`, "l", `ctrl+\`)
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	h.srv.none(t, protocol.TypeKey)
}

func TestKeysHeldForAFloatAreCapped(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press(`ctrl+\`, "l")
	h.update(tea.PasteMsg{Content: strings.Repeat("x", 5000)})
	if !strings.Contains(h.plain(), "dropped") {
		t.Fatalf("no strip message:\n%s", h.plain())
	}
	h.press("s")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(floatOf("fa", "a", 3))})
	var keys []string
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypePaste {
			t.Fatal("the paste past the limit was sent")
		}
		if m.Type == protocol.TypeKey {
			keys = append(keys, m.Key.Text)
		}
	}
	if strings.Join(keys, "") != "ls" {
		t.Fatalf("keys %q", keys)
	}
}

func TestClosingTheOwnerWithItsFloatShowingHidesIt(t *testing.T) {
	for _, floatFirst := range []bool{true, false} {
		h := start(t, testSettings(t), 120, 30, threeTabs)
		openFloat(t, h)
		withoutA := threeTabs[1:3:3]
		if floatFirst {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
		} else {
			h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(withoutA, floatOf("fa", "a", 3))})
		}
		h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withoutA})
		if h.m.floatShown || h.m.focused != "b" {
			t.Fatalf("float first %v: shown %v, focused %q", floatFirst, h.m.floatShown, h.m.focused)
		}
		h.srv.none(t, protocol.TypeNew)
	}
}

func TestARefusalOnlyCancelsItsOwnAsk(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`)
	first := h.srv.last(t, protocol.TypeNew)
	h.press("ctrl+shift+n")
	second := h.srv.last(t, protocol.TypeNew)
	h.server(protocol.Message{Type: protocol.TypeError, ID: first.ID, Text: "no"})
	if !h.m.floatShown {
		t.Fatal("an old refusal hid the float")
	}
	h.server(protocol.Message{Type: protocol.TypeError, ID: second.ID, Text: "no"})
	if h.m.floatShown {
		t.Fatal("its own refusal didn't hide it")
	}
}

func TestNoFloatInATinyWindow(t *testing.T) {
	h := start(t, testSettings(t), 40, 5, threeTabs)
	h.srv.take()
	h.press(`ctrl+\`)
	h.srv.none(t, protocol.TypeNew)
	if h.m.floatShown || !strings.Contains(h.plain(), "too small") {
		t.Fatalf("shown %v:\n%s", h.m.floatShown, h.plain())
	}
	// Shrinking the window while it shows hides it.
	h = start(t, testSettings(t), 40, 8, threeTabs)
	openFloat(t, h)
	h.update(tea.WindowSizeMsg{Width: 40, Height: 5})
	if h.m.floatShown {
		t.Fatal("still shown in a tiny window")
	}
	for i, r := range h.view() {
		if i < 4 && strings.Contains(ansi.Strip(r), "hide") {
			t.Fatalf("box drawn:\n%s", h.plain())
		}
	}
}

func TestCloseTabWithTheFloatShowingClosesTheFloat(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.press("ctrl+space", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa" {
		t.Fatalf("closed %q, want the float", c.Tab)
	}
	if h.m.floatShown || h.m.focused != "a" {
		t.Fatalf("shown %v, focused %q", h.m.floatShown, h.m.focused)
	}

	// Something running in it: asked first.
	busy := floatOf("fa", "a", 3)
	busy.Running = true
	h = start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: withFloats(busy)})
	h.srv.take()
	h.press("ctrl+space", "x")
	h.srv.none(t, protocol.TypeClose)
	if !strings.Contains(h.plain(), "Close ⌗ 1 zsh? y/n") {
		t.Fatalf("no question:\n%s", h.plain())
	}
	h.press("y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "fa" {
		t.Fatalf("closed %q", c.Tab)
	}
}

func TestTabBarCloseWithTheFloatShowingClosesTheTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	openFloat(t, h)
	h.srv.take()
	h.press("ctrl+shift+b", "x") // tab a is idle, so it closes without asking
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" {
		t.Fatalf("closed %q, want the tab", c.Tab)
	}
}
