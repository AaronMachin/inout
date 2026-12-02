package keys

import "testing"

type step struct {
	key   string
	move  Move
	count int
	ok    bool
}

func feed(t *testing.T, n *Nav, steps []step) {
	t.Helper()
	for _, s := range steps {
		m, c, ok := n.Feed(s.key)
		if ok != s.ok || (ok && (m != s.move || c != s.count)) {
			t.Errorf("Feed(%q) = %v, %d, %v; want %v, %d, %v", s.key, m, c, ok, s.move, s.count, s.ok)
		}
	}
}

func TestNavAlwaysKeys(t *testing.T) {
	always := []step{
		{"up", Up, 1, true}, {"down", Down, 1, true}, {"left", Left, 1, true}, {"right", Right, 1, true},
		{"pgup", HalfPageUp, 1, true}, {"pgdown", HalfPageDown, 1, true},
		{"home", Top, 1, true}, {"end", Bottom, 1, true},
		{"enter", Accept, 1, true}, {"esc", Cancel, 1, true},
		{"ctrl+n", Down, 1, true}, {"ctrl+p", Up, 1, true},
	}
	feed(t, NewNav(false), always)
	feed(t, NewNav(true), always)
}

func TestNavVimKeys(t *testing.T) {
	feed(t, NewNav(true), []step{
		{"h", Left, 1, true}, {"j", Down, 1, true}, {"k", Up, 1, true}, {"l", Right, 1, true},
		{"g", 0, 0, false}, {"g", Top, 1, true},
		{"G", Bottom, 1, true},
		{"3", 0, 0, false}, {"j", Down, 3, true},
		{"1", 0, 0, false}, {"2", 0, 0, false}, {"k", Up, 12, true},
		{"ctrl+d", HalfPageDown, 1, true}, {"ctrl+u", HalfPageUp, 1, true},
		{"w", WordNext, 1, true}, {"b", WordPrev, 1, true},
		{"0", LineStart, 1, true}, {"$", LineEnd, 1, true},
		{"/", Search, 1, true}, {"n", SearchNext, 1, true}, {"N", SearchPrev, 1, true},
		{":", Command, 1, true},
		// A key that isn't a move drops what was pending.
		{"g", 0, 0, false}, {"q", 0, 0, false}, {"g", 0, 0, false}, {"g", Top, 1, true},
		{"5", 0, 0, false}, {"esc", Cancel, 1, true}, {"j", Down, 1, true},
	})
	n := NewNav(true)
	n.Feed("g")
	if !n.Pending() {
		t.Error("g should leave a move pending")
	}
	n.Feed("g")
	if n.Pending() {
		t.Error("gg should complete")
	}
}

func TestNavVimOffLettersAreNotMoves(t *testing.T) {
	n := NewNav(false)
	for _, k := range []string{"h", "j", "k", "l", "g", "G", "w", "b", "0", "$", "/", "n", "N", ":", "3", "ctrl+d", "ctrl+u"} {
		if m, _, ok := n.Feed(k); ok {
			t.Errorf("vim off: %q gave move %v", k, m)
		}
		if n.Pending() {
			t.Errorf("vim off: %q left something pending", k)
		}
	}
}

func TestTextNavMoves(t *testing.T) {
	n := NewTextNav(true)
	feed(t, n, []step{
		{"e", WordEnd, 1, true}, {"}", ParaNext, 1, true}, {"{", ParaPrev, 1, true},
		{"H", ScreenTop, 1, true}, {"M", ScreenMiddle, 1, true}, {"L", ScreenBottom, 1, true},
		{"3", 0, 0, false}, {"w", WordNext, 3, true},
		{"f", 0, 0, false}, {"x", FindForward, 1, true},
		{"2", 0, 0, false}, {"t", 0, 0, false}, {"3", TillForward, 2, true},
		{"F", 0, 0, false}, {"g", FindBackward, 1, true},
		{"T", 0, 0, false}, {" ", TillBackward, 1, true},
		// esc drops a find waiting for its character.
		{"f", 0, 0, false}, {"esc", Cancel, 1, true}, {"j", Down, 1, true},
	})
	n.Feed("f")
	if !n.Pending() {
		t.Error("f should wait for a character")
	}
	n.Feed("q")
	if n.Char() != "q" {
		t.Errorf("Char() = %q after fq", n.Char())
	}
}

func TestTextMovesStayOutOfLists(t *testing.T) {
	n := NewNav(true)
	for _, k := range []string{"e", "{", "}", "H", "M", "L", "f", "t", "F", "T"} {
		if m, _, ok := n.Feed(k); ok || n.Pending() {
			t.Errorf("list nav: %q gave %v (pending %v)", k, m, n.Pending())
		}
	}
	off := NewTextNav(false)
	for _, k := range []string{"e", "{", "f", "H"} {
		if m, _, ok := off.Feed(k); ok || off.Pending() {
			t.Errorf("vim off: %q gave %v", k, m)
		}
	}
}
