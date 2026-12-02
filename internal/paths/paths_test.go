package paths

import (
	"path/filepath"
	"testing"
)

func TestPathsHonourEnv(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", "/tmp/c")
	t.Setenv("INOUT_STATE_DIR", "/tmp/s")
	want := map[string]string{
		ConfigDir():        "/tmp/c",
		StateDir():         "/tmp/s",
		Socket():           "/tmp/c/inout.sock",
		Settings():         "/tmp/c/settings.json",
		Tabs():             "/tmp/s/tabs.json",
		ServerLog():        "/tmp/s/server.log",
		AppLog():           "/tmp/s/app.log",
		HolderSocket("ab"): filepath.Join("/tmp/s/holders", "ab.sock"),
		HolderExit("ab"):   filepath.Join("/tmp/s/holders", "ab.exit"),
		HolderLog("ab"):    filepath.Join("/tmp/s/holders", "ab.log"),
	}
	for got, exp := range want {
		if got != exp {
			t.Errorf("got %q want %q", got, exp)
		}
	}
}

func TestPathsDefaults(t *testing.T) {
	t.Setenv("INOUT_CONFIG_DIR", "")
	t.Setenv("INOUT_STATE_DIR", "")
	t.Setenv("HOME", "/home/x")
	if ConfigDir() != "/home/x/.config/inout" {
		t.Errorf("config %q", ConfigDir())
	}
	if StateDir() != "/home/x/.local/share/inout" {
		t.Errorf("state %q", StateDir())
	}
}
