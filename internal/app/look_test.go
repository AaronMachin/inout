package app

import (
	"flag"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// update rewrites the golden views: go test ./internal/app -run TestLook -update
var update = flag.Bool("update", false, "rewrite the golden views in testdata")

// lookTabs are four tabs in two projects, one with a CJK name.
var lookTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout", Project: "/home/me/inout", Colour: "#ff7eb6", Order: 0},
	{ID: "b", Name: "stage 1 plan", Kind: "claude", Cwd: "/home/me/inout", Project: "/home/me/inout", Colour: "#ff7eb6", Running: true, Order: 1},
	{ID: "c", Name: "日本語のメモ", Kind: "shell", Cwd: "/home/me/notes/日記", Project: "/home/me/notes", Colour: "#7dcfff", Order: 2},
	{ID: "d", Name: "make test", Kind: "shell", Cwd: "/home/me/notes", Project: "/home/me/notes", Colour: "#7dcfff", Running: true, Order: 3},
}

// lookScreen is what tab b's program shows.
var lookScreen = []string{
	"> write the stage 1 plan, keep it to signatures and tests",
	"",
	"⏺ I'm using the writing-plans skill to create the implementation plan.",
	"",
	"\x1b[38;2;158;206;106m⏺\x1b[m Read(docs/specs/inout-design.md)",
	"  ⎿ Read 171 lines",
}

// lookHarness is the 120×30 window of the mockup, on tab b with its screen.
func lookHarness(t *testing.T) *harness {
	t.Helper()
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 120, 30, lookTabs)
	h.press("ctrl+b", "2")
	_, rows := h.m.tabArea()
	lines := map[int]string{}
	for i, l := range lookScreen {
		lines[i] = l
	}
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "b", Rows: rows, Full: true, Lines: lines,
		Cursor: &protocol.Cursor{X: 2, Y: len(lookScreen)}})
	return h
}

// golden compares the plain view with testdata/<name>.golden, or writes it with -update.
func golden(t *testing.T, h *harness, name string) {
	t.Helper()
	got := h.plain() + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden view (run with -update after checking it):\n--- got\n%s--- want\n%s", name, got, want)
	}
	// Wide characters keep every border in its column: each row of the bar
	// and the frame is the window's width, ending on the frame's border.
	for i, l := range strings.Split(h.plain(), "\n")[:29] {
		if w := ansi.StringWidth(l); w != 120 || !strings.ContainsAny(ansi.Cut(l, 119, 120), "│╮╯") {
			t.Errorf("%s: row %d is %d wide: %q", name, i, w, l)
		}
	}
}

// screenOfView draws the view into a 120×30 cell buffer, to read each cell's colours.
func screenOfView(h *harness) uv.ScreenBuffer {
	buf := uv.NewScreenBuffer(h.m.w, h.m.h)
	uv.NewStyledString(h.m.View().Content).Draw(buf, buf.Bounds())
	return buf
}

// at finds the first cell showing text in the view, as x, y.
func at(t *testing.T, h *harness, text string) (int, int) {
	t.Helper()
	for y, l := range strings.Split(h.plain(), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("%q isn't on screen:\n%s", text, h.plain())
	return 0, 0
}

func sameColour(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	r1, g1, b1, _ := a.RGBA()
	r2, g2, b2, _ := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2
}

// wantCell checks the colours of the cell at x, y; a nil colour isn't checked.
func wantCell(t *testing.T, buf uv.ScreenBuffer, what string, x, y int, fg, bg color.Color) {
	t.Helper()
	c := buf.CellAt(x, y)
	if c == nil {
		t.Fatalf("%s: no cell at %d,%d", what, x, y)
	}
	if fg != nil && !sameColour(c.Style.Fg, fg) {
		t.Errorf("%s at %d,%d (%q): foreground %v, want %v", what, x, y, c.Content, c.Style.Fg, fg)
	}
	if bg != nil && !sameColour(c.Style.Bg, bg) {
		t.Errorf("%s at %d,%d (%q): background %v, want %v", what, x, y, c.Content, c.Style.Bg, bg)
	}
}

func TestLookMain(t *testing.T) {
	h := lookHarness(t)
	golden(t, h, "main")

	th := theme.Default()
	pink, blue := lipgloss.Color("#ff7eb6"), lipgloss.Color("#7dcfff")
	buf := screenOfView(h)
	x, y := at(t, h, "InOut")
	wantCell(t, buf, "the app's name", x, y, th.Accent, th.Surface)
	wantCell(t, buf, "the bar's border", 0, 0, th.Border, nil)
	x, y = at(t, h, "2  stage 1 plan")
	wantCell(t, buf, "the selected tab's number", x, y, th.Muted, th.Selected)
	wantCell(t, buf, "the selected tab's name", x+3, y, th.Text, th.Selected)
	wantCell(t, buf, "the selected tab's edge", 1, y, nil, pink)
	_, y = at(t, h, "日本語のメモ")
	wantCell(t, buf, "the other project's edge", 1, y, nil, blue)
	x, y = at(t, h, "running")
	wantCell(t, buf, "a running shell", x, y, th.Running, th.Surface)
	x, y = at(t, h, "idle")
	wantCell(t, buf, "an idle shell", x, y, th.Muted, th.Surface)

	// The frame round the terminal, and its title, take the tab's project colour.
	wantCell(t, buf, "the frame's corner", 28, 0, pink, nil)
	wantCell(t, buf, "the frame's side", 28, 5, pink, nil)
	x, y = at(t, h, "2 · stage 1 plan · ~/inout")
	if y != 0 {
		t.Errorf("the frame's title is on row %d, want the top edge", y)
	}
	wantCell(t, buf, "the frame's title", x, y, pink, nil)
	x, y = at(t, h, "ctrl+b")
	wantCell(t, buf, "a key in the strip", x, y, th.Accent, nil)
	wantCell(t, buf, "its label", x+len("ctrl+b "), y, th.Muted, nil)
}

func TestLookFrameFollowsTheFocusedTab(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+b", "3")
	buf := screenOfView(h)
	wantCell(t, buf, "the frame", 28, 0, lipgloss.Color("#7dcfff"), nil)
	if _, y := at(t, h, "3 · 日本語のメモ · ~/notes/日記"); y != 0 {
		t.Errorf("the title is on row %d", y)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append([]protocol.TabInfo{
		{ID: "x", Name: "new", Kind: "shell", Cwd: "/tmp", Order: 9}}, lookTabs...)})
	h.press("ctrl+b", "5")
	wantCell(t, screenOfView(h), "a tab with no project yet", 28, 0, theme.Default().Muted, nil)
}

func TestLookKeyPopup(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+b")
	golden(t, h, "popup")
	th := theme.Default()
	x, y, w, ht := h.m.popupRect()
	buf := screenOfView(h)
	wantCell(t, buf, "the popup's border", x, y, th.Accent, nil)
	wantCell(t, buf, "inside the popup", x+w-2, y+ht-2, nil, th.Raised)
	if x != 0 || y+ht != 30-1 {
		t.Errorf("the popup isn't on the strip at the bottom-left: x=%d y=%d w=%d h=%d", x, y, w, ht)
	}
	wantCell(t, buf, "the prefix badge under the popup", 1, 29, nil, th.Accent)
}

func TestLookPalette(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+alt+p")
	golden(t, h, "palette")
	th := theme.Default()
	x, y, _, _ := h.m.paletteRect()
	buf := screenOfView(h)
	wantCell(t, buf, "the palette's border", x, y, th.Accent, nil)
	wantCell(t, buf, "the palette's query row", x+1, y+1, nil, th.Raised)
	_, sy := at(t, h, "❯")
	for row := sy + 1; row < 30; row++ {
		if c := buf.CellAt(x+2, row); c != nil && sameColour(c.Style.Bg, th.Highlight) {
			return
		}
	}
	t.Error("no chosen row in the highlight colour")
}

func TestLookRail(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+b", "R")
	golden(t, h, "rail")
	buf := screenOfView(h)
	wantCell(t, buf, "the app's initials", 1, 1, theme.Default().Accent, nil)
	wantCell(t, buf, "the frame beside the rail", 4, 0, lipgloss.Color("#ff7eb6"), nil)
}

func TestLookFloat(t *testing.T) {
	h := lookHarness(t)
	h.srv.take()
	h.press(`ctrl+\`)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(lookTabs[:4:4],
		protocol.TabInfo{ID: "fb", Name: "sh", Kind: "shell", Cwd: "/home/me/inout", FloatOf: "b", Order: 4})})
	_, rows := h.m.floatInner()
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "fb", Rows: rows, Full: true,
		Lines: map[int]string{0: "$ git status --short", 1: " M internal/app/view.go"}, Cursor: &protocol.Cursor{Y: 2}})
	golden(t, h, "float")
}

func TestLookCopyMode(t *testing.T) {
	h := lookHarness(t)
	h.press("ctrl+x")
	golden(t, h, "copy")
	th := theme.Default()
	x, y := at(t, h, "COPY")
	wantCell(t, screenOfView(h), "the COPY badge", x, y, th.Background, th.CopyBadge)
}
