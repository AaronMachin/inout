package kitty

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

type keyCase struct {
	name string
	key  uv.Key
	want string
}

var disambiguateCases = []keyCase{
	{"a", uv.Key{Code: 'a', Text: "a"}, "a"},
	{"Shift+a", uv.Key{Code: 'a', Text: "A", Mod: uv.ModShift}, "A"},
	{"Enter", uv.Key{Code: uv.KeyEnter}, "\r"},
	{"Shift+Enter", uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift}, "\x1b[13;2u"},
	{"Ctrl+Enter", uv.Key{Code: uv.KeyEnter, Mod: uv.ModCtrl}, "\x1b[13;5u"},
	{"Tab", uv.Key{Code: uv.KeyTab}, "\t"},
	{"Shift+Tab", uv.Key{Code: uv.KeyTab, Mod: uv.ModShift}, "\x1b[9;2u"},
	{"Backspace", uv.Key{Code: uv.KeyBackspace}, "\x7f"},
	{"Esc", uv.Key{Code: uv.KeyEscape}, "\x1b[27u"},
	{"Ctrl+n", uv.Key{Code: 'n', Mod: uv.ModCtrl}, "\x1b[110;5u"},
	{"Ctrl+Shift+n", uv.Key{Code: 'n', Mod: uv.ModCtrl | uv.ModShift}, "\x1b[110;6u"},
	{"Alt+a", uv.Key{Code: 'a', Mod: uv.ModAlt}, "\x1b[97;3u"},
	{"Up", uv.Key{Code: uv.KeyUp}, "\x1b[A"},
	{"Shift+Up", uv.Key{Code: uv.KeyUp, Mod: uv.ModShift}, "\x1b[1;2A"},
	{"Ctrl+Alt+Right", uv.Key{Code: uv.KeyRight, Mod: uv.ModCtrl | uv.ModAlt}, "\x1b[1;7C"},
	{"F5", uv.Key{Code: uv.KeyF5}, "\x1b[15~"},
	{"Shift+F5", uv.Key{Code: uv.KeyF5, Mod: uv.ModShift}, "\x1b[15;2~"},
	{"F1", uv.Key{Code: uv.KeyF1}, "\x1b[P"},
	{"F2", uv.Key{Code: uv.KeyF2}, "\x1b[Q"},
	{"F3", uv.Key{Code: uv.KeyF3}, "\x1b[13~"},
	{"F4", uv.Key{Code: uv.KeyF4}, "\x1b[S"},
	{"Shift+F1", uv.Key{Code: uv.KeyF1, Mod: uv.ModShift}, "\x1b[1;2P"},
	{"Shift+F2", uv.Key{Code: uv.KeyF2, Mod: uv.ModShift}, "\x1b[1;2Q"},
	{"Shift+F3", uv.Key{Code: uv.KeyF3, Mod: uv.ModShift}, "\x1b[13;2~"},
	{"Shift+F4", uv.Key{Code: uv.KeyF4, Mod: uv.ModShift}, "\x1b[1;2S"},
	{"Home", uv.Key{Code: uv.KeyHome}, "\x1b[H"},
	{"Ctrl+Home", uv.Key{Code: uv.KeyHome, Mod: uv.ModCtrl}, "\x1b[1;5H"},
	{"End", uv.Key{Code: uv.KeyEnd}, "\x1b[F"},
	{"Ctrl+End", uv.Key{Code: uv.KeyEnd, Mod: uv.ModCtrl}, "\x1b[1;5F"},
	{"Delete", uv.Key{Code: uv.KeyDelete}, "\x1b[3~"},
	{"Ctrl+Delete", uv.Key{Code: uv.KeyDelete, Mod: uv.ModCtrl}, "\x1b[3;5~"},
	{"PgUp", uv.Key{Code: uv.KeyPgUp}, "\x1b[5~"},
	{"Ctrl+PgUp", uv.Key{Code: uv.KeyPgUp, Mod: uv.ModCtrl}, "\x1b[5;5~"},
	{"Space", uv.Key{Code: uv.KeySpace, Text: " "}, " "},
	{"Ctrl+Space", uv.Key{Code: uv.KeySpace, Mod: uv.ModCtrl}, "\x1b[32;5u"},
}

func TestEncodeDisambiguate(t *testing.T) {
	for _, c := range disambiguateCases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := Encode(c.key, Disambiguate)
			if !ok || got != c.want {
				t.Fatalf("Encode = %q, %v; want %q, true", got, ok, c.want)
			}
		})
	}
}

func TestEncodeLegacyFallback(t *testing.T) {
	for _, c := range disambiguateCases {
		t.Run(c.name, func(t *testing.T) {
			if got, ok := Encode(c.key, 0); ok {
				t.Fatalf("Encode with no flags = %q, true; want ok false", got)
			}
		})
	}
}

func TestEncodeReportAllKeys(t *testing.T) {
	cases := []keyCase{
		{"a", uv.Key{Code: 'a', Text: "a"}, "\x1b[97u"},
		{"Enter", uv.Key{Code: uv.KeyEnter}, "\x1b[13u"},
		{"Shift+a", uv.Key{Code: 'a', Text: "A", Mod: uv.ModShift}, "\x1b[97;2u"},
		{"Tab", uv.Key{Code: uv.KeyTab}, "\x1b[9u"},
		{"Backspace", uv.Key{Code: uv.KeyBackspace}, "\x1b[127u"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := Encode(c.key, Disambiguate|ReportAllKeys)
			if !ok || got != c.want {
				t.Fatalf("Encode = %q, %v; want %q, true", got, ok, c.want)
			}
		})
	}
}

func TestEncodeUnhandledKeysFallBack(t *testing.T) {
	for name, k := range map[string]uv.Key{
		"zero":       {},
		"left shift": {Code: uv.KeyLeftShift},
		"keypad 5":   {Code: uv.KeyKp5},
	} {
		if got, ok := Encode(k, Disambiguate); ok {
			t.Errorf("%s: Encode = %q, true; want ok false", name, got)
		}
	}
}

func TestEncodeHigherFunctionKeysAndSuper(t *testing.T) {
	if got, _ := Encode(uv.Key{Code: uv.KeyF13}, Disambiguate); got != "\x1b[57376u" {
		t.Errorf("F13 = %q", got)
	}
	if got, _ := Encode(uv.Key{Code: 'a', Mod: uv.ModSuper}, Disambiguate); got != "\x1b[97;9u" {
		t.Errorf("Super+a = %q", got)
	}
}
