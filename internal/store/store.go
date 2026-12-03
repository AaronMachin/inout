// Package store saves and loads the record of each tab across server restarts.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Modes are the terminal modes the server restores before a replay.
type Modes struct {
	Kitty     []int `json:"kitty"`
	AltScreen bool  `json:"altScreen"`
	Mouse     []int `json:"mouse"`
}

// TabRecord is one saved tab. Project is the git root of Cwd (the main
// checkout for a worktree), or Cwd itself outside git. Kind is "shell",
// "claude" or "command". FloatOf is set on a floating terminal's record to
// the id of the tab it belongs to; a tab has at most one.
type TabRecord struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Renamed       bool     `json:"renamed"`
	Kind          string   `json:"kind"`
	Cwd           string   `json:"cwd"`
	Project       string   `json:"project"`
	Argv          []string `json:"argv"`
	ClaudeSession string   `json:"claudeSession"`
	Order         int      `json:"order"`
	Modes         Modes    `json:"modes"`
	FloatOf       string   `json:"floatOf,omitempty"`
}

// Save writes tabs to path.tmp, then renames it over path.
func Save(path string, tabs []TabRecord) error {
	if tabs == nil {
		tabs = []TabRecord{}
	}
	data, err := json.MarshalIndent(tabs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// LoadTabs reads path. A missing file gives no tabs and no error.
func LoadTabs(path string) ([]TabRecord, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []TabRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	var tabs []TabRecord
	if err := json.Unmarshal(data, &tabs); err != nil {
		return nil, err
	}
	return tabs, nil
}
