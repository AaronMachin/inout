package app

// This file is the help page: every key as the keymap has it (so rebinds
// show), then the README's sections on using InOut. It covers the screen
// above the strip, scrolls like a list and searches with /.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout"
	"github.com/AaronMachin/inout/internal/keys"
)

// helpSkips is the README sections the help page leaves out: building and
// installing, the key tables (the page lists the live keys instead) and
// the roadmap pointer.
var helpSkips = map[string]bool{"Install": true, "Keys": true, "What's coming": true}

type helpPage struct {
	lines  []string // styled, wrapped to width
	plain  []string // the same lines without styling, for search
	width  int      // the width lines were wrapped to
	top    int      // the first line shown
	hit    int      // the line the last search found, or -1
	search *Input   // the search being typed
	query  string   // the last search
	nav    *keys.Nav
}

func (m *Model) openHelp() {
	m.mode = modeHelp
	m.help = &helpPage{hit: -1, nav: keys.NewNav(m.set.Vim)}
}

func (m *Model) closeHelp() {
	m.mode, m.help = modeTab, nil
}

// helpInner is the width and height inside the help page's border and padding.
func (m *Model) helpInner() (w, h int) { return max(m.w-4, 1), max(m.h-3, 1) }

// helpLines builds the page's lines for the current width, once per width.
func (m *Model) helpLines() *helpPage {
	p := m.help
	w, _ := m.helpInner()
	if p.width == w && p.lines != nil {
		return p
	}
	p.width = w
	t := m.theme
	heading := lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	title := lipgloss.NewStyle().Foreground(t.Muted)
	keyStyle := lipgloss.NewStyle().Foreground(t.Accent)
	text := lipgloss.NewStyle().Foreground(t.Text)

	var out []string
	add := func(s string) {
		if s == "" {
			out = append(out, "")
			return
		}
		out = append(out, strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n")...)
	}
	table := func(items []keys.PopupItem) {
		kw := 0
		for _, it := range items {
			kw = max(kw, ansi.StringWidth(it.Key))
		}
		for _, it := range items {
			add(keyStyle.Render(it.Key) + strings.Repeat(" ", kw-ansi.StringWidth(it.Key)+2) + text.Render(it.Label))
		}
	}

	add(heading.Render("Keys"))
	add("")
	add(title.Render("ON THEIR OWN"))
	table(m.keymap.DirectKeys())
	for _, g := range m.keymap.Popup() {
		add("")
		add(title.Render("AFTER " + strings.ToUpper(m.keymap.Prefix()) + " · " + strings.ToUpper(g.Title)))
		table(g.Items)
	}
	for _, l := range readmeLines(inout.Readme, heading, keyStyle, text) {
		add(l)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	p.lines, p.plain = out, make([]string, len(out))
	for i, l := range out {
		p.plain[i] = ansi.Strip(l)
	}
	p.top = min(p.top, m.helpLastTop())
	return p
}

// readmeLines turns the README's markdown into styled lines, one per
// paragraph, heading or table row: headings in the heading style, `code`
// in the key style, tables as aligned columns. The title, its intro and
// the sections in helpSkips are left out.
func readmeLines(md string, heading, code, text lipgloss.Style) []string {
	inline := func(s string) string {
		parts := strings.Split(s, "`")
		var b strings.Builder
		for i, part := range parts {
			if i%2 == 1 {
				b.WriteString(code.Render(part))
			} else {
				b.WriteString(text.Render(part))
			}
		}
		return b.String()
	}
	var out, para []string
	var rows [][]string
	flushPara := func() {
		if len(para) > 0 {
			out = append(out, inline(strings.Join(para, " ")))
			para = nil
		}
	}
	flushTable := func() {
		if len(rows) == 0 {
			return
		}
		widths := make([]int, len(rows[0]))
		for _, r := range rows {
			for i, c := range r {
				if i < len(widths) {
					widths[i] = max(widths[i], len(strings.ReplaceAll(c, "`", "")))
				}
			}
		}
		for _, r := range rows {
			var b strings.Builder
			for i, c := range r {
				cell := inline(c)
				b.WriteString(cell)
				if i < len(r)-1 && i < len(widths) {
					b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(cell)+2))
				}
			}
			out = append(out, b.String())
		}
		rows = nil
	}
	skip := true // until the first section heading: the title and intro
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(trimmed, "## "); ok {
			flushPara()
			flushTable()
			skip = helpSkips[name]
			if !skip {
				if len(out) > 0 && out[len(out)-1] != "" {
					out = append(out, "")
				}
				out = append(out, heading.Render(name), "")
			}
			continue
		}
		if skip {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "|"):
			flushPara()
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if strings.Trim(strings.Join(cells, ""), "-: ") == "" {
				continue // the row under the header
			}
			rows = append(rows, cells)
		case trimmed == "":
			flushPara()
			flushTable()
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
		case strings.HasPrefix(trimmed, "- "):
			flushPara()
			flushTable()
			para = append(para, "• "+strings.TrimPrefix(trimmed, "- "))
			flushPara()
		default:
			flushTable()
			para = append(para, trimmed)
		}
	}
	flushPara()
	flushTable()
	return out
}

func (m *Model) helpLastTop() int {
	_, h := m.helpInner()
	return max(len(m.help.lines)-h, 0)
}

// helpKey handles a key on the help page.
func (m *Model) helpKey(msg tea.KeyPressMsg) tea.Cmd {
	p, k := m.helpLines(), msg.String()
	if p.search != nil {
		switch p.search.Feed(k, msg.Text) {
		case Accepted:
			if q := p.search.Value(); q != "" {
				p.query = q
				m.helpFind(true)
			}
			p.search = nil
		case Cancelled:
			p.search = nil
		}
		return nil
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.Help {
		m.closeHelp()
		return nil
	}
	switch k {
	case "q", "?":
		m.closeHelp()
		return nil
	case "/":
		p.search = NewInput("", m.set.Vim)
		return nil
	case "n", "N":
		if p.query != "" {
			m.helpFind(k == "n")
		}
		return nil
	}
	move, count, ok := p.nav.Feed(k)
	if !ok {
		return nil
	}
	_, h := m.helpInner()
	switch move {
	case keys.Up:
		p.top -= count
	case keys.Down:
		p.top += count
	case keys.HalfPageUp:
		p.top -= h / 2 * count
	case keys.HalfPageDown:
		p.top += h / 2 * count
	case keys.Top:
		p.top = 0
	case keys.Bottom:
		p.top = m.helpLastTop()
	case keys.Cancel:
		m.closeHelp()
		return nil
	}
	p.top = max(min(p.top, m.helpLastTop()), 0)
	return nil
}

// helpWheel scrolls the help page three lines a notch.
func (m *Model) helpWheel(up bool) {
	p := m.helpLines()
	if up {
		p.top -= 3
	} else {
		p.top += 3
	}
	p.top = max(min(p.top, m.helpLastTop()), 0)
}

// helpFind moves to the next line (or the one before, going back) that
// holds the query, ignoring case, wrapping round the page.
func (m *Model) helpFind(forward bool) {
	p := m.help
	q := strings.ToLower(p.query)
	from := p.hit
	if from < 0 {
		from = p.top - 1
		if !forward {
			from = p.top
		}
	}
	n := len(p.plain)
	for i := 1; i <= n; i++ {
		at := (from + i) % n
		if !forward {
			at = ((from-i)%n + n) % n
		}
		if strings.Contains(strings.ToLower(p.plain[at]), q) {
			p.hit = at
			p.top = max(min(at-2, m.helpLastTop()), 0)
			return
		}
	}
	m.notice = "Not found: " + p.query
}

// helpBox is the page with its border, the size of the screen above the strip.
func (m *Model) helpBox() string {
	p := m.helpLines()
	w, h := m.helpInner()
	marker := lipgloss.NewStyle().Foreground(m.theme.Accent).Render("›")
	rows := make([]string, h)
	for i := range rows {
		at := p.top + i
		line, mark := "", " "
		if at < len(p.lines) {
			line = p.lines[at]
			if at == p.hit {
				mark = marker
			}
		}
		rows[i] = mark + fit(line, w) + " "
	}
	return lipgloss.NewStyle().Border(m.theme.Edge).BorderForeground(m.theme.Accent).Render(strings.Join(rows, "\n"))
}

// helpStrip is the strip while the help page shows.
func (m *Model) helpStrip(mode, muted lipgloss.Style, hints func([][2]string) string) string {
	p := m.helpLines()
	if p.search != nil {
		return "/" + p.search.Value()
	}
	move := "↑/↓"
	if m.set.Vim {
		move = "j/k"
	}
	_, h := m.helpInner()
	where := muted.Render(strconv.Itoa(min(p.top+h, len(p.lines))) + "/" + strconv.Itoa(len(p.lines)))
	return mode.Render("Help") + "  " + hints([][2]string{
		{move, "scroll"}, {"ctrl+d/u", "half page"}, {"/", "search"}, {"n/N", "next/previous"}, {"esc", "close"},
	}) + "  " + where
}
