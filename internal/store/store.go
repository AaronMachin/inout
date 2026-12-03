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

// Save writes tabs to path.tmp, flushes it to disk, then renames it over path.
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
	return WriteFile(path, data)
}

// syncFile flushes f to disk; tests stand in for it.
var syncFile = (*os.File).Sync

// WriteFile replaces path with data as one step: it writes path.tmp, flushes
// it to disk (on macOS, past the drive's own cache), then renames it over
// path. Without the flush, a power cut soon after the rename can leave path
// empty.
func WriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = syncFile(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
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
