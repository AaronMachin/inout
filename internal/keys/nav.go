package keys

import "strconv"

// Move is one step through a list or a text: what every InOut list and mode
// does with a key, so they all move the same way.
type Move int

const (
	Up Move = iota + 1
	Down
	Left
	Right
	Top
	Bottom
	HalfPageUp
	HalfPageDown
	WordNext
	WordPrev
	LineStart
	LineEnd
	Search
	SearchNext
	SearchPrev
	Accept
	Cancel
	Command
	// The moves through text that only a text nav (NewTextNav) gives.
	WordEnd
	ParaNext
	ParaPrev
	ScreenTop
	ScreenMiddle
	ScreenBottom
	FindForward  // f: onto the next given character on the line (Char)
	FindBackward // F
	TillForward  // t: up to the next given character
	TillBackward // T
)

// always is the moves whatever the vim setting.
var always = map[string]Move{
	"up": Up, "down": Down, "left": Left, "right": Right,
	"pgup": HalfPageUp, "pgdown": HalfPageDown, "home": Top, "end": Bottom,
	"enter": Accept, "esc": Cancel, "ctrl+n": Down, "ctrl+p": Up,
}

// vimOnly is the moves vim mode adds. "gg" is handled on its own.
var vimOnly = map[string]Move{
	"h": Left, "j": Down, "k": Up, "l": Right, "G": Bottom,
	"ctrl+u": HalfPageUp, "ctrl+d": HalfPageDown, "w": WordNext, "b": WordPrev,
	"0": LineStart, "$": LineEnd, "/": Search, "n": SearchNext, "N": SearchPrev, ":": Command,
}

// textOnly is the moves a text nav adds with vim on.
var textOnly = map[string]Move{
	"e": WordEnd, "}": ParaNext, "{": ParaPrev,
	"H": ScreenTop, "M": ScreenMiddle, "L": ScreenBottom,
}

// finds is the keys that wait for a character to find on the line.
var finds = map[string]Move{"f": FindForward, "F": FindBackward, "t": TillForward, "T": TillBackward}

// Nav turns keys into moves. With vim on it understands h/j/k/l and the
// rest, counts ("3j") and "gg"; with vim off those letters are left for
// typing.
type Nav struct {
	vim   bool
	text  bool   // the moves through text too (copy mode)
	count string // digits typed so far
	g     bool   // a first g of gg
	find  Move   // f, F, t or T waiting for its character
	char  string // the character of the last find
}

func NewNav(vim bool) *Nav { return &Nav{vim: vim} }

// NewTextNav is a Nav for moving through text: with vim on it adds e, {, },
// H, M, L and f, F, t, T followed by a character.
func NewTextNav(vim bool) *Nav { return &Nav{vim: vim, text: true} }

// Char is the character the last find move looked for.
func (n *Nav) Char() string { return n.char }

// Feed takes one key (as Bubble Tea names it). ok is false when the key is
// not a move or completes nothing yet; Pending tells those apart.
func (n *Nav) Feed(k string) (m Move, count int, ok bool) {
	if n.find != 0 {
		find := n.find
		n.find = 0
		if k == "esc" {
			n.Reset()
			return n.done(Cancel)
		}
		if len([]rune(k)) != 1 && k != "space" {
			n.Reset()
			return 0, 0, false
		}
		if k == "space" {
			k = " "
		}
		n.char = k
		return n.done(find)
	}
	if n.vim && n.text && !n.g {
		if m, found := finds[k]; found {
			n.find = m
			return 0, 0, false
		}
	}
	if n.vim {
		if k == "g" {
			if n.g {
				return n.done(Top)
			}
			n.g = true
			return 0, 0, false
		}
		if len(k) == 1 && k[0] >= '0' && k[0] <= '9' && (k != "0" || n.count != "") && !n.g {
			n.count += k
			return 0, 0, false
		}
	}
	if m, found := always[k]; found {
		if m == Cancel {
			n.Reset()
		}
		return n.done(m)
	}
	if n.vim && !n.g {
		if m, found := vimOnly[k]; found {
			return n.done(m)
		}
		if m, found := textOnly[k]; found && n.text {
			return n.done(m)
		}
	}
	n.Reset()
	return 0, 0, false
}

// Pending reports whether a count, the first g of gg or a find is waiting for more.
func (n *Nav) Pending() bool { return n.count != "" || n.g || n.find != 0 }

// Reset drops anything pending.
func (n *Nav) Reset() { n.count, n.g, n.find = "", false, 0 }

func (n *Nav) done(m Move) (Move, int, bool) {
	count := 1
	if c, err := strconv.Atoi(n.count); err == nil && c > 0 {
		count = c
	}
	n.Reset()
	return m, count, true
}
