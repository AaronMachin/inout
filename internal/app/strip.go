package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

// strip is the bottom row: what the app is waiting for, or the short hint
// of the prefix and the direct keys.
func (m *Model) strip() string {
	t := m.theme
	keyStyle := lipgloss.NewStyle().Foreground(t.Accent)
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	text := lipgloss.NewStyle().Foreground(t.Text)
	mode := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	hints := func(pairs [][2]string) string {
		var parts []string
		for _, p := range pairs {
			parts = append(parts, keyStyle.Render(p[0])+" "+muted.Render(p[1]))
		}
		return strings.Join(parts, "  ")
	}
	switch {
	case m.link == linkReconnecting:
		return text.Render("Reconnecting…")
	case m.link == linkUnreachable:
		return text.Render("Couldn't reach the InOut server. q to quit.")
	}
	switch m.mode {
	case modeCopy:
		return m.copyStrip(text, muted, hints)
	case modeConfirm:
		return text.Render(m.confirm.prompt)
	case modeRename:
		s := mode.Render("Rename") + " " + text.Render(m.input.Value())
		if m.set.Vim && m.input.Normal() {
			s += "  " + muted.Render("normal")
		}
		return s
	case modePalette:
		move := "ctrl+j/k"
		if m.set.Vim && m.palette.input.Normal() {
			move = "j/k"
		}
		return mode.Render("Palette") + "  " + hints([][2]string{
			{move, "move"}, {"tab", "section"}, {"enter", "go"}, {"esc", "close"},
		})
	case modeTabBar:
		move := "↑/↓"
		if m.set.Vim {
			move = "j/k"
		}
		return mode.Render("Tab bar") + "  " + hints([][2]string{
			{move, "move"}, {"enter", "open"}, {"x", "close"}, {"r", "rename"},
			{"K/J", "move tab"}, {"1-9", "open"}, {"esc", "back"},
		})
	}
	if m.mode == modeTab && m.scrolledBack() {
		return text.Render(m.scrollHint())
	}
	var pairs [][2]string
	for _, h := range m.keymap.Hints() {
		pairs = append(pairs, [2]string{h.Key, h.Label})
	}
	s := hints(pairs)
	if m.mode == modePrefix {
		s = mode.Render("Commands") + "  " + s
	}
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	return s
}

// renamePrefixWidth is where the rename text starts in the strip, for the cursor.
const renamePrefixWidth = len("Rename ")

// copyStrip is the strip in copy mode: the search being typed, or a COPY
// badge and the keys.
func (m *Model) copyStrip(text, muted lipgloss.Style, hints func([][2]string) string) string {
	c := m.copy
	if c.search != nil {
		return text.Render("/" + c.search.Value())
	}
	pairs := [][2]string{
		{"hjkl w b e f {}", "move"}, {"v V ctrl+v", "select"}, {"y", "copy"},
		{"/ n N", "search"}, {"q", "leave"},
	}
	if !m.set.Vim {
		pairs = [][2]string{
			{"arrows", "move"}, {"shift+arrows", "select"}, {"enter", "copy"},
			{"/", "search"}, {"esc", "leave"},
		}
	}
	s := lipgloss.NewStyle().Foreground(m.theme.Background).Background(m.theme.CopyBadge).Bold(true).Render(" COPY ")
	if back := m.copy.base - m.viewTop(); back > 0 {
		s += " " + muted.Render("↑ "+strconv.Itoa(back))
	}
	s += "  " + hints(pairs)
	if m.notice != "" {
		s = text.Render(m.notice) + "  " + s
	}
	return s
}
