package keys

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/AaronMachin/inout/internal/settings"
)

func defaults(t *testing.T) settings.Settings {
	t.Helper()
	s, err := settings.Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestResolveDefaultsAndOverride(t *testing.T) {
	km := Resolve(defaults(t))
	direct := map[string]Action{
		"ctrl+t": NewTab, "ctrl+shift+n": NextTab, "ctrl+shift+p": PrevTab,
		"ctrl+alt+left": MoveTabEarlier, "ctrl+alt+up": MoveTabEarlier,
		"ctrl+alt+right": MoveTabLater, "ctrl+alt+down": MoveTabLater,
		"ctrl+x": CopyMode, "ctrl+shift+b": TabBar, "ctrl+alt+p": Palette,
	}
	for k, want := range direct {
		if got, ok := km.Direct(k); !ok || got != want {
			t.Errorf("Direct(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	if _, ok := km.Direct("j"); ok {
		t.Error("j is not a direct key")
	}
	after := map[string]Action{
		"t": NewTab, "c": NewClaudeTab, "n": NextTab, "p": PrevTab, "1": GoToTab(1), "9": GoToTab(9),
		"<": MoveTabEarlier, ">": MoveTabLater, "x": CloseTab, "r": RenameTab, "[": CopyMode,
		"b": TabBar, ":": Palette, "/": Palette, "R": Rail, "z": Zoom, "d": Detach, "Q": QuitAll,
	}
	for k, want := range after {
		if got, ok := km.AfterPrefix(k); !ok || got != want {
			t.Errorf("AfterPrefix(%q) = %q, %v; want %q", k, got, ok, want)
		}
	}
	for _, k := range []string{"g", "0", "q", "ctrl+j"} {
		if a, ok := km.AfterPrefix(k); ok {
			t.Errorf("AfterPrefix(%q) = %q; want nothing", k, a)
		}
	}

	log.SetOutput(io.Discard) // the unknown name is logged
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := defaults(t)
	s.Keys = map[string]string{"next-tab": "ctrl+]", "close-tab": "ctrl+w", "copy-mode": "", "no-such-action": "ctrl+q"}
	km = Resolve(s)
	if a, ok := km.Direct("ctrl+]"); !ok || a != NextTab {
		t.Errorf("override: Direct(ctrl+]) = %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+shift+n"); ok {
		t.Error("the overridden ctrl+shift+n still acts")
	}
	if a, ok := km.Direct("ctrl+w"); !ok || a != CloseTab {
		t.Errorf("an action with no direct key gets one: %q, %v", a, ok)
	}
	if _, ok := km.Direct("ctrl+x"); ok {
		t.Error("an empty override should leave copy-mode without a direct key")
	}
	if _, ok := km.Direct("ctrl+q"); ok {
		t.Error("an unknown action name should be ignored")
	}
	if a, _ := km.AfterPrefix("n"); a != NextTab {
		t.Error("overrides leave the prefix keys alone")
	}
}

func TestPrefixPrefixSendsPrefix(t *testing.T) {
	km := Resolve(defaults(t))
	if km.Prefix() != "ctrl+space" {
		t.Fatal(km.Prefix())
	}
	if a, ok := km.AfterPrefix("ctrl+space"); !ok || a != SendToTab {
		t.Fatalf("prefix twice = %q, %v", a, ok)
	}
	s := defaults(t)
	s.Prefix = "ctrl+b"
	km = Resolve(s)
	if a, ok := km.AfterPrefix("ctrl+b"); !ok || a != SendToTab {
		t.Fatalf("a custom prefix twice = %q, %v", a, ok)
	}
	if _, ok := km.AfterPrefix("ctrl+space"); ok {
		t.Fatal("the default prefix acts after a custom one")
	}
}

func TestDirectKeyAfterPrefixGoesToTheTab(t *testing.T) {
	km := Resolve(defaults(t))
	for _, k := range []string{"ctrl+x", "ctrl+t", "ctrl+shift+n", "ctrl+alt+p"} {
		if a, ok := km.AfterPrefix(k); !ok || a != SendToTab {
			t.Errorf("prefix then %s = %q, %v; want it sent to the tab", k, a, ok)
		}
	}
	s := defaults(t)
	s.Keys = map[string]string{"close-tab": "ctrl+w"}
	if a, _ := Resolve(s).AfterPrefix("ctrl+w"); a != SendToTab {
		t.Errorf("an overridden direct key after the prefix = %q", a)
	}
	if a, _ := Resolve(s).AfterPrefix("x"); a != CloseTab {
		t.Error("the prefix's own keys still act")
	}
}

func TestStripOrder(t *testing.T) {
	km := Resolve(defaults(t))
	var got []string
	for _, h := range km.Hints() {
		got = append(got, h.Key)
	}
	want := []string{"ctrl+space", `ctrl+\`, "ctrl+t", "ctrl+shift+n", "ctrl+shift+p", "ctrl+alt+left", "ctrl+alt+right", "ctrl+x", "ctrl+shift+b", "ctrl+alt+p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hints %v\nwant  %v", got, want)
	}
	if km.Hints()[0].Label != "commands" {
		t.Fatalf("the prefix hint comes first: %+v", km.Hints()[0])
	}
}

func TestPopupGroups(t *testing.T) {
	groups := Resolve(defaults(t)).Popup()
	var titles []string
	for _, g := range groups {
		titles = append(titles, g.Title)
	}
	if !reflect.DeepEqual(titles, []string{"Tabs", "Claude", "View"}) {
		t.Fatalf("titles %v", titles)
	}
	keysOf := func(g PopupGroup) []string {
		var out []string
		for _, it := range g.Items {
			out = append(out, it.Key)
		}
		return out
	}
	if got, want := keysOf(groups[0]), []string{"t", "n", "p", "1-9", "<", ">", "x", "r"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tabs %v, want %v", got, want)
	}
	if got, want := keysOf(groups[1]), []string{"c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Claude %v, want %v", got, want)
	}
	if got, want := keysOf(groups[2]), []string{"[", "b", ": /", `\`, "R", "z", "d", "Q", "ctrl+space", "direct key"}; !reflect.DeepEqual(got, want) {
		t.Errorf("View %v, want %v", got, want)
	}
	if groups[1].Items[0].Label != "New Claude tab" {
		t.Errorf("label %q", groups[1].Items[0].Label)
	}
	for _, g := range groups {
		for _, it := range g.Items {
			if it.Label == "" {
				t.Errorf("%s has no label", it.Key)
			}
		}
	}
}

func TestEveryActionHasALabel(t *testing.T) {
	for _, a := range All() {
		if a.Label() == "" || a.Label() == string(a) {
			t.Errorf("%s has no label", a)
		}
	}
}

func TestKeyForShowsTheKeysAsTheUserHasThem(t *testing.T) {
	s := defaults(t)
	s.Keys = map[string]string{"new-tab": "ctrl+n", "next-tab": ""}
	km := Resolve(s)
	for a, want := range map[Action]string{
		NewTab: "ctrl+n", PrevTab: "ctrl+shift+p", NextTab: "ctrl+space n", CloseTab: "ctrl+space x",
		GoToTab(3): "ctrl+space 3", QuitAll: "ctrl+space Q", Palette: "ctrl+alt+p",
	} {
		if got := km.KeyFor(a); got != want {
			t.Errorf("KeyFor(%s) = %q, want %q", a, got, want)
		}
	}
}

func TestFloatKeys(t *testing.T) {
	km := Resolve(defaults(t))
	if a, ok := km.Direct(`ctrl+\`); !ok || a != Float {
		t.Fatalf(`ctrl+\ does %q`, a)
	}
	if a, ok := km.AfterPrefix(`\`); !ok || a != Float {
		t.Fatalf(`prefix \ does %q`, a)
	}
	// The prefix then ctrl+\ sends a real ctrl+\ to the terminal.
	if a, ok := km.AfterPrefix(`ctrl+\`); !ok || a != SendToTab {
		t.Fatalf(`prefix ctrl+\ does %q`, a)
	}
	if Float.Label() != "Floating terminal" {
		t.Fatalf("label %q", Float.Label())
	}
}
