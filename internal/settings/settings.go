// Package settings loads the user's settings file over built-in defaults.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type KeyPopup struct {
	Corner  string `json:"corner"`
	DelayMs int    `json:"delayMs"`
}

type Settings struct {
	Prefix     string            `json:"prefix"`
	Shell      string            `json:"shell"`
	Scrollback int               `json:"scrollback"`
	View       []string          `json:"view"`
	Edit       []string          `json:"edit"`
	Keys       map[string]string `json:"keys"`
	Vim        bool              `json:"vim"`
	KeyPopup   KeyPopup          `json:"keyPopup"`
	// LineNumbers is when the gutter of relative line numbers shows beside a
	// tab's rows: "copy" (in copy mode and while scrolled back), "always" or "off".
	LineNumbers string `json:"lineNumbers"`
}

var lineNumbers = map[string]bool{"copy": true, "always": true, "off": true}

var corners = map[string]bool{"bottom-right": true, "top-right": true, "bottom-left": true, "top-left": true}

func defaults() Settings {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	return Settings{
		Prefix:      "ctrl+space",
		Shell:       shell,
		Scrollback:  10000,
		View:        []string{"nvim", "-R"},
		Edit:        []string{"nvim"},
		Keys:        map[string]string{},
		Vim:         true,
		KeyPopup:    KeyPopup{Corner: "bottom-right", DelayMs: 300},
		LineNumbers: "copy",
	}
}

// Load reads path over the defaults. A missing file gives the defaults. A
// broken file gives the defaults and an error to show once.
func Load(path string) (Settings, error) {
	def := defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	s := defaults()
	if err := json.Unmarshal(data, &s); err != nil {
		return def, fmt.Errorf("settings %s: %w", path, err)
	}
	if s.Keys == nil {
		s.Keys = map[string]string{}
	}
	if !corners[s.KeyPopup.Corner] {
		s.KeyPopup.Corner = def.KeyPopup.Corner
	}
	if s.KeyPopup.DelayMs < 0 {
		s.KeyPopup.DelayMs = def.KeyPopup.DelayMs
	}
	if !lineNumbers[s.LineNumbers] {
		s.LineNumbers = def.LineNumbers
	}
	return s, nil
}
