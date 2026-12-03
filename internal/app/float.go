package app

// This file is the floating terminal: one shell per tab, shown in a box
// over the tab area with Ctrl+\. While it shows it is the focused terminal:
// keys, paste, copy mode, scrolling back and the gutter all work on it. It
// follows the tab you're on, and the tab under it keeps updating.

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// The box is inset these percentages of the tab area from its left and
// right, its top, and its bottom.
const floatSidePct, floatTopPct, floatBottomPct = 8, 8, 10

// heldMax is the most bytes of keys and pastes held for a float being made.
const heldMax = 4 << 10

// floatTooSmall is the strip's notice when the tab area can't fit the box.
const floatTooSmall = "The window is too small for the floating terminal"

// floatMinRows is the fewest rows the box takes when the tab area has them:
// its border, its row of floats, a row of terminal and its row of keys.
const floatMinRows = 5

// floatFor is the id of owner's float, or "" when it has none.
func (m *Model) floatFor(owner string) string {
	if owner == "" {
		return ""
	}
	if i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.FloatOf == owner }); i >= 0 {
		return m.floats[i].ID
	}
	return ""
}

// shownFloat is the float on screen: the focused tab's, while the float
// shows and once the server has made it.
func (m *Model) shownFloat() string {
	if !m.floatShown {
		return ""
	}
	return m.floatFor(m.focused)
}

// termID is the focused terminal: the float while it shows, otherwise the
// focused tab. It is "" while a float that shows is still being made.
func (m *Model) termID() string {
	if m.floatShown {
		return m.shownFloat()
	}
	return m.focused
}

// termArea is the focused terminal's size in the window, gutter included.
func (m *Model) termArea() (w, h int) {
	if m.shownFloat() != "" {
		return m.floatInner()
	}
	return m.tabArea()
}

// termOrigin is where the focused terminal's top left cell is in the window.
func (m *Model) termOrigin() (x, y int) {
	if m.shownFloat() != "" {
		bx, by, _, _ := m.floatRect()
		return bx + 1, by + 2 // inside the border and below the row of floats
	}
	return m.tabOrigin()
}

// floatRect is the box in the window: inset from the tab area's sides, top
// and bottom, but never fewer than floatMinRows rows when the area has them.
func (m *Model) floatRect() (x, y, w, h int) {
	tabW, tabH := m.tabArea()
	side, top, bottom := tabW*floatSidePct/100, tabH*floatTopPct/100, tabH*floatBottomPct/100
	w, h = tabW-2*side, tabH-top-bottom
	if h < floatMinRows {
		h = min(floatMinRows, tabH) // floatFits keeps it from showing below that
		top = (tabH - h) / 2
	}
	ox, oy := m.tabOrigin()
	return ox + side, oy + top, w, h
}

// floatInner is the float's terminal size inside the box: less the border,
// the row of floats and the row of keys.
func (m *Model) floatInner() (w, h int) {
	_, _, bw, bh := m.floatRect()
	return max(bw-2, 1), max(bh-4, 1)
}

// floatFits reports whether the tab area has room for the box.
func (m *Model) floatFits() bool {
	_, tabH := m.tabArea()
	return tabH >= floatMinRows
}

// isTab reports whether id is a tab (not a float) the window knows.
func (m *Model) isTab(id string) bool {
	return slices.ContainsFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == id })
}

// toggleFloat shows the focused tab's float, asking the server for it on
// first use, or hides it; its shell keeps running.
func (m *Model) toggleFloat() {
	if m.focused == "" {
		return
	}
	if m.floatShown {
		m.hideFloat()
		m.syncShow()
		return
	}
	if !m.floatFits() {
		m.notice = floatTooSmall
		return
	}
	m.leaveCopy()
	m.floatShown = true
	m.askFloat()
	m.sendShow()
}

// closeFloat closes the float that shows, asking first when something runs
// in it, and hides it. The tab under it stays.
func (m *Model) closeFloat() {
	id := m.shownFloat()
	i := slices.IndexFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == id })
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: id})
		if m.shownFloat() == id {
			m.hideFloat()
			m.syncShow()
		}
		return nil
	}
	if !m.floats[i].Running {
		close()
		return
	}
	label := "⌗"
	if at := m.focusedIndex(); at >= 0 {
		label += " " + strconv.Itoa(at+1) + " " + m.tabs[at].Name
	}
	m.ask("Close "+label+"? y/n", modeTab, close)
}

// hideFloat hides the float and lets go of anything typed for it. Callers
// send the show.
func (m *Model) hideFloat() {
	m.leaveCopy()
	m.floatShown = false
	m.dropHeld()
}

// toTerm sends a key or paste to the focused terminal. While the float is
// being made it is held, up to heldMax bytes, and sent once the float comes.
func (m *Model) toTerm(msg protocol.Message) {
	if id := m.termID(); id != "" {
		msg.Tab = id
		m.send(msg)
		return
	}
	if !m.floatShown || m.floatAsked == "" {
		return
	}
	n := len(msg.Text) + 1
	if msg.Key != nil {
		n += len(msg.Key.Text)
	}
	if m.heldBytes+n > heldMax {
		m.notice = "The floating terminal is still starting, so typing past 4 KB was dropped"
		return
	}
	m.floatHeld = append(m.floatHeld, msg)
	m.heldBytes += n
}

// sendHeld sends what was typed while the float was being made, in order,
// once it shows.
func (m *Model) sendHeld() {
	id := m.shownFloat()
	if id == "" || len(m.floatHeld) == 0 {
		return
	}
	for _, msg := range m.floatHeld {
		msg.Tab = id
		m.send(msg)
	}
	m.dropHeld()
}

func (m *Model) dropHeld() { m.floatHeld, m.heldBytes = nil, 0 }

// askFloat asks the server for the focused tab's float when the float shows
// and the tab has none, unless it has already been asked.
func (m *Model) askFloat() {
	if !m.floatShown || m.focused == "" || m.floatFor(m.focused) != "" || m.floatAsked == m.focused {
		return
	}
	m.floatSeq++
	m.floatAsked, m.floatAskID = m.focused, "float-"+strconv.Itoa(m.floatSeq)
	m.send(protocol.Message{Type: protocol.TypeNew, ID: m.floatAskID, Kind: "shell", FloatOf: m.focused})
}

// floatRefused deals with the server refusing the float asked for last
// (id): the float hides. A refusal of an earlier ask changes nothing.
func (m *Model) floatRefused(id string) {
	if id != m.floatAskID || m.floatAsked == "" {
		return
	}
	m.floatAsked = ""
	if m.floatShown && m.shownFloat() == "" {
		m.hideFloat()
		m.syncShow()
	}
}

// floatsChanged follows a new list of floats: the float hides when the one
// that showed (before) has gone, and a float asked for has come.
func (m *Model) floatsChanged(before string) {
	if before != "" && !slices.ContainsFunc(m.floats, func(t protocol.TabInfo) bool { return t.ID == before }) {
		m.hideFloat()
	}
	if m.floatAsked != "" && (m.floatFor(m.floatAsked) != "" || !m.isTab(m.floatAsked)) {
		m.floatAsked = ""
	}
}

// floatBox draws the box: its border in the tab's project colour, a row
// listing every float by its tab's number and name with the one showing
// highlighted, the float's terminal, and a row of keys.
func (m *Model) floatBox() string {
	_, _, w, _ := m.floatRect()
	inner := max(w-2, 1)
	_, rows := m.floatInner()
	border := m.theme.Muted
	if i := m.focusedIndex(); i >= 0 {
		border = m.projectColour(m.tabs[i])
	}
	var out []string
	out = append(out, m.floatTabsRow(inner))
	tabRows := m.tabRows(rows)
	gutter := ""
	if m.gutter > 0 {
		gutter = m.gutterRows(rows)
	}
	gutterLines := strings.Split(gutter, "\n")
	for y := range rows {
		row := ""
		if y < len(tabRows) {
			row = tabRows[y]
		}
		if m.gutter > 0 && y < len(gutterLines) {
			row = gutterLines[y] + row
		}
		out = append(out, cut(row, inner))
	}
	out = append(out, m.floatKeysRow(inner))
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(border).Render(strings.Join(out, "\n"))
}

// floatTabsRow is the box's top row: "⌗ <number> <name>" for each tab with a
// float, by the tab's number, then the float's folder when there's room.
func (m *Model) floatTabsRow(width int) string {
	t := m.theme
	muted := lipgloss.NewStyle().Foreground(t.Muted)
	var parts []string
	shown := m.shownFloat()
	folderOf := ""
	for i, tab := range m.tabs {
		f := m.floatFor(tab.ID)
		if f == "" {
			continue
		}
		label := " ⌗ " + strconv.Itoa(i+1) + " " + tab.Name + " "
		if f == shown {
			parts = append(parts, lipgloss.NewStyle().Foreground(m.projectColour(tab)).Bold(true).Background(t.Selected).Render(label))
			folderOf = m.floats[slices.IndexFunc(m.floats, func(ft protocol.TabInfo) bool { return ft.ID == f })].Cwd
		} else {
			parts = append(parts, muted.Render(label))
		}
	}
	row := strings.Join(parts, muted.Render("│"))
	if folderOf != "" {
		dir := folder(folderOf, m.home, max(width/3, 1))
		if gap := width - ansi.StringWidth(row) - ansi.StringWidth(dir) - 1; gap >= 1 {
			row += strings.Repeat(" ", gap) + muted.Render(dir) + " "
		}
	}
	return fit(row, width)
}

// floatKeysRow is the box's bottom row: the key that hides it, and the keys
// that move to other tabs' floats.
func (m *Model) floatKeysRow(width int) string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Accent)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	row := " " + keyStyle.Render(m.keymap.KeyFor(keys.Float)) + " " + muted.Render("hide")
	if next, prev := m.keymap.KeyFor(keys.NextTab), m.keymap.KeyFor(keys.PrevTab); next != "" && prev != "" {
		row += "  " + keyStyle.Render(keyPair(next, prev)) + " " + muted.Render("other tabs' floats")
	}
	return fit(row, width)
}

// keyPair shows two keys that differ only in their last part as one:
// "ctrl+shift+n/p".
func keyPair(a, b string) string {
	i, j := strings.LastIndex(a, "+"), strings.LastIndex(b, "+")
	if i >= 0 && i == j && a[:i] == b[:j] {
		return a + "/" + b[i+1:]
	}
	return a + " " + b
}

// cut cuts or pads a terminal row to exactly width cells, without the
// ellipsis fit adds, so the box hides what is under it.
func cut(row string, width int) string {
	row = ansi.Truncate(row, width, "")
	return row + "\x1b[m" + strings.Repeat(" ", max(width-ansi.StringWidth(row), 0))
}
