package app

import (
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

func noVim(t *testing.T) (s settings.Settings) {
	t.Helper()
	s = testSettings(t)
	s.Vim = false
	return s
}

func typeText(h *harness, s string) {
	for _, r := range s {
		// A real terminal sends a space with its text.
		h.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// rowsOf is the palette box's rows, without the tab bar beside it or the
// frame above it.
func rowsOf(h *harness) []string {
	x, y, w, ht := h.m.paletteRect()
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[y : y+ht] {
		r := []rune(l)
		out = append(out, string(r[min(x, len(r)):min(x+w, len(r))]))
	}
	return out
}

func indexOfRow(rows []string, sub string) int {
	for i, r := range rows {
		if strings.Contains(r, sub) {
			return i
		}
	}
	return -1
}

func TestPaletteListsTabsThenActions(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+alt+p")
	if h.m.mode != modePalette {
		t.Fatal("ctrl+alt+p should open the palette")
	}
	rows := rowsOf(h)
	zsh, claude, logs := indexOfRow(rows, "zsh"), indexOfRow(rows, "claude"), indexOfRow(rows, "logs")
	newTab, quit := indexOfRow(rows, "New tab"), indexOfRow(rows, "Quit InOut")
	if zsh < 0 || claude < 0 || logs < 0 || newTab < 0 || quit < 0 {
		t.Fatalf("missing rows:\n%s", h.plain())
	}
	if !(zsh < claude && claude < logs && logs < newTab && newTab < quit) {
		t.Fatalf("tabs then actions, in order:\n%s", h.plain())
	}
	if !strings.Contains(rows[newTab], "ctrl+t") {
		t.Fatalf("an action shows its key: %q", rows[newTab])
	}
	if !strings.Contains(rows[indexOfRow(rows, "Close tab")], "ctrl+b x") {
		t.Fatalf("an action with no direct key shows the prefix form: %q", rows[indexOfRow(rows, "Close tab")])
	}
	if !strings.Contains(rows[zsh], "one") || !strings.Contains(rows[claude], "two") {
		t.Fatalf("a tab shows its project on the right: %q %q", rows[zsh], rows[claude])
	}
	if !strings.Contains(h.plain(), "❯") {
		t.Fatal("the query starts with the ❯ prompt")
	}
}

func TestPaletteScrollsToTheSelection(t *testing.T) {
	h := start(t, testSettings(t), 120, 20, threeTabs)
	h.press("ctrl+alt+p", "end")
	if !strings.Contains(strings.Join(rowsOf(h), "\n"), "Quit InOut") {
		t.Fatalf("the last row scrolls into view:\n%s", h.plain())
	}
	h.press("home")
	if !strings.Contains(strings.Join(rowsOf(h), "\n"), "TABS") {
		t.Fatalf("and back up with its title:\n%s", h.plain())
	}
}

func TestPaletteShowsOverriddenKeys(t *testing.T) {
	s := testSettings(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n"}
	h := start(t, s, 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	rows := rowsOf(h)
	if r := rows[indexOfRow(rows, "New tab")]; !strings.Contains(r, "ctrl+n") || strings.Contains(r, "ctrl+t") {
		t.Fatalf("the user's key: %q", r)
	}
}

func TestPaletteOpensFromThePrefix(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+b", "/")
	if h.m.mode != modePalette || !strings.Contains(h.plain(), "❯") {
		t.Fatalf("prefix / opens it with ❯:\n%s", h.plain())
	}
	h.press("esc", "esc")
	if h.m.mode != modeTab {
		t.Fatal("esc twice closes with vim on")
	}
	h.press("ctrl+b", ":")
	rows := rowsOf(h)
	if h.m.mode != modePalette || strings.Contains(h.plain(), "❯") || !strings.Contains(strings.Join(rows, "\n"), ":") {
		t.Fatalf("prefix : opens it with a : prompt in vim mode:\n%s", h.plain())
	}
}

func TestPaletteFuzzyMatch(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "zsh", Kind: "shell", Order: 0},
		{ID: "b", Name: "Kitty key encoding", Kind: "shell", Order: 1},
		{ID: "c", Name: "keep it tidy", Kind: "shell", Order: 2},
	}
	h := start(t, testSettings(t), 120, 40, tabs)
	h.press("ctrl+alt+p")
	typeText(h, "kit")
	rows := rowsOf(h)
	kitty := indexOfRow(rows, "Kitty key encoding")
	if kitty < 0 || indexOfRow(rows, "zsh") >= 0 {
		t.Fatalf("non-matches go:\n%s", h.plain())
	}
	if other := indexOfRow(rows, "keep it tidy"); other >= 0 && other < kitty {
		t.Fatalf("the best match is first:\n%s", h.plain())
	}
	h.press("enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" {
		t.Fatalf("enter opens the highlighted tab: %+v", s)
	}
	if h.m.mode != modeTab {
		t.Fatal("it closes")
	}
}

func TestPaletteEnterRunsAction(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "new tab")
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("New tab: %+v", n)
	}
	h.press("ctrl+alt+p")
	typeText(h, "new cl")
	h.press("enter")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" {
		t.Fatalf("New Claude tab: %+v", n)
	}
}

func TestPaletteActionDoesWhatItsKeyDoes(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "next")
	h.press("enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" {
		t.Fatalf("Next tab: %+v", s)
	}
	// Close tab on a running tab asks first, as its key does.
	h.press("ctrl+alt+p")
	typeText(h, "close")
	h.press("enter")
	if h.m.mode != modeConfirm {
		t.Fatalf("mode %v", h.m.mode)
	}
	h.press("n")
	if h.m.mode != modeTab {
		t.Fatal("back to the tab")
	}
	// An action with no handler yet is listed and does nothing.
	h.press("ctrl+alt+p")
	typeText(h, "zoom")
	h.press("enter")
	if h.m.mode != modeTab {
		t.Fatal("it closes")
	}
}

func TestPaletteArgumentsOnlyFromTheColon(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "tab left")
	if indexOfRow(rowsOf(h), "tab left") < 0 {
		t.Fatal("the query stays whole")
	}
	h.press("enter")
	h.srv.none(t, protocol.TypeRename)
	// With the : key, a first word that isn't the start of the action's name isn't a command.
	h.press("ctrl+b", ":")
	typeText(h, "tab left")
	h.press("enter")
	h.srv.none(t, protocol.TypeRename)
	// And a prefix of it is.
	h.press("ctrl+b", ":")
	typeText(h, "ren x")
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Name != "x" {
		t.Fatalf("%+v", r)
	}
}

func TestPaletteLeftRightMoveTheQuery(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 40, threeTabs)
		h.press("ctrl+alt+p")
		typeText(h, "ab")
		h.press("left")
		typeText(h, "x")
		if got := h.m.palette.input.Value(); got != "axb" {
			t.Fatalf("vim %v: left: %q", vim, got)
		}
		h.press("right", "right")
		typeText(h, "y")
		if got := h.m.palette.input.Value(); got != "axby" {
			t.Fatalf("vim %v: right: %q", vim, got)
		}
	}
}

func TestPaletteHasNoGoToTabActions(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+alt+p")
	if strings.Contains(h.plain(), "Go to tab") {
		t.Fatal("the tab section opens tabs")
	}
}

func TestPaletteLeavesAScrolledBackTabAlone(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	h.m.scroll.on = true
	typeText(h, "ab")
	if !h.m.scroll.on {
		t.Fatal("a key typed in the palette sent the tab under it back to live")
	}
}

func TestPaletteRenameArgument(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+b", ":")
	typeText(h, "rename holder ring")
	h.press("enter")
	r := h.srv.last(t, protocol.TypeRename)
	if r.Tab != "a" || r.Name != "holder ring" {
		t.Fatalf("rename: %+v", r)
	}
	if h.m.mode != modeTab {
		t.Fatal("closed")
	}
	// Without an argument it opens the rename field, as its key does.
	h.press("ctrl+alt+p")
	typeText(h, "rename")
	h.press("enter")
	if h.m.mode != modeRename {
		t.Fatalf("mode %v", h.m.mode)
	}
}

func TestPaletteLettersGoToQuery(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	h.press("j", "k", "g")
	if got := h.m.palette.input.Value(); got != "jkg" {
		t.Fatalf("query %q", got)
	}
	before := h.m.palette.sel
	h.press("ctrl+j")
	h.press("ctrl+k")
	h.press("down")
	h.press("up")
	if h.m.palette.sel != before {
		// jkg matches little, but the moves must not change the query.
		t.Logf("sel moved %d -> %d", before, h.m.palette.sel)
	}
	if got := h.m.palette.input.Value(); got != "jkg" {
		t.Fatalf("the move keys leave the query: %q", got)
	}
}

func TestPaletteMovesWithAlwaysKeysAndCtrlJK(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 40, threeTabs)
		h.press("ctrl+alt+p")
		if h.m.palette.sel != 0 {
			t.Fatal("starts on the first row")
		}
		h.press("down")
		h.press("ctrl+j")
		h.press("ctrl+n")
		if h.m.palette.sel != 3 {
			t.Fatalf("vim %v: sel %d", vim, h.m.palette.sel)
		}
		h.press("ctrl+k")
		h.press("up")
		h.press("ctrl+p")
		if h.m.palette.sel != 0 {
			t.Fatalf("vim %v: sel %d", vim, h.m.palette.sel)
		}
		h.press("end")
		if want := len(h.m.paletteResults()) - 1; h.m.palette.sel != want {
			t.Fatalf("end: %d want %d", h.m.palette.sel, want)
		}
		h.press("home")
		if h.m.palette.sel != 0 {
			t.Fatal("home")
		}
	}
}

func TestPaletteTabJumpsSection(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p", "tab")
	res := h.m.paletteResults()
	if res[h.m.palette.sel].tab != -1 || res[h.m.palette.sel].action != keys.NewTab {
		t.Fatalf("tab goes to the first action: %+v", res[h.m.palette.sel])
	}
	h.press("tab")
	if h.m.palette.sel != 0 {
		t.Fatal("and round again to the tabs")
	}
}

func TestPaletteEscWithVimOff(t *testing.T) {
	h := start(t, noVim(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p", "esc")
	if h.m.mode != modeTab {
		t.Fatal("esc closes at once with vim off")
	}
	h.press("ctrl+alt+p")
	typeText(h, "j")
	if h.m.palette.input.Value() != "j" {
		t.Fatal("letters go to the query")
	}
}

func TestPaletteVimNormalMoves(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "tab")
	h.press("esc")
	if h.m.mode != modePalette || !h.m.palette.input.Normal() {
		t.Fatal("esc in insert goes to normal")
	}
	last := len(h.m.paletteResults()) - 1
	h.press("j")
	if h.m.palette.sel != 1 || h.m.palette.input.Value() != "tab" {
		t.Fatalf("j moves the results: sel %d", h.m.palette.sel)
	}
	h.press("j", "k")
	if h.m.palette.sel != 1 {
		t.Fatalf("k: %d", h.m.palette.sel)
	}
	h.press("G")
	if h.m.palette.sel != last {
		t.Fatalf("G: %d want %d", h.m.palette.sel, last)
	}
	h.press("g", "g")
	if h.m.palette.sel != 0 {
		t.Fatal("gg")
	}
	h.press("i", "s")
	if h.m.palette.input.Value() != "tasb" {
		t.Fatalf("i goes back to insert, where letters type: %q", h.m.palette.input.Value())
	}
	h.press("esc", "esc")
	if h.m.mode != modeTab {
		t.Fatal("esc in normal closes")
	}
}

func TestPaletteVimNormalEditsTheQuery(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.press("ctrl+alt+p")
	typeText(h, "ab cd")
	h.press("esc", "0", "x")
	if got := h.m.palette.input.Value(); got != "b cd" {
		t.Fatalf("0 x: %q", got)
	}
	h.press("d", "w")
	if got := h.m.palette.input.Value(); got != "cd" {
		t.Fatalf("dw: %q", got)
	}
	h.press("c", "w")
	typeText(h, "z")
	if got := h.m.palette.input.Value(); got != "z" || h.m.palette.input.Normal() {
		t.Fatalf("cw: %q", got)
	}
	h.press("esc", "h", "i", "y")
	if got := h.m.palette.input.Value(); got != "yz" {
		t.Fatalf("h then i: %q", got)
	}
	h.press("esc", "$", "a")
	typeText(h, "!")
	if got := h.m.palette.input.Value(); got != "yz!" {
		t.Fatalf("$ then a: %q", got)
	}
	h.press("esc", "b", "x")
	if got := h.m.palette.input.Value(); got != "z!" {
		t.Fatalf("b x: %q", got)
	}
}

func TestPaletteTakesAPaste(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	h.update(tea.PasteMsg{Content: "hello"})
	if h.m.palette.input.Value() != "hello" {
		t.Fatal("the paste goes to the query")
	}
	h.srv.none(t, protocol.TypePaste)
}

func TestPaletteKeysNeverReachTheTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.srv.take()
	h.press("ctrl+alt+p")
	typeText(h, "abc")
	h.press("esc", "esc")
	h.srv.none(t, protocol.TypeKey)
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "x" {
		t.Fatal("once closed, keys go to the tab again")
	}
}

func TestPaletteProjectComesFromTheServer(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "one", Kind: "shell", Cwd: "/work/my-repo/pkg/deep", Project: "/work/my-repo", Order: 0},
		{ID: "b", Name: "two", Kind: "shell", Cwd: "/work/plain-dir", Order: 1},
	}
	h := start(t, testSettings(t), 120, 40, tabs)
	h.press("ctrl+alt+p")
	rows := rowsOf(h)
	if one := rows[indexOfRow(rows, "one")]; !strings.Contains(one, "my-repo") || strings.Contains(one, "deep") {
		t.Errorf("a tab shows the base name of its project's root: %q", one)
	}
	if two := rows[indexOfRow(rows, "two")]; strings.Contains(two, "plain-dir") {
		t.Errorf("no project yet means nothing on the right, not a guess from the folder: %q", two)
	}
}

func TestPaletteFitsSmallWindows(t *testing.T) {
	h := start(t, testSettings(t), 40, 8, threeTabs)
	h.press("ctrl+alt+p")
	rows := h.view()
	if len(rows) != 8 {
		t.Fatalf("%d rows", len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w > 40 {
			t.Fatalf("row %d is %d wide: %q", i, w, r)
		}
	}
	if !strings.Contains(h.plain(), "❯") {
		t.Fatal("still shows the query")
	}
	// Tall and wide: at most 100 columns and 70% of the height.
	h = start(t, testSettings(t), 200, 50, threeTabs)
	h.press("ctrl+alt+p")
	var grid [][]rune
	for _, r := range strings.Split(h.plain(), "\n") {
		grid = append(grid, []rune(r))
	}
	// Runes are one cell each in these rows, apart from the prompt.
	qrow, qcol := -1, -1
	for y, row := range grid {
		for x, r := range row {
			if r == '❯' {
				qrow, qcol = y, x
			}
		}
	}
	if qrow < 0 {
		t.Fatal("no query row")
	}
	left, right := qcol, qcol
	for grid[qrow][left] != '│' {
		left--
	}
	for grid[qrow][right] != '│' {
		right++
	}
	top, bottom := qrow, qrow
	for grid[top][left] != '╭' {
		top--
	}
	for grid[bottom][left] != '╰' {
		bottom++
	}
	if w, ht := right-left+1, bottom-top+1; w != 100 || ht != 32 {
		t.Fatalf("palette box %d wide, %d tall; want 100 and 70%% of the tab's 47", w, ht)
	}
	if mid := (left + right) / 2; mid < 29+(200-30)/2-2 || mid > 29+(200-30)/2+2 {
		t.Fatalf("not centred over the tab area: %d", mid)
	}
}

// sgrColours reads the colours a styled string sets, as "38;2;r;g;b" runs.
func firstSGR(t *testing.T, s string) string {
	t.Helper()
	s = strings.TrimPrefix(s, "\x1b[38;2;139;144;168m") // the muted colour Dim starts with
	i := strings.Index(s, "\x1b[")
	if i < 0 {
		t.Fatalf("no escape in %q", s)
	}
	j := strings.IndexByte(s[i:], 'm')
	return s[i+2 : i+j]
}

func TestDimLowersColours(t *testing.T) {
	red := "\x1b[38;2;200;100;50mred\x1b[0m"
	got := Dim(red, 0.3)
	if ansi.Strip(got) != "red" {
		t.Fatalf("text changed: %q", got)
	}
	if p := firstSGR(t, got); p != "38;2;140;70;35" {
		t.Fatalf("fg %q", p)
	}
	// Background, 256-colour and the basic 16 all go to truecolour, darker.
	if p := firstSGR(t, Dim("\x1b[48;2;100;100;100mx", 0.5)); p != "48;2;50;50;50" {
		t.Fatalf("bg %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[38;5;196mx", 0.5)); p != "38;2;128;0;0" {
		t.Fatalf("256: %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[1;31mx", 0.5)); !strings.HasPrefix(p, "1;38;2;") || strings.Contains(p, "31") {
		t.Fatalf("basic: %q", p)
	}
	if p := firstSGR(t, Dim("\x1b[101mx", 0.5)); !strings.HasPrefix(p, "48;2;") {
		t.Fatalf("bright bg: %q", p)
	}
}

func TestDimPlainCellsBecomeMuted(t *testing.T) {
	got := Dim("plain \x1b[1mbold\x1b[0m again", 0.3)
	if ansi.Strip(got) != "plain bold again" {
		t.Fatalf("text changed: %q", got)
	}
	// 8b90a8 is the muted colour: 139,144,168.
	if !strings.HasPrefix(got, "\x1b[38;2;139;144;168m") || strings.Count(got, "38;2;139;144;168") != 2 {
		t.Fatalf("plain text and the text after a reset take the muted colour: %q", got)
	}
}

func TestDimKeepsWideCharactersAligned(t *testing.T) {
	row := "\x1b[38;2;200;0;0m日本語\x1b[0m ab \x1b[48;5;21m界\x1b[0m"
	got := Dim(row, 0.3)
	if ansi.Strip(got) != ansi.Strip(row) || ansi.StringWidth(got) != ansi.StringWidth(row) {
		t.Fatalf("width %d vs %d: %q", ansi.StringWidth(got), ansi.StringWidth(row), got)
	}
}

func TestDimLeavesOtherSequencesAlone(t *testing.T) {
	in := "\x1b]8;;http://x\x07link\x1b]8;;\x07\x1b[2J"
	got := Dim(in, 0.3)
	if !strings.Contains(got, "\x1b]8;;http://x\x07link\x1b]8;;\x07") || !strings.Contains(got, "\x1b[2J") {
		t.Fatalf("%q", got)
	}
}

func TestPaletteDimsTheTabUnderneath(t *testing.T) {
	h := start(t, testSettings(t), 120, 40, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 39, Full: true,
		Lines: map[int]string{0: "\x1b[38;2;255;0;0mhello"}})
	if !strings.Contains(h.m.View().Content, "255;0;0") {
		t.Fatal("the tab is bright without the palette")
	}
	h.press("ctrl+alt+p")
	c := h.m.View().Content
	if strings.Contains(c, "255;0;0") || !strings.Contains(c, "hello") {
		t.Fatal("dimmed but still there")
	}
	// It keeps updating underneath.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 39,
		Lines: map[int]string{0: "world"}})
	if !strings.Contains(h.plain(), "world") {
		t.Fatal("the screen keeps updating under the palette")
	}
}

// manyTabs is n tabs named after letters, so a typed number can only match
// by position unless a name is given a digit.
func manyTabs(n int, names map[int]string) []protocol.TabInfo {
	var out []protocol.TabInfo
	for i := 0; i < n; i++ {
		name := "tab" + strings.Repeat("x", i+1)
		if s, ok := names[i+1]; ok {
			name = s
		}
		out = append(out, protocol.TabInfo{ID: "id" + strconv.Itoa(i+1), Name: name, Kind: "shell", Order: i})
	}
	return out
}

func TestPaletteNumberFindsTheTab(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, c := range []struct {
			query string
			want  int
		}{{"2", 2}, {"12", 12}, {" 2 ", 2}, {"1", 1}} {
			s := testSettings(t)
			s.Vim = vim
			h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "SD-2 work"}))
			h.press("ctrl+alt+p")
			typeText(h, c.query)
			res := h.m.paletteResults()
			if len(res) == 0 || res[0].tab != c.want-1 {
				t.Fatalf("vim %v %q: first result %+v, want tab %d", vim, c.query, res[:min(len(res), 1)], c.want)
			}
			if h.m.palette.sel != 0 {
				t.Fatalf("vim %v %q: highlight on row %d", vim, c.query, h.m.palette.sel)
			}
			if !strings.Contains(res[0].label, strconv.Itoa(c.want)+"  ") {
				t.Fatalf("vim %v %q: tab result shows its number: %q", vim, c.query, res[0].label)
			}
		}
	}
}

func TestPaletteNumberStillMatchesNames(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "SD-2 work"}))
		h.press("ctrl+alt+p")
		typeText(h, "2")
		var seen bool
		for _, it := range h.m.paletteResults() {
			seen = seen || it.tab == 4
		}
		if !seen {
			t.Fatalf("vim %v: SD-2 should still match the number 2", vim)
		}
	}
}

func TestPaletteNumberWithNoSuchTabIsFuzzy(t *testing.T) {
	for _, vim := range []bool{true, false} {
		s := testSettings(t)
		s.Vim = vim
		h := start(t, s, 120, 60, manyTabs(12, map[int]string{5: "SD-13 work"}))
		h.press("ctrl+alt+p")
		typeText(h, "13")
		res := h.m.paletteResults()
		if len(res) != 1 || res[0].tab != 4 {
			t.Fatalf("vim %v: 13 has no tab, so only the name match: %+v", vim, res)
		}
	}
}

func TestPaletteNumberEnterOpensTheTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, manyTabs(12, nil))
	h.press("ctrl+alt+p")
	typeText(h, "12")
	h.press("enter")
	if h.m.focused != "id12" {
		t.Fatalf("focused %q, want id12", h.m.focused)
	}
}
