package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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
	case modeHelp:
		return m.helpStrip(mode, muted, hints)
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
	prefix := keyStyle.Render(m.keymap.Prefix())
	if m.mode == modePrefix {
		// The prefix lit in the popup's border colour, so the popup above
		// reads as coming from it.
		prefix = lipgloss.NewStyle().Background(t.Accent).Foreground(t.Raised).Bold(true).Render(" " + m.keymap.Prefix() + " ")
	}
	s := prefix + " " + muted.Render("commands")
	chip := lipgloss.NewStyle().Background(t.Raised).Foreground(t.Accent).Bold(true)
	sep := muted.Render(" │ ")
	// The untitled group (help) goes first, next to the prefix, so a narrow
	// window cuts off a group's last key rather than how to get help.
	groups := m.keymap.HintGroups()
	if n := len(groups); n > 0 && groups[n-1].Title == "" {
		groups = append(groups[n-1:], groups[:n-1]...)
	}
	for _, g := range groups {
		var pairs [][2]string
		for _, h := range g.Hints {
			pairs = append(pairs, [2]string{shortKey(h.Key), h.Label})
		}
		s += sep
		if g.Title != "" {
			s += chip.Render(" "+g.Title+" ") + " "
		}
		s += hints(pairs)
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

// shortKey writes a key the short way the strip uses: ^ for ctrl, ⌥ for
// alt and ⇧ for shift, in the Mac's order, so ctrl+shift+n/p is ^⇧n/p.
func shortKey(k string) string {
	parts := strings.Split(k, "+")
	if len(parts) < 2 || parts[len(parts)-1] == "" {
		return k
	}
	has := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		has[p] = true
	}
	out := ""
	for _, mod := range []struct{ name, sign string }{{"ctrl", "^"}, {"alt", "⌥"}, {"shift", "⇧"}} {
		if has[mod.name] {
			out += mod.sign
			delete(has, mod.name)
		}
	}
	if len(has) > 0 {
		return k // a modifier with no sign: leave it whole
	}
	return out + parts[len(parts)-1]
}

// appLabel is the app's name, muted at the right end of the strip.
const appLabel = "InOut Term"

// stripRow is the strip as drawn, m.w wide, with the app's name at the
// right end when there's room for it after the strip's own text and two
// spaces; otherwise it's left out.
func (m *Model) stripRow() string {
	s := m.strip()
	used := ansi.StringWidth(s)
	label := ansi.StringWidth(appLabel)
	if used+2+label > m.w {
		return fit(s, m.w)
	}
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	return s + strings.Repeat(" ", m.w-used-label) + muted.Render(appLabel)
}
