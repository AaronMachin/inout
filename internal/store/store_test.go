package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	in := []TabRecord{{
		ID: "a", Name: "n", Renamed: true, Kind: "claude", Cwd: "/x/y", Project: "/x",
		Argv: []string{"claude", "-c"}, ClaudeSession: "s1", Order: 2,
		Modes: Modes{Kitty: []int{1, 5}, AltScreen: true, Mouse: []int{1002, 1006}},
	}, {ID: "b", Kind: "shell", Order: 3}}
	if err := Save(p, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadTabs(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v", out)
	}
}

func TestSaveLeavesNoTmp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tabs.json")
	if err := Save(p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp left behind")
	}
}

func TestLoadTabsMissing(t *testing.T) {
	out, err := LoadTabs(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(out) != 0 {
		t.Fatalf("%v %v", out, err)
	}
}
