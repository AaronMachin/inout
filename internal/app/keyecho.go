package app

// This file is inout keys: a small program that prints the name of each key
// it gets, so key handling in a terminal can be checked rather than guessed.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// KeyEcho prints each key, and each wheel notch, by the name the app's key
// bindings use, until ctrl+c is pressed twice in a row.
type KeyEcho struct {
	ctrlC bool // the last key was ctrl+c
}

func NewKeyEcho() *KeyEcho { return &KeyEcho{} }

func (e *KeyEcho) Init() tea.Cmd { return nil }

func (e *KeyEcho) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	name, ok := describe(msg)
	if !ok {
		return e, nil
	}
	if _, isKey := msg.(tea.KeyPressMsg); isKey {
		if name == "ctrl+c" && e.ctrlC {
			return e, tea.Quit
		}
		e.ctrlC = name == "ctrl+c"
	}
	return e, tea.Println(name)
}

func (e *KeyEcho) View() tea.View {
	text := "Press keys to see their names. Ctrl+c twice to quit.\n"
	if e.ctrlC {
		text = "Press ctrl+c again to quit.\n"
	}
	v := tea.NewView(text)
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// describe names a key press or wheel notch.
func describe(msg tea.Msg) (string, bool) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return msg.String(), true
	case tea.MouseWheelMsg:
		// Bubble Tea says "wheelup" and "ctrl+wheeldown".
		return strings.Replace(msg.String(), "wheel", "wheel ", 1), true
	}
	return "", false
}
