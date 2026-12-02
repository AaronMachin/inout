// Package theme holds every colour and border the app draws with, as named
// tokens, so the look can change in one place.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme is the app's colours and border.
type Theme struct {
	Accent   color.Color // keys, the focused tab, the popup's titles
	Muted    color.Color // secondary text: folders, labels, hints
	Text     color.Color // ordinary text
	Surface  color.Color // the background of the popup and the strip
	Selected color.Color // the background of the selected row
	Border   color.Color // the colour of borders
	Edge     lipgloss.Border
}

// Default is the placeholder look, taken from the test app until the real
// one is worked out.
func Default() Theme {
	return Theme{
		Accent:   lipgloss.Color("#a98bff"),
		Muted:    lipgloss.Color("#6b6f85"),
		Text:     lipgloss.Color("#d9dcef"),
		Surface:  lipgloss.Color("#1d1e29"),
		Selected: lipgloss.Color("#2a2c3b"),
		Border:   lipgloss.Color("#6b6f85"),
		Edge:     lipgloss.RoundedBorder(),
	}
}

// ProjectColours are the colours a project can take, in the order they are
// handed out. None is close to a colour a tab's state will use.
var ProjectColours = []string{
	"#7dcfff", "#e0af68", "#9ece6a", "#f7768e",
	"#bb9af7", "#ff9e64", "#73daca", "#c0caf5",
}
