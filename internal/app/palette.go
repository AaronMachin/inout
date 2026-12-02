package app

// This file is the command palette: a box over the tab area with a query
// line, the open tabs, then every action, fuzzy matched on the query.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// paletteMaxWidth is the widest the box gets, and paletteHeightPct the share
// of the tab area's height it may take.
const (
	paletteMaxWidth  = 100
	paletteHeightPct = 70
)

// paletteDim is how much the screen is dimmed behind the palette.
const paletteDim = 0.3

const (
	sectionTabs = iota
	sectionActions
)

// palette is the open palette's state.
type palette struct {
	input *Input
	colon bool // opened with : in vim mode, so the prompt is :
	// command is set when it was opened with the : key (vim or not): only then
	// is the text after an action's name its argument.
	command bool
	sel     int // the highlighted result
	top     int // the first visible line of the list

	// insertNav moves for the always-keys only (letters go to the query);
	// normalNav is vim's moves, used while the query is in normal mode.
	insertNav, normalNav *keys.Nav
}

// palItem is one result row.
type palItem struct {
	section int
	tab     int // the tab's place in the tab list, or -1 for an action
	action  keys.Action
	label   string
	right   string // the project for a tab, the key for an action
	arg     string // what was typed after the action's name
	score   int
}

// projectMsg is a tab's project, worked out off the UI thread.
type projectMsg struct{ cwd, name string }

// takesArgument is the actions that use the text after their name.
var takesArgument = map[keys.Action]bool{keys.RenameTab: true}

func (m *Model) openPalette(viaColon bool) tea.Cmd {
	m.mode, m.popupShown = modePalette, false
	m.palette = &palette{
		input: NewInput("", m.set.Vim), colon: viaColon && m.set.Vim, command: viaColon,
		insertNav: keys.NewNav(false), normalNav: keys.NewNav(true),
	}
	m.palette.sel = m.paletteBest(m.paletteResults())
	return m.resolveProjects()
}

func (m *Model) closePalette() {
	m.mode, m.palette = modeTab, nil
}

// paletteResults is the rows to show for the query: tabs, then actions, each
// best match first.
func (m *Model) paletteResults() []palItem {
	if m.palette == nil {
		return nil
	}
	q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.palette.input.Value()), ":"))
	if first, rest, ok := strings.Cut(q, " "); ok && m.palette.command {
		if rest = strings.TrimSpace(rest); rest != "" {
			var out []palItem
			for _, a := range keys.All() {
				if !takesArgument[a] || !strings.HasPrefix(strings.ToLower(a.Label()), strings.ToLower(first)) {
					continue
				}
				if s := fuzzy(first, a.Label()); s >= 0 {
					out = append(out, palItem{section: sectionActions, tab: -1, action: a, label: a.Label(), right: rest, arg: rest, score: s})
				}
			}
			if len(out) > 0 {
				sortByScore(out)
				return out
			}
		}
	}
	var tabs, actions []palItem
	for i, t := range m.tabs {
		if s := fuzzy(q, t.Name); s >= 0 {
			tabs = append(tabs, palItem{section: sectionTabs, tab: i, label: strconv.Itoa(i+1) + "  " + t.Name,
				right: m.projectOf(t.Cwd), score: s})
		}
	}
	for _, a := range keys.All() {
		if a.TabNumber() > 0 {
			continue // the tab section opens any tab
		}
		if s := fuzzy(q, a.Label()); s >= 0 {
			actions = append(actions, palItem{section: sectionActions, tab: -1, action: a, label: a.Label(),
				right: m.keymap.KeyFor(a), score: s})
		}
	}
	sortByScore(tabs)
	sortByScore(actions)
	return append(tabs, actions...)
}

func sortByScore(items []palItem) {
	slices.SortStableFunc(items, func(a, b palItem) int { return b.score - a.score })
}

// paletteBest is the row to highlight: the best score, the earliest row (so
// a tab) winning a tie.
func (m *Model) paletteBest(res []palItem) int {
	best := 0
	for i, it := range res {
		if it.score > res[best].score {
			best = i
		}
	}
	return best
}

// fuzzy scores text against query, or -1 when it doesn't match. The query's
// letters must appear in order, in any case; a run inside one word, an early
// start and a match at the start of a word score higher.
func fuzzy(query, text string) int {
	if query == "" {
		return 0
	}
	q, t := []rune(strings.ToLower(query)), []rune(strings.ToLower(text))
	if at := strings.Index(string(t), string(q)); at >= 0 {
		score := 1000 - len([]rune(string(t)[:at]))*10
		if at == 0 {
			score += 200
		}
		return score
	}
	score, ti, last := 0, 0, -2
	for _, r := range q {
		for ti < len(t) && t[ti] != r {
			ti++
		}
		if ti >= len(t) {
			return -1
		}
		switch {
		case ti == last+1:
			score += 8
		case ti == 0 || !unicode.IsLetter(t[ti-1]) && !unicode.IsDigit(t[ti-1]):
			score += 6
		default:
			score++
		}
		last = ti
		ti++
	}
	return score - len(t)/8
}

// paletteKey handles a key while the palette is open.
func (m *Model) paletteKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.palette
	k := msg.String()
	before := p.input.Value()
	res := m.paletteResults()
	switch {
	case k == "tab":
		m.paletteSection(res, 1)
	case k == "shift+tab":
		m.paletteSection(res, -1)
	case k == "ctrl+j":
		m.paletteMove(res, keys.Down)
	case k == "ctrl+k":
		m.paletteMove(res, keys.Up)
	default:
		if move, handled := m.paletteNav(k); handled {
			if move != 0 {
				m.paletteMove(res, move)
			}
			break
		}
		switch p.input.Feed(k, msg.Text) {
		case Accepted:
			return m.paletteAccept(res)
		case Cancelled:
			m.closePalette()
			return nil
		}
	}
	if p.input.Value() != before {
		p.sel = m.paletteBest(m.paletteResults())
	}
	return m.resolveProjects()
}

// paletteNav turns k into a move of the results. handled is true when k was
// a move key (even one still waiting for its second key); the query gets
// every other key. Letters move the results only while a vim query is in
// normal mode.
func (m *Model) paletteNav(k string) (move keys.Move, handled bool) {
	p := m.palette
	if k == "enter" || k == "esc" || k == "left" || k == "right" {
		return 0, false // the query's own: left and right move its caret
	}
	nav := p.insertNav
	if m.set.Vim && p.input.Normal() {
		if p.input.Pending() {
			return 0, false
		}
		nav = p.normalNav
		switch k {
		case "j", "k", "G", "g", "ctrl+d", "ctrl+u":
		default:
			if !nav.Pending() {
				if _, _, ok := p.insertNav.Feed(k); !ok {
					return 0, false
				}
			}
		}
	} else {
		p.normalNav.Reset()
	}
	if mv, _, ok := nav.Feed(k); ok {
		return mv, true
	}
	return 0, nav.Pending()
}

func (m *Model) paletteMove(res []palItem, move keys.Move) {
	p := m.palette
	page := max(m.paletteRows()/2, 1)
	switch move {
	case keys.Up:
		p.sel--
	case keys.Down:
		p.sel++
	case keys.HalfPageUp:
		p.sel -= page
	case keys.HalfPageDown:
		p.sel += page
	case keys.Top:
		p.sel = 0
	case keys.Bottom:
		p.sel = len(res) - 1
	}
	p.sel = max(min(p.sel, len(res)-1), 0)
}

// paletteSection jumps to the first row of the next (or previous) section
// that has rows, wrapping round.
func (m *Model) paletteSection(res []palItem, step int) {
	p := m.palette
	if len(res) == 0 {
		return
	}
	cur := res[min(p.sel, len(res)-1)].section
	s := (cur + step + 2) % 2 // there are two sections
	if at := slices.IndexFunc(res, func(it palItem) bool { return it.section == s }); at >= 0 {
		p.sel = at
	}
}

// paletteAccept opens the highlighted tab or runs the highlighted action,
// as its key would.
func (m *Model) paletteAccept(res []palItem) tea.Cmd {
	sel := m.palette.sel
	m.closePalette()
	if sel < 0 || sel >= len(res) {
		return nil
	}
	it := res[sel]
	switch {
	case it.tab >= 0:
		if it.tab < len(m.tabs) {
			m.setFocus(m.tabs[it.tab].ID)
		}
	case it.arg != "" && it.action == keys.RenameTab:
		if m.focused != "" {
			m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.focused, Name: it.arg})
		}
	default:
		return m.do(it.action)
	}
	return nil
}

// projectOf is the project shown for a tab in cwd: the git root's folder name
// once it has been looked up, until then the cwd's own folder name.
func (m *Model) projectOf(cwd string) string {
	if cwd == "" {
		return ""
	}
	if name, ok := m.projects[cwd]; ok {
		return name
	}
	return filepath.Base(cwd)
}

// resolveProjects looks up the project of every tab cwd not asked about yet,
// off the UI thread.
func (m *Model) resolveProjects() tea.Cmd {
	var cmds []tea.Cmd
	for _, t := range m.tabs {
		if t.Cwd == "" || m.projectAsked[t.Cwd] {
			continue
		}
		m.projectAsked[t.Cwd] = true
		cwd := t.Cwd
		cmds = append(cmds, func() tea.Msg { return projectMsg{cwd, gitRootName(cwd)} })
	}
	return tea.Batch(cmds...)
}

// gitRootName is the name of the folder holding the .git above cwd (a folder
// for a clone, a file for a worktree), or cwd's own folder name.
func gitRootName(cwd string) string {
	for dir := cwd; ; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return filepath.Base(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return filepath.Base(cwd)
		}
		dir = parent
	}
}

// ---- drawing ----

// paletteRect is where the box goes: centred over the tab area.
func (m *Model) paletteRect() (x, y, w, h int) {
	tabW, tabH := m.tabArea()
	w = min(paletteMaxWidth, tabW)
	h = min(max(tabH*paletteHeightPct/100, 3), tabH)
	return m.barWidth() + (tabW-w)/2, (tabH - h) / 2, w, h
}

// paletteRows is how many lines of results the box has.
func (m *Model) paletteRows() int {
	_, _, _, h := m.paletteRect()
	return max(h-3, 1) // the border and the query line
}

type palLine struct {
	header string // a section's title, or "" for a result
	item   int
}

// paletteLines is the list as drawn: a title above each section that has rows.
func paletteLines(res []palItem) []palLine {
	var out []palLine
	for i, it := range res {
		if i == 0 || res[i-1].section != it.section {
			title := "Tabs"
			if it.section == sectionActions {
				title = "Actions"
			}
			out = append(out, palLine{header: title, item: -1})
		}
		out = append(out, palLine{item: i})
	}
	return out
}

// scrollPalette keeps the highlighted row in view.
func (m *Model) scrollPalette() {
	p := m.palette
	if p == nil {
		return
	}
	res := m.paletteResults()
	p.sel = max(min(p.sel, len(res)-1), 0)
	lines := paletteLines(res)
	at := slices.IndexFunc(lines, func(l palLine) bool { return l.item == p.sel })
	if at < 0 {
		p.top = 0
		return
	}
	if at > 0 && lines[at-1].header != "" {
		at-- // keep the section's title with its first row
	}
	rows := m.paletteRows()
	if at < p.top {
		p.top = at
	}
	sel := at
	if lines[at].header != "" {
		sel++
	}
	if sel >= p.top+rows {
		p.top = sel - rows + 1
	}
	p.top = max(min(p.top, len(lines)-rows), 0)
}

// paletteBox draws the box.
func (m *Model) paletteBox() string {
	p := m.palette
	t := m.theme
	_, _, w, h := m.paletteRect()
	inner := max(w-4, 1)
	base := lipgloss.NewStyle().Background(t.Surface)
	text, muted := base.Foreground(t.Text), base.Foreground(t.Muted)
	accent, title := base.Foreground(t.Accent), base.Foreground(t.Accent).Bold(true)
	pad := func(s string, width int) string {
		return s + base.Render(strings.Repeat(" ", max(width-ansi.StringWidth(s), 0)))
	}
	wrap := func(s string) string { return base.Render(" ") + pad(s, inner) + base.Render(" ") }

	prompt := "❯"
	if p.colon {
		prompt = ":"
	}
	room := max(inner-ansi.StringWidth(prompt)-1, 1)
	_, shown := m.paletteQueryView(room)
	query := title.Render(prompt) + base.Render(" ") + text.Render(shown)
	if p.input.Normal() && m.set.Vim {
		if tag := muted.Render("normal"); ansi.StringWidth(query)+ansi.StringWidth(tag)+1 <= inner {
			query = pad(query, inner-ansi.StringWidth(tag)) + tag
		}
	}
	rows := []string{wrap(query)}

	res := m.paletteResults()
	lines := paletteLines(res)
	for i := p.top; i < len(lines) && len(rows) < h-2; i++ {
		l := lines[i]
		if l.header != "" {
			rows = append(rows, wrap(title.Render(l.header)))
			continue
		}
		it := res[l.item]
		leftStyle, rightStyle, gap := text, muted, base
		if l.item == p.sel {
			bg := lipgloss.NewStyle().Background(t.Selected)
			leftStyle, rightStyle, gap = bg.Foreground(t.Text).Bold(true), bg.Foreground(t.Muted), bg
			if it.section == sectionActions {
				rightStyle = bg.Foreground(t.Accent)
			}
		} else if it.section == sectionActions {
			rightStyle = accent
		}
		right := ansi.Truncate(it.right, inner/2, "…")
		left := ansi.Truncate(it.label, max(inner-ansi.StringWidth(right)-1, 1), "…")
		mid := max(inner-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
		row := leftStyle.Render(left) + gap.Render(strings.Repeat(" ", mid)) + rightStyle.Render(right)
		rows = append(rows, gap.Render(" ")+row+gap.Render(" "))
	}
	if len(res) == 0 && len(rows) < h-2 {
		rows = append(rows, wrap(muted.Render("No matches")))
	}
	for len(rows) < h-2 {
		rows = append(rows, wrap(""))
	}
	return lipgloss.NewStyle().Border(t.Edge).BorderForeground(t.Border).BorderBackground(t.Surface).Render(strings.Join(rows, "\n"))
}

// paletteQueryView is the part of the query that fits in room cells, and
// where the cursor is in it.
func (m *Model) paletteQueryView(room int) (cursor int, shown string) {
	in := m.palette.input
	runes := []rune(in.Value())
	before := ansi.StringWidth(string(runes[:min(in.Cursor(), len(runes))]))
	offset := max(before-(room-1), 0)
	shown = ansi.Truncate(ansi.TruncateLeft(string(runes), offset, ""), room, "")
	return before - offset, shown
}

// paletteCursor is where the terminal's cursor goes: in the query.
func (m *Model) paletteCursor() *tea.Cursor {
	x, y, w, _ := m.paletteRect()
	prompt := 1
	room := max(w-4-prompt-1, 1)
	cur, _ := m.paletteQueryView(room)
	return tea.NewCursor(min(x+2+prompt+1+cur, m.w-1), y+1)
}
