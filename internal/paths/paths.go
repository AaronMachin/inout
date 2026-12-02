// Package paths resolves where InOut keeps its settings, socket and state.
package paths

import (
	"os"
	"path/filepath"
)

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

// ConfigDir is INOUT_CONFIG_DIR, or ~/.config/inout.
func ConfigDir() string {
	if d := os.Getenv("INOUT_CONFIG_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".config", "inout")
}

// StateDir is INOUT_STATE_DIR, or ~/.local/share/inout.
func StateDir() string {
	if d := os.Getenv("INOUT_STATE_DIR"); d != "" {
		return d
	}
	return filepath.Join(home(), ".local", "share", "inout")
}

func Socket() string    { return filepath.Join(ConfigDir(), "inout.sock") }
func Settings() string  { return filepath.Join(ConfigDir(), "settings.json") }
func Projects() string  { return filepath.Join(StateDir(), "projects.json") }
func Tabs() string      { return filepath.Join(StateDir(), "tabs.json") }
func ServerLog() string { return filepath.Join(StateDir(), "server.log") }
func AppLog() string    { return filepath.Join(StateDir(), "app.log") }

func holders() string { return filepath.Join(StateDir(), "holders") }

func HolderSocket(id string) string { return filepath.Join(holders(), id+".sock") }
func HolderExit(id string) string   { return filepath.Join(holders(), id+".exit") }
func HolderLog(id string) string    { return filepath.Join(holders(), id+".log") }
