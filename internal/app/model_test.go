package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

type fakeServer struct {
	mu   sync.Mutex
	sent []protocol.Message
	msgs chan protocol.Message
}

func newFake() *fakeServer { return &fakeServer{msgs: make(chan protocol.Message, 16)} }

func (f *fakeServer) Send(m protocol.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return nil
}

func (f *fakeServer) Messages() <-chan protocol.Message { return f.msgs }

// take returns what was sent since the last take.
func (f *fakeServer) take() []protocol.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func (f *fakeServer) last(t *testing.T, typ string) protocol.Message {
	t.Helper()
	sent := f.take()
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == typ {
			return sent[i]
		}
	}
	t.Fatalf("no %s message sent; sent %+v", typ, sent)
	return protocol.Message{}
}

func (f *fakeServer) none(t *testing.T, typ string) {
	t.Helper()
	for _, m := range f.take() {
		if m.Type == typ {
			t.Fatalf("a %s message was sent: %+v", typ, m)
		}
	}
}

func testSettings(t *testing.T) settings.Settings {
	t.Helper()
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// key builds a key press from its Bubble Tea name ("ctrl+shift+n", "enter", "j", "R").
func key(name string) tea.KeyPressMsg {
	var k tea.Key
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	if name == "+" {
		parts, base = nil, "+"
	}
	for _, p := range parts[:max(len(parts)-1, 0)] {
		switch p {
		case "ctrl":
			k.Mod |= tea.ModCtrl
		case "alt":
			k.Mod |= tea.ModAlt
		case "shift":
			k.Mod |= tea.ModShift
		}
	}
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "space": tea.KeySpace, "backspace": tea.KeyBackspace,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	}
	if r, ok := named[base]; ok {
		k.Code = r
	} else {
		k.Code = []rune(base)[0]
		if k.Mod == 0 {
			k.Text = base
		}
	}
	return tea.KeyPressMsg(k)
}

var threeTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Cwd: "/home/me/one", Project: "/home/me/one", Colour: "#7dcfff", Order: 0},
	{ID: "b", Name: "claude", Kind: "claude", Cwd: "/home/me/two", Project: "/home/me/two", Colour: "#e0af68", Running: true, Order: 1},
	{ID: "c", Name: "logs", Kind: "shell", Cwd: "/srv/three", Project: "/srv/three", Colour: "#9ece6a", Order: 2},
}

type harness struct {
	t      *testing.T
	m      *Model
	srv    *fakeServer
	copied []string             // what the window wrote to the clipboard
	rows   []protocol.PlainLine // tab a's lines held, history then screen, for pump
	// dropped is the lines that have left the top of tab a's history, and
	// keep is how many history lines it holds before more drop (0: no limit).
	dropped, keep int
}

func start(t *testing.T, s settings.Settings, w, h int, tabs []protocol.TabInfo) *harness {
	t.Helper()
	h0 := &harness{t: t, srv: newFake()}
	h0.m = New(h0.srv, Options{Settings: s, Home: "/home/me", Clipboard: func(text string) error {
		h0.copied = append(h0.copied, text)
		return nil
	}})
	h0.update(tea.WindowSizeMsg{Width: w, Height: h})
	h0.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	return h0
}

func (h *harness) update(msg tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	return cmd
}

func (h *harness) press(names ...string) tea.Cmd {
	h.t.Helper()
	var cmd tea.Cmd
	for _, n := range names {
		cmd = h.update(key(n))
	}
	return cmd
}

func (h *harness) server(m protocol.Message) {
	h.t.Helper()
	h.update(serverMsg{gen: h.m.gen, msg: m})
}

func (h *harness) view() []string {
	return strings.Split(h.m.View().Content, "\n")
}

func (h *harness) plain() string { return ansi.Strip(h.m.View().Content) }

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); ok {
		return true
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			if quits(c) {
				return true
			}
		}
	}
	return false
}

func TestFirstTabsShowsTheFirstTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	show := h.srv.last(t, protocol.TypeShow)
	if show.Focused != "a" || len(show.Shown) != 1 || show.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 90, Rows: 27}) {
		t.Fatalf("show %+v", show)
	}
	h.update(tea.WindowSizeMsg{Width: 50, Height: 20})
	show = h.srv.last(t, protocol.TypeShow)
	if show.Shown[0] != (protocol.ShownTab{Tab: "a", Cols: 48, Rows: 17}) {
		t.Fatalf("a narrow window has no tab bar, so the tab is the full width less its frame: %+v", show)
	}
}

func TestDirectKeys(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()

	h.press("ctrl+t")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "shell" {
		t.Fatalf("ctrl+t sent %+v", n)
	}

	h.press("ctrl+shift+n")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" || s.Shown[0].Tab != "b" {
		t.Fatalf("ctrl+shift+n: show %+v", s)
	}
	h.press("ctrl+shift+p", "ctrl+shift+p")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("ctrl+shift+p wraps round: %+v", s)
	}

	h.press("x")
	k := h.srv.last(t, protocol.TypeKey)
	if k.Tab != "c" || k.Key == nil || k.Key.Text != "x" || k.Key.Code != 'x' {
		t.Fatalf("a plain key: %+v", k)
	}

	h.press("shift+enter")
	k = h.srv.last(t, protocol.TypeKey)
	if k.Key.Code != tea.KeyEnter || tea.KeyMod(k.Key.Mod) != tea.ModShift {
		t.Fatalf("shift+enter: %+v", k.Key)
	}

	h.press("ctrl+shift+k")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "c" || mv.To != 1 {
		t.Fatalf("move earlier: %+v", mv)
	}
}

func TestVimKeysGoToTheTab(t *testing.T) {
	s := testSettings(t)
	if !s.Vim {
		t.Fatal("vim is on by default")
	}
	h := start(t, s, 120, 30, threeTabs)
	h.srv.take()
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" || k.Tab != "a" {
		t.Fatalf("j: %+v", k)
	}
}

func TestNewTabTakesFocus(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "c")
	if n := h.srv.last(t, protocol.TypeNew); n.Kind != "claude" {
		t.Fatalf("prefix c: %+v", n)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3], protocol.TabInfo{ID: "d", Name: "claude", Kind: "claude", Order: 3})})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "d" {
		t.Fatalf("the new tab should take focus: %+v", s)
	}
	// A tab another window made doesn't take focus.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: append(threeTabs[:3:3],
		protocol.TabInfo{ID: "d", Order: 3}, protocol.TabInfo{ID: "e", Order: 4})})
	h.srv.none(t, protocol.TypeShow)
	if h.m.focused != "d" {
		t.Fatal(h.m.focused)
	}
}

func TestPrefixKeys(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "3")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("prefix 3: %+v", s)
	}
	h.press("ctrl+b", "ctrl+b")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Code != 'b' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("the prefix twice sends the prefix: %+v", k)
	}
	h.press("ctrl+b", "ctrl+x")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Code != 'x' || tea.KeyMod(k.Key.Mod) != tea.ModCtrl {
		t.Fatalf("a direct key after the prefix goes to the tab: %+v", k)
	}
	h.press("ctrl+b", "ctrl+t")
	h.srv.none(t, protocol.TypeNew)
	h.press("ctrl+b", "g", "j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatalf("an unknown key after the prefix does nothing, and the next key goes to the tab: %+v", k)
	}
	if quits(h.press("ctrl+b", "d")) == false {
		t.Fatal("prefix d detaches")
	}
}

func TestCloseAsksWhenRunning(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.press("ctrl+b", "x")
	if !strings.Contains(h.plain(), "Close claude? y/n") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.press("n")
	h.srv.none(t, protocol.TypeClose)
	if strings.Contains(h.plain(), "Close claude?") {
		t.Fatal("n should cancel")
	}

	h.press("ctrl+b", "x", "y")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "b" {
		t.Fatalf("y: %+v", c)
	}

	// A tab with nothing running closes straight away.
	h.press("ctrl+b", "1", "ctrl+b", "x")
	if c := h.srv.last(t, protocol.TypeClose); c.Tab != "a" {
		t.Fatalf("idle close: %+v", c)
	}
}

func TestQuitAllAsksThenShutsDown(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "Q")
	if !strings.Contains(h.plain(), "Close every tab and stop InOut? y/n") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	if !quits(h.press("y")) {
		t.Fatal("y should quit")
	}
	h.srv.last(t, protocol.TypeShutdown)
}

func TestRename(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b", "r", "backspace", "backspace", "backspace")
	for _, r := range "work" {
		h.press(string(r))
	}
	h.srv.none(t, protocol.TypeKey)
	h.press("enter")
	if r := h.srv.last(t, protocol.TypeRename); r.Tab != "a" || r.Name != "work" {
		t.Fatalf("rename %+v", r)
	}
}

func TestTabBarMode(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+shift+b")
	if !strings.Contains(h.plain(), "Tab bar") {
		t.Fatalf("the strip names the mode:\n%s", h.plain())
	}
	h.press("j", "j", "k")
	h.srv.none(t, protocol.TypeKey)
	h.press("enter")
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "b" {
		t.Fatalf("enter opens the selected tab: %+v", s)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("after enter, keys go to the tab again")
	}
	h.press("ctrl+shift+b", "J")
	if mv := h.srv.last(t, protocol.TypeMove); mv.Tab != "b" || mv.To != 2 {
		t.Fatalf("J moves the selected tab later: %+v", mv)
	}
	h.press("down", "J")
	h.srv.none(t, protocol.TypeMove) // the last tab can't go later
	h.press("esc", "j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("esc goes back to the tab")
	}
}

func TestPopupAfterDelay(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 5
	h := start(t, s, 120, 30, threeTabs)
	h.server(screenOf("a", 29, map[int]string{0: "\x1b[31mred prompt\x1b[m $", 28: "last row of the screen"}))
	before := h.view()

	cmd := h.press("ctrl+b")
	if strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("the popup drew before the delay")
	}
	h.update(cmd())
	if !strings.Contains(h.plain(), "New Claude tab") {
		t.Fatalf("no popup after the delay:\n%s", h.plain())
	}
	x, y, _, ht := h.m.popupRect()
	after := h.view()
	for row := range before {
		if row >= y && row < y+ht || row == len(before)-1 { // the popup's rows, and the strip
			continue
		}
		if before[row] != after[row] {
			t.Fatalf("row %d changed under the popup:\n%q\n%q", row, before[row], after[row])
		}
	}
	if !strings.Contains(h.m.View().Content, "\x1b[31mred prompt") {
		t.Fatal("the screen behind should keep its colours")
	}
	if got := []rune(ansi.Strip(after[y]))[x]; got != '╭' {
		t.Fatalf("popup corner at %d,%d is %q", x, y, got)
	}

	// The screen keeps updating under the popup.
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 29, Lines: map[int]string{0: "updated row"}})
	if !strings.Contains(h.plain(), "updated row") || !strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("the screen should update with the popup up")
	}
	h.press("t")
	h.srv.last(t, protocol.TypeNew)
	if strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("the popup should close after a key")
	}
}

func TestPrefixInsideDelayNeverDrawsPopup(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 5
	h := start(t, s, 120, 30, threeTabs)
	cmd := h.press("ctrl+b")
	h.press("t")
	h.srv.last(t, protocol.TypeNew)
	h.update(cmd())
	if strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("the popup drew after the key it was waiting for")
	}
	// A late timer from one prefix doesn't open the popup for the next.
	cmd = h.press("ctrl+b")
	h.press("esc")
	cmd2 := h.press("ctrl+b")
	h.update(cmd())
	if strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("an old timer opened the popup")
	}
	h.update(cmd2())
	if !strings.Contains(h.plain(), "New Claude tab") {
		t.Fatal("the current timer should open it")
	}
}

func TestPopupCorners(t *testing.T) {
	for _, corner := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		t.Run(corner, func(t *testing.T) {
			s := testSettings(t)
			s.KeyPopup.Corner, s.KeyPopup.DelayMs = corner, 0
			h := start(t, s, 120, 30, threeTabs)
			h.press("ctrl+b")
			x, y, w, ht := h.m.popupRect()
			const tabX, tabY, tabW, tabH = 29, 1, 90, 27 // inside the frame
			left, top := x == tabX+1, y == tabY+1
			right, bottom := x+w == tabX+tabW-1, y+ht == tabY+tabH-1
			want := map[string]bool{
				"top-left": left && top, "top-right": right && top,
				// bottom-left sits on the strip at the screen's left edge, under the prefix
				"bottom-left": x == 0 && y+ht == 30-1, "bottom-right": right && bottom,
			}
			if !want[corner] {
				t.Fatalf("popup at x=%d y=%d w=%d h=%d", x, y, w, ht)
			}
			if got := []rune(ansi.Strip(h.view()[y]))[x]; got != '╭' {
				t.Fatalf("no popup border at %d,%d: %q", x, y, got)
			}
		})
	}
}

func TestStripHint(t *testing.T) {
	h := start(t, testSettings(t), 200, 10, threeTabs)
	lines := h.view()
	strip := ansi.Strip(lines[len(lines)-1])
	i, j := strings.Index(strip, "ctrl+b commands"), strings.Index(strip, "^t new")
	if i < 0 || j < i {
		t.Fatalf("strip %q", strip)
	}
}

func TestTabsWithoutTheFocusedTab(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0], threeTabs[2]}})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "c" {
		t.Fatalf("the next tab should take focus: %+v", s)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: []protocol.TabInfo{threeTabs[0]}})
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "a" {
		t.Fatalf("with no next, the previous: %+v", s)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs}) // no tabs field: no tabs
	if !strings.Contains(h.plain(), "No tabs. Ctrl+t for a new tab, or ctrl+b c for Claude.") {
		t.Fatalf("no empty state:\n%s", h.plain())
	}
	if s := h.srv.last(t, protocol.TypeShow); s.Focused != "" || len(s.Shown) != 0 {
		t.Fatalf("with no tabs nothing is shown: %+v", s)
	}
	h.press("j")
	h.srv.none(t, protocol.TypeKey)
}

func TestServerRefocus(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	msg := screenOf("c", 29, map[int]string{0: "the third tab"})
	msg.Focused = "c"
	h.server(msg)
	if h.m.focused != "c" || !strings.Contains(h.plain(), "the third tab") {
		t.Fatalf("focus %q", h.m.focused)
	}
}

func screenOf(tab string, rows int, lines map[int]string) protocol.Message {
	return protocol.Message{Type: protocol.TypeScreen, Tab: tab, Rows: rows, Full: true, Lines: lines, Cursor: &protocol.Cursor{}}
}

func TestScreenUpdates(t *testing.T) {
	h := start(t, testSettings(t), 120, testWinH, threeTabs)
	h.server(screenOf("a", 9, map[int]string{0: "first", 1: "second", 2: "third"}))
	h.server(protocol.Message{Type: protocol.TypeScreen, Tab: "a", Rows: 9, Lines: map[int]string{1: "changed"}})
	p := h.plain()
	if !strings.Contains(p, "first") || !strings.Contains(p, "changed") || !strings.Contains(p, "third") || strings.Contains(p, "second") {
		t.Fatalf("partial screen:\n%s", p)
	}
	h.server(screenOf("a", 9, map[int]string{2: "only"}))
	p = h.plain()
	if strings.Contains(p, "first") || strings.Contains(p, "changed") || !strings.Contains(p, "only") {
		t.Fatalf("full screen:\n%s", p)
	}
	// A screen for a tab that isn't focused is kept but not drawn.
	h.server(screenOf("b", 9, map[int]string{0: "other tab"}))
	if strings.Contains(h.plain(), "other tab") {
		t.Fatal("drew an unfocused tab")
	}
}

func TestSmallWindows(t *testing.T) {
	for _, size := range [][2]int{{40, 8}, {20, 4}, {1, 1}} {
		h := start(t, testSettings(t), size[0], size[1], threeTabs)
		h.server(screenOf("a", size[1]-1, map[int]string{0: strings.Repeat("wide line ", 20)}))
		for _, keys := range [][]string{nil, {"ctrl+b"}, {"ctrl+shift+b"}, {"ctrl+b", "r"}} {
			s := h.m.set
			s.KeyPopup.DelayMs = 0
			h.m.set = s
			h.press(keys...)
			lines := h.view()
			if len(lines) > size[1] {
				t.Errorf("%v after %v: %d lines", size, keys, len(lines))
			}
			for i, l := range lines {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%v after %v: line %d is %d wide: %q", size, keys, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
			if strings.Contains(h.plain(), "InOut") || strings.Contains(h.plain(), "idle") {
				t.Errorf("%v: drew the tab bar", size)
			}
			h.press("esc")
		}
	}
}

func TestTabBarRows(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	p := h.plain()
	for _, want := range []string{"1  zsh", "~/one", "idle", "2  claude", "~/two", "3  logs", "/srv/three"} {
		if !strings.Contains(p, want) {
			t.Errorf("tab bar lacks %q:\n%s", want, p)
		}
	}
}

func TestTabBarScrollsToSelection(t *testing.T) {
	var tabs []protocol.TabInfo
	for i := range 30 {
		tabs = append(tabs, protocol.TabInfo{ID: string(rune('a' + i)), Name: "tab" + string(rune('a'+i)), Kind: "shell", Cwd: "/x", Order: i})
	}
	h := start(t, testSettings(t), 120, 20, tabs)
	h.press("ctrl+b", "9")
	for range 15 {
		h.press("ctrl+shift+n")
	}
	if !strings.Contains(h.plain(), "24  tabx") {
		t.Fatalf("the focused tab should be in view:\n%s", h.plain())
	}
}

func TestFolderShortening(t *testing.T) {
	cases := []struct{ cwd, want string }{
		{"/home/me", "~"},
		{"/home/me/src/inout", "~/src/inout"},
		{"/home/mere", "/home/mere"},
		{"/a/very/long/path/that/goes/on", "…path/that/goes/on"},
	}
	for _, c := range cases {
		if got := folder(c.cwd, "/home/me", 18); got != c.want {
			t.Errorf("folder(%q) = %q, want %q", c.cwd, got, c.want)
		}
	}
}

func TestReconnect(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	next := newFake()
	h.m.connect = func(context.Context) (Server, error) { return next, nil }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	if !strings.Contains(h.plain(), "Reconnecting…") {
		t.Fatalf("strip:\n%s", h.plain())
	}
	h.update(cmd())
	if s := next.last(t, protocol.TypeShow); s.Focused != "a" {
		t.Fatalf("after reconnecting, show again: %+v", s)
	}
	if strings.Contains(h.plain(), "Reconnecting") {
		t.Fatal("still says reconnecting")
	}
	// Messages from the old connection are ignored.
	h.update(serverMsg{gen: h.m.gen - 1, msg: protocol.Message{Type: protocol.TypeTabs}})
	if len(h.m.tabs) != 3 {
		t.Fatal("a stale message changed the tabs")
	}
}

func TestReconnectGivesUp(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.m.reconnectFor = 30 * time.Millisecond
	h.m.connect = func(context.Context) (Server, error) { return nil, errors.New("no server") }
	cmd := h.update(serverGoneMsg{gen: h.m.gen})
	h.update(cmd())
	if !strings.Contains(h.plain(), "Couldn't reach the InOut server. q to quit.") {
		t.Fatalf("strip:\n%s", h.plain())
	}
	if quits(h.press("j")) {
		t.Fatal("only q quits")
	}
	if !quits(h.press("q")) {
		t.Fatal("q should quit")
	}
}

func TestServerError(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.server(protocol.Message{Type: protocol.TypeError, Text: "unknown kind of tab"})
	if !strings.Contains(h.plain(), "unknown kind of tab") {
		t.Fatalf("errors show in the strip:\n%s", h.plain())
	}
}

func TestPopupFitsANarrowTab(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs, s.KeyPopup.Corner = 0, "bottom-right"
	h := start(t, s, 80, 50, threeTabs)
	h.press("ctrl+b")
	x, _, w, _ := h.m.popupRect()
	if x < 28 || x+w > 80-1 {
		t.Fatalf("popup x=%d w=%d in a 52-column tab area", x, w)
	}
	if !strings.Contains(h.plain(), "Quit InOut") {
		t.Fatal("the popup lost a group")
	}
}

func TestPopupOnTheStripFitsANarrowScreen(t *testing.T) {
	s := testSettings(t)
	s.KeyPopup.DelayMs = 0
	h := start(t, s, 60, 50, threeTabs)
	h.press("ctrl+b")
	x, _, w, _ := h.m.popupRect()
	if x != 0 || w > 60 {
		t.Fatalf("popup x=%d w=%d on a 60-column screen", x, w)
	}
	if !strings.Contains(h.plain(), "Quit InOut") {
		t.Fatal("the popup lost a group")
	}
}

func TestRenameOfAGoneTabStops(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "r")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs[1:]})
	h.srv.take()
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "b" {
		t.Fatalf("keys should go to the tab again: %+v", k)
	}
}

func TestPasteLeavesModesCleanly(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.srv.take()
	h.press("ctrl+b")
	h.update(tea.PasteMsg{Content: "pasted"})
	if p := h.srv.last(t, protocol.TypePaste); p.Text != "pasted" || p.Tab != "a" {
		t.Fatalf("a paste with the prefix pending goes to the tab: %+v", p)
	}
	h.press("j")
	if k := h.srv.last(t, protocol.TypeKey); k.Key.Text != "j" {
		t.Fatal("the prefix should be cancelled by the paste")
	}

	h.press("ctrl+shift+b")
	h.update(tea.PasteMsg{Content: "dropped"})
	h.press("j")
	sent := h.srv.take()
	if len(sent) != 1 || sent[0].Type != protocol.TypeKey {
		t.Fatalf("in tab bar mode a paste is dropped and the mode left: %+v", sent)
	}

	h.press("ctrl+b", "2", "ctrl+b", "x")
	h.update(tea.PasteMsg{Content: "dropped"})
	if strings.Contains(h.plain(), "Close claude?") {
		t.Fatal("the question should be gone after a paste")
	}
	h.press("y")
	h.srv.none(t, protocol.TypeClose)
}
