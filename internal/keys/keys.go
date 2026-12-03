// Package keys names the app's actions and the keys that reach them: direct
// keys, the prefix and what follows it, and the moves every list uses.
package keys

import (
	"log"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/settings"
)

// Action is something a key can do. Its string is the name used in the
// settings file's "keys".
type Action string

const (
	NewTab         Action = "new-tab"
	NewClaudeTab   Action = "new-claude-tab"
	NextTab        Action = "next-tab"
	PrevTab        Action = "prev-tab"
	MoveTabEarlier Action = "move-tab-earlier"
	MoveTabLater   Action = "move-tab-later"
	CloseTab       Action = "close-tab"
	RenameTab      Action = "rename-tab"
	CopyMode       Action = "copy-mode"
	TabBar         Action = "tab-bar"
	Palette        Action = "palette"
	Rail           Action = "rail"
	Zoom           Action = "zoom"
	Float          Action = "float"
	Detach         Action = "detach"
	QuitAll        Action = "quit-all"
	Help           Action = "help"

	// SendToTab sends the key to the tab: the prefix pressed twice, or a
	// direct key pressed after the prefix.
	SendToTab Action = "send-to-tab"
)

// GoToTab is the action for tab n, 1 to 9.
func GoToTab(n int) Action { return Action("go-to-tab-" + strconv.Itoa(n)) }

// TabNumber is n for GoToTab(n), or 0 for any other action.
func (a Action) TabNumber() int {
	rest, ok := strings.CutPrefix(string(a), "go-to-tab-")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 || n > 9 {
		return 0
	}
	return n
}

var labels = map[Action]string{
	NewTab:         "New tab",
	NewClaudeTab:   "New Claude tab",
	NextTab:        "Next tab",
	PrevTab:        "Previous tab",
	MoveTabEarlier: "Move tab up",
	MoveTabLater:   "Move tab down",
	CloseTab:       "Close tab",
	RenameTab:      "Rename tab",
	CopyMode:       "Copy mode",
	TabBar:         "Tab bar",
	Palette:        "Command palette",
	Rail:           "Rail mode",
	Zoom:           "Zoom",
	Float:          "Floating terminal",
	Detach:         "Detach",
	QuitAll:        "Quit InOut",
	Help:           "Help",
	SendToTab:      "Send the key to the tab",
}

// Label is the action's name as the popup and the palette show it.
func (a Action) Label() string {
	if n := a.TabNumber(); n > 0 {
		return "Go to tab " + strconv.Itoa(n)
	}
	if l, ok := labels[a]; ok {
		return l
	}
	return string(a)
}

// All is every action a user can pick, in the order the popup and palette list them.
func All() []Action {
	out := []Action{NewTab, NewClaudeTab, NextTab, PrevTab, MoveTabEarlier, MoveTabLater}
	for n := 1; n <= 9; n++ {
		out = append(out, GoToTab(n))
	}
	return append(out, CloseTab, RenameTab, CopyMode, TabBar, Palette, Float, Rail, Zoom, Help, Detach, QuitAll)
}

// defaultDirect is each action's direct keys, in the order the strip lists them.
var defaultDirect = []struct {
	action Action
	keys   []string
	short  string // the strip's label
}{
	{Float, []string{`ctrl+\`}, "float"},
	{NewTab, []string{"ctrl+t"}, "new"},
	{NextTab, []string{"ctrl+shift+n"}, "next"},
	{PrevTab, []string{"ctrl+shift+p"}, "previous"},
	{MoveTabEarlier, []string{"ctrl+shift+k"}, "move tab up"},
	{MoveTabLater, []string{"ctrl+shift+j"}, "move tab down"},
	{CopyMode, []string{"ctrl+x"}, "copy"},
	{TabBar, []string{"ctrl+shift+b"}, "tab bar"},
	{Palette, []string{"ctrl+alt+p"}, "palette"},
	// Terminals name ctrl+shift+/ differently: as typed, or as the ? it makes.
	{Help, []string{"ctrl+shift+?", "ctrl+?", "ctrl+shift+/"}, "help"},
}

// groupOf is the strip group each action's direct key shows in. An action
// that isn't here shows after the groups, with no title.
var groupOf = map[Action]string{
	NewTab: "Tabs", NewClaudeTab: "Tabs", NextTab: "Tabs", PrevTab: "Tabs",
	MoveTabEarlier: "Tabs", MoveTabLater: "Tabs", CloseTab: "Tabs", RenameTab: "Tabs",
	Float: "View", CopyMode: "View", TabBar: "View", Palette: "View", Rail: "View", Zoom: "View",
}

// groupOrder is the order the strip shows its groups in.
var groupOrder = []string{"Tabs", "View", ""}

// pairs are two actions the strip shows as one hint when both have keys,
// such as ctrl+shift+n/p next/prev.
var pairs = []struct {
	first, second Action
	short         string
}{
	{NextTab, PrevTab, "next/prev"},
	{MoveTabEarlier, MoveTabLater, "move up/down"},
}

// afterPrefix is the keys after the prefix, grouped as the popup shows them.
// A popup item may stand for several keys ("1-9", ": /").
var afterPrefix = []struct {
	title string
	items []prefixItem
}{
	{"Tabs", []prefixItem{
		{"t", []string{"t"}, NewTab},
		{"n", []string{"n"}, NextTab},
		{"p", []string{"p"}, PrevTab},
		{"1-9", nil, ""}, // go-to-tab-1 … 9
		{"<", []string{"<"}, MoveTabEarlier},
		{">", []string{">"}, MoveTabLater},
		{"x", []string{"x"}, CloseTab},
		{"r", []string{"r"}, RenameTab},
	}},
	{"Claude", []prefixItem{
		{"c", []string{"c"}, NewClaudeTab},
	}},
	{"View", []prefixItem{
		{"[", []string{"["}, CopyMode},
		{"b", []string{"b"}, TabBar},
		{": /", []string{":", "/"}, Palette},
		{`\`, []string{`\`}, Float},
		{"R", []string{"R"}, Rail},
		{"z", []string{"z"}, Zoom},
		{"d", []string{"d"}, Detach},
		{"Q", []string{"Q"}, QuitAll},
		{"?", []string{"?"}, Help},
		{"", nil, SendToTab}, // the prefix key itself, and any direct key
	}},
}

type prefixItem struct {
	shown  string
	keys   []string
	action Action
}

// Keymap is the resolved keys: the defaults with the settings' overrides.
type Keymap struct {
	prefix string
	direct map[string]Action
	// order is the actions with direct keys, each with its keys, in strip order.
	order []directKeys
	after map[string]Action
}

type directKeys struct {
	action Action
	keys   []string
	short  string
}

// Resolve builds the keymap from s. An entry in s.Keys replaces that
// action's direct keys with the one given, or leaves it without one when
// the key is "". Unknown action names are logged and ignored.
func Resolve(s settings.Settings) Keymap {
	km := Keymap{prefix: s.Prefix, direct: map[string]Action{}, after: map[string]Action{}}
	known := map[Action]bool{}
	for _, a := range All() {
		known[a] = true
	}
	for _, d := range defaultDirect {
		km.order = append(km.order, directKeys{d.action, d.keys, d.short})
	}
	for name, key := range s.Keys {
		a := Action(name)
		if !known[a] {
			log.Printf("keys: settings name an action %q that doesn't exist", name)
			continue
		}
		i := km.indexOf(a)
		if i < 0 {
			km.order = append(km.order, directKeys{action: a, short: strings.ToLower(a.Label())})
			i = len(km.order) - 1
		}
		km.order[i].keys = nil
		if key != "" {
			km.order[i].keys = []string{key}
		}
	}
	// Defaults first, so an override that takes another action's key wins.
	for _, overridden := range []bool{false, true} {
		for _, d := range km.order {
			if _, ok := s.Keys[string(d.action)]; ok != overridden {
				continue
			}
			for _, k := range d.keys {
				km.direct[k] = d.action
			}
		}
	}
	for _, g := range afterPrefix {
		for _, it := range g.items {
			for _, k := range it.keys {
				km.after[k] = it.action
			}
		}
	}
	for n := 1; n <= 9; n++ {
		km.after[strconv.Itoa(n)] = GoToTab(n)
	}
	km.after[s.Prefix] = SendToTab
	return km
}

func (km Keymap) indexOf(a Action) int {
	for i, d := range km.order {
		if d.action == a {
			return i
		}
	}
	return -1
}

// Prefix is the prefix key.
func (km Keymap) Prefix() string { return km.prefix }

// Direct is the action key k does on its own, if any.
func (km Keymap) Direct(k string) (Action, bool) {
	a, ok := km.direct[k]
	return a, ok
}

// AfterPrefix is the action key k does after the prefix, if any. A direct
// key after the prefix is sent to the tab, so a program can still get it.
func (km Keymap) AfterPrefix(k string) (Action, bool) {
	if a, ok := km.after[k]; ok {
		return a, true
	}
	if _, ok := km.direct[k]; ok {
		return SendToTab, true
	}
	return "", false
}

// KeyFor is how the palette shows a's key: its direct key if it has one
// (as overrides leave it), else the prefix and the key after it, else "".
func (km Keymap) KeyFor(a Action) string {
	if i := km.indexOf(a); i >= 0 {
		for _, k := range km.order[i].keys {
			if km.direct[k] == a {
				return k
			}
		}
	}
	if n := a.TabNumber(); n > 0 {
		return km.prefix + " " + strconv.Itoa(n)
	}
	for _, g := range afterPrefix {
		for _, it := range g.items {
			if it.action == a && len(it.keys) > 0 {
				return km.prefix + " " + it.keys[0]
			}
		}
	}
	return ""
}

// Hint is one key the strip shows, with a short label.
type Hint struct{ Key, Label string }

// HintGroup is one group of the strip's hints, such as Tabs. The last
// group has no title.
type HintGroup struct {
	Title string
	Hints []Hint
}

// HintGroups is the direct keys as the strip groups them: Tabs, View, then
// anything else, with next/prev and move up/down each shown as one hint.
// The prefix isn't in it.
func (km Keymap) HintGroups() []HintGroup {
	keyOf := map[Action]string{}
	var acts []Action
	for _, d := range km.order {
		if len(d.keys) > 0 && km.direct[d.keys[0]] == d.action {
			keyOf[d.action] = d.keys[0]
			acts = append(acts, d.action)
		}
	}
	short := map[Action]string{}
	for _, d := range km.order {
		short[d.action] = d.short
	}
	merged := map[Action]bool{} // the second of a pair shown with the first
	label := map[Action]string{}
	for _, p := range pairs {
		a, b := keyOf[p.first], keyOf[p.second]
		if a == "" || b == "" || groupOf[p.first] != groupOf[p.second] {
			continue
		}
		keyOf[p.first], label[p.first], merged[p.second] = joinKeys(a, b), p.short, true
	}
	var out []HintGroup
	for _, title := range groupOrder {
		g := HintGroup{Title: title}
		for _, a := range acts {
			if groupOf[a] != title || merged[a] {
				continue
			}
			l := label[a]
			if l == "" {
				l = short[a]
			}
			g.Hints = append(g.Hints, Hint{keyOf[a], l})
		}
		if len(g.Hints) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// joinKeys writes two keys as one: ctrl+shift+n and ctrl+shift+p are
// ctrl+shift+n/p, and keys with different modifiers are joined whole.
func joinKeys(a, b string) string {
	ai, bi := strings.LastIndex(a, "+"), strings.LastIndex(b, "+")
	if ai >= 0 && bi >= 0 && a[:ai] == b[:bi] && ai+1 < len(a) && bi+1 < len(b) {
		return a + "/" + b[bi+1:]
	}
	return a + "/" + b
}

// DirectKeys is every action with a direct key, in strip order, each with
// its first key, for the help page.
func (km Keymap) DirectKeys() []PopupItem {
	var out []PopupItem
	for _, d := range km.order {
		for _, k := range d.keys {
			if km.direct[k] == d.action {
				out = append(out, PopupItem{k, d.action.Label()})
				break
			}
		}
	}
	return out
}

// PopupGroup is one titled group of keys in the key popup.
type PopupGroup struct {
	Title string
	Items []PopupItem
}

// PopupItem is one key in the key popup.
type PopupItem struct{ Key, Label string }

// Popup is the keys after the prefix, grouped: Tabs, Claude, View.
func (km Keymap) Popup() []PopupGroup {
	var out []PopupGroup
	for _, g := range afterPrefix {
		pg := PopupGroup{Title: g.title}
		for _, it := range g.items {
			switch {
			case it.shown == "1-9":
				pg.Items = append(pg.Items, PopupItem{"1-9", "Go to tab 1-9"})
			case it.action == SendToTab:
				pg.Items = append(pg.Items,
					PopupItem{km.prefix, "Send " + km.prefix + " to the tab"},
					PopupItem{"direct key", "Send it to the tab"})
			default:
				pg.Items = append(pg.Items, PopupItem{it.shown, it.action.Label()})
			}
		}
		out = append(out, pg)
	}
	return out
}
