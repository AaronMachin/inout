// Package theme holds every colour and border the app draws with, as named
// tokens, so the look can change in one place.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme is the app's colours and border. Every colour is truecolour.
type Theme struct {
	Background color.Color // the window's own background: the text on a badge
	Surface    color.Color // the background of the tab bar
	Raised     color.Color // the background of what sits over the tab: the key popup and the palette
	Border     color.Color // the tab bar's border, and the frame with no tab
	Muted      color.Color // secondary text: folders, numbers, labels, hints
	Text       color.Color // ordinary text
	Accent     color.Color // keys, the app's name, the key popup's and the palette's border
	Selected   color.Color // the background of the selected tab
	Highlight  color.Color // the background of the palette's chosen row
	CopyBadge  color.Color // the background of the COPY badge in the strip
	Running    color.Color // a shell tab with a program running
	Edge       lipgloss.Border
}

// Default is InOut's look, from the agreed mockup. Edge is rounded; a
// square look would be lipgloss.NormalBorder().
func Default() Theme {
	return Theme{
		Background: lipgloss.Color("#101118"),
		Surface:    lipgloss.Color("#14151e"),
		Raised:     lipgloss.Color("#171826"),
		Border:     lipgloss.Color("#2a2d3c"),
		Muted:      lipgloss.Color("#8b90a8"),
		Text:       lipgloss.Color("#d7d9e6"),
		Accent:     lipgloss.Color("#a98bff"),
		Selected:   lipgloss.Color("#1f2030"),
		Highlight:  lipgloss.Color("#2c2250"),
		CopyBadge:  lipgloss.Color("#e0af68"),
		Running:    lipgloss.Color("#e0af68"),
		Edge:       lipgloss.RoundedBorder(),
	}
}

// ProjectColours are the colours a project can take, in the order they are
// handed out: the mockup's four first. None is close to a colour a tab's
// state will use (orange, blue, green, pale purple).
var ProjectColours = []string{
	"#7dcfff", "#ff7eb6", "#d8c4a0", "#bb9af7",
	"#73daca", "#f7768e", "#b4f9f8", "#c0caf5",
}
