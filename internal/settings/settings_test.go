package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("SHELL", "/bin/fish")
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Prefix: "ctrl+space", Shell: "/bin/fish", Scrollback: 10000,
		View: []string{"nvim", "-R"}, Edit: []string{"nvim"}, Keys: map[string]string{},
		Vim: true, KeyPopup: KeyPopup{Corner: "bottom-right", DelayMs: 300}, LineNumbers: "copy",
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v", s)
	}
}

func TestDefaultShellFallback(t *testing.T) {
	t.Setenv("SHELL", "")
	s, _ := Load(filepath.Join(t.TempDir(), "none.json"))
	if s.Shell != "/bin/zsh" {
		t.Fatal(s.Shell)
	}
}

func TestLoadOverrides(t *testing.T) {
	s, err := Load(write(t, `{"prefix":"ctrl+b","unknown":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Prefix != "ctrl+b" || !s.Vim || s.Scrollback != 10000 || s.KeyPopup.DelayMs != 300 {
		t.Fatalf("%+v", s)
	}
}

func TestLoadVimOff(t *testing.T) {
	s, err := Load(write(t, `{"vim": false}`))
	if err != nil || s.Vim {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestLoadBroken(t *testing.T) {
	s, err := Load(write(t, `{`))
	if err == nil {
		t.Fatal("want error")
	}
	if s.Prefix != "ctrl+space" || !s.Vim {
		t.Fatalf("%+v", s)
	}
}

func TestKeyPopupValidation(t *testing.T) {
	s, err := Load(write(t, `{"keyPopup":{"corner":"middle","delayMs":-5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.KeyPopup.Corner != "bottom-right" || s.KeyPopup.DelayMs != 300 {
		t.Fatalf("%+v", s.KeyPopup)
	}
	s, _ = Load(write(t, `{"keyPopup":{"corner":"top-left","delayMs":0}}`))
	if s.KeyPopup.Corner != "top-left" || s.KeyPopup.DelayMs != 0 {
		t.Fatalf("%+v", s.KeyPopup)
	}
}

func TestLineNumbersValidation(t *testing.T) {
	for body, want := range map[string]string{
		`{"lineNumbers":"always"}`:    "always",
		`{"lineNumbers":"off"}`:       "off",
		`{"lineNumbers":"copy"}`:      "copy",
		`{"lineNumbers":"sometimes"}`: "copy",
		`{"lineNumbers":""}`:          "copy",
	} {
		s, err := Load(write(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if s.LineNumbers != want {
			t.Errorf("%s: lineNumbers %q, want %q", body, s.LineNumbers, want)
		}
	}
}
