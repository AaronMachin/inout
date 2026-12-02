// Package app is the InOut window: the tab bar, the focused tab's screen, the
// strip of keys and the key popup. It talks to the server over Server.
package app

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

// Server is the app's connection to the server (a *client.Conn).
type Server interface {
	Send(protocol.Message) error
	// Messages is closed when the connection ends.
	Messages() <-chan protocol.Message
}

// Options configure a Model.
type Options struct {
	Settings settings.Settings
	// Connect makes a new connection when the server goes away.
	Connect func(context.Context) (Server, error)
	// Home is the user's home folder, shown as ~ in the tab bar.
	Home string
	// Notice is shown in the strip until the first key (a broken settings file).
	Notice string
}

// reconnectFor is how long the app keeps trying to reach a server that went away.
const reconnectFor = 10 * time.Second

type mode int

const (
	modeTab     mode = iota // keys go to the focused tab
	modePrefix              // the prefix was pressed
	modeTabBar              // moving through the tab bar
	modeConfirm             // a y/n question
	modeRename              // typing a tab's new name
)

type linkState int

const (
	linkUp linkState = iota
	linkReconnecting
	linkUnreachable
)

// Model is the app window.
type Model struct {
	srv          Server
	gen          int // counts connections, so messages from an old one are ignored
	connect      func(context.Context) (Server, error)
	reconnectFor time.Duration
	link         linkState

	set    settings.Settings
	keymap keys.Keymap
	nav    *keys.Nav
	theme  theme.Theme
	home   string

	w, h    int
	tabs    []protocol.TabInfo // by order
	focused string
	screens map[string]*screen

	mode       mode
	prefixSeq  int  // which prefix press a popup timer belongs to
	popupShown bool // the key popup is up
	barSel     int  // the selected tab in tab bar mode
	barTop     int  // the first tab the bar shows
	confirm    *confirmation
	input      *Input // the rename field
	renaming   string // the tab being renamed
	back       mode   // where confirm and rename return to

	pendingNew int // new tabs asked for and not yet seen, which take focus when they come
	newSeq     int
	notice     string
}

type confirmation struct {
	prompt string
	yes    func() tea.Cmd
}

// Messages the model sends itself.
type (
	serverMsg struct {
		gen int
		msg protocol.Message
	}
	serverGoneMsg      struct{ gen int }
	reconnectedMsg     struct{ srv Server }
	reconnectFailedMsg struct{ err error }
	popupMsg           struct{ seq int }
)

// New makes the app window around a connected server.
func New(srv Server, o Options) *Model {
	return &Model{
		srv: srv, connect: o.Connect, reconnectFor: reconnectFor,
		set: o.Settings, keymap: keys.Resolve(o.Settings), nav: keys.NewNav(o.Settings.Vim),
		theme: theme.Default(), home: o.Home, notice: o.Notice,
		screens: map[string]*screen{},
	}
}

func (m *Model) Init() tea.Cmd { return m.listen() }

// listen waits for the server's next message.
func (m *Model) listen() tea.Cmd {
	ch, gen := m.srv.Messages(), m.gen
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return serverGoneMsg{gen}
		}
		return serverMsg{gen, msg}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.scrollBar()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.sendShow()
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.PasteMsg:
		switch {
		case m.link != linkUp:
		case m.mode == modeRename:
			m.input.Insert(msg.Content)
		case m.mode == modeTab && m.focused != "":
			m.send(protocol.Message{Type: protocol.TypePaste, Tab: m.focused, Text: msg.Content})
		}
	case serverMsg:
		if msg.gen != m.gen {
			return nil
		}
		m.fromServer(msg.msg)
		return m.listen()
	case serverGoneMsg:
		if msg.gen != m.gen {
			return nil
		}
		log.Printf("app: lost the server; reconnecting")
		m.link = linkReconnecting
		return m.reconnect()
	case reconnectedMsg:
		m.srv, m.link = msg.srv, linkUp
		m.gen++
		m.pendingNew = 0
		m.screens = map[string]*screen{}
		m.sendShow()
		return m.listen()
	case reconnectFailedMsg:
		log.Printf("app: couldn't reach the server: %v", msg.err)
		m.link = linkUnreachable
	case popupMsg:
		if m.mode == modePrefix && msg.seq == m.prefixSeq {
			m.popupShown = true
		}
	}
	return nil
}

// reconnect tries to reach a server, starting one if need be, for reconnectFor.
func (m *Model) reconnect() tea.Cmd {
	connect, wait := m.connect, m.reconnectFor
	return func() tea.Msg {
		if connect == nil {
			return reconnectFailedMsg{context.Canceled}
		}
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		for {
			srv, err := connect(ctx)
			if err == nil {
				return reconnectedMsg{srv}
			}
			log.Printf("app: reconnecting: %v", err)
			select {
			case <-ctx.Done():
				return reconnectFailedMsg{err}
			case <-time.After(250 * time.Millisecond):
			}
		}
	}
}

func (m *Model) send(msg protocol.Message) {
	if m.link != linkUp {
		return
	}
	if err := m.srv.Send(msg); err != nil {
		// The connection is going; Messages closing brings the reconnect.
		log.Printf("app: sending %s: %v", msg.Type, err)
	}
}

// tabArea is the focused tab's size in the window.
func (m *Model) tabArea() (w, h int) { return layout.TabArea(m.w, m.h) }

// barWidth is the tab bar's width with its border, or 0 when there's no room for it.
func (m *Model) barWidth() int {
	w, _ := m.tabArea()
	return max(m.w-w, 0)
}

// sendShow tells the server what the window shows: the focused tab at the
// tab area's size.
func (m *Model) sendShow() {
	if m.w == 0 || m.h == 0 {
		return
	}
	show := protocol.Message{Type: protocol.TypeShow, Focused: m.focused}
	if m.focused != "" {
		w, h := m.tabArea()
		show.Shown = []protocol.ShownTab{{Tab: m.focused, Cols: w, Rows: h}}
	}
	m.send(show)
}

func (m *Model) setFocus(id string) {
	if id == m.focused {
		return
	}
	m.focused = id
	m.sendShow()
}

func (m *Model) focusedIndex() int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
}

func (m *Model) fromServer(msg protocol.Message) {
	switch msg.Type {
	case protocol.TypeTabs:
		m.applyTabs(msg.Tabs)
	case protocol.TypeScreen:
		s := m.screens[msg.Tab]
		if s == nil {
			s = &screen{}
			m.screens[msg.Tab] = s
		}
		s.apply(msg)
		if msg.Focused != "" {
			// The server moved this window on from a tab that went.
			m.focused = msg.Focused
		}
	case protocol.TypeError:
		log.Printf("app: the server says: %s", msg.Text)
		m.notice = msg.Text
		if strings.HasPrefix(msg.ID, "new-") && m.pendingNew > 0 {
			m.pendingNew--
		}
	}
}

// applyTabs takes the server's tab list. A tab this window asked for takes
// focus when it comes; when the focused tab has gone, the next one by order
// takes it, else the previous, else nothing.
func (m *Model) applyTabs(list []protocol.TabInfo) {
	old := m.tabs
	m.tabs = slices.Clone(list)
	slices.SortStableFunc(m.tabs, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	has := func(tabs []protocol.TabInfo, id string) bool {
		return slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for id := range m.screens {
		if !has(m.tabs, id) {
			delete(m.screens, id)
		}
	}
	var added []string
	for _, t := range m.tabs {
		if !has(old, t.ID) {
			added = append(added, t.ID)
		}
	}
	m.barSel = max(min(m.barSel, len(m.tabs)-1), 0)
	if m.mode == modeRename && !has(m.tabs, m.renaming) {
		m.mode, m.input = m.back, nil
	}
	switch {
	case m.pendingNew > 0 && len(added) > 0:
		m.pendingNew--
		m.setFocus(added[len(added)-1])
	case m.focused != "" && has(m.tabs, m.focused):
	default:
		m.setFocus(m.neighbour(old))
	}
}

// neighbour is the tab to focus after the focused one went from old: the
// next by order that's still here, else the previous, else the first.
func (m *Model) neighbour(old []protocol.TabInfo) string {
	if len(m.tabs) == 0 {
		return ""
	}
	at := slices.IndexFunc(old, func(t protocol.TabInfo) bool { return t.ID == m.focused })
	if at < 0 {
		return m.tabs[0].ID
	}
	still := func(id string) bool {
		return slices.ContainsFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for _, t := range old[at+1:] {
		if still(t.ID) {
			return t.ID
		}
	}
	for i := at - 1; i >= 0; i-- {
		if still(old[i].ID) {
			return old[i].ID
		}
	}
	return m.tabs[0].ID
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.link != linkUp {
		if m.link == linkUnreachable && k == "q" {
			return tea.Quit
		}
		return nil
	}
	m.notice = ""
	switch m.mode {
	case modeConfirm:
		switch k {
		case "y":
			c := m.confirm
			m.mode, m.confirm = m.back, nil
			return c.yes()
		case "n", "esc":
			m.mode, m.confirm = m.back, nil
		}
		return nil
	case modeRename:
		switch m.input.Feed(k, msg.Text) {
		case Accepted:
			if name := strings.TrimSpace(m.input.Value()); name != "" {
				m.send(protocol.Message{Type: protocol.TypeRename, Tab: m.renaming, Name: name})
			}
			m.mode, m.input = m.back, nil
		case Cancelled:
			m.mode, m.input = m.back, nil
		}
		return nil
	case modePrefix:
		m.mode, m.popupShown = modeTab, false
		a, ok := m.keymap.AfterPrefix(k)
		if !ok {
			return nil
		}
		if a == keys.SendPrefix {
			m.sendKey(msg)
			return nil
		}
		return m.do(a)
	case modeTabBar:
		return m.tabBarKey(k)
	}
	if k == m.keymap.Prefix() {
		m.mode = modePrefix
		m.prefixSeq++
		if m.set.KeyPopup.DelayMs <= 0 {
			m.popupShown = true
			return nil
		}
		seq := m.prefixSeq
		return tea.Tick(time.Duration(m.set.KeyPopup.DelayMs)*time.Millisecond, func(time.Time) tea.Msg { return popupMsg{seq} })
	}
	if a, ok := m.keymap.Direct(k); ok {
		return m.do(a)
	}
	m.sendKey(msg)
	return nil
}

// sendKey sends a key to the focused tab's program.
func (m *Model) sendKey(msg tea.KeyPressMsg) {
	if m.focused == "" {
		return
	}
	pk := protocol.KeyFrom(uv.Key(msg))
	m.send(protocol.Message{Type: protocol.TypeKey, Tab: m.focused, Key: &pk})
}

// do runs an action on the focused tab.
func (m *Model) do(a keys.Action) tea.Cmd {
	at := m.focusedIndex()
	if n := a.TabNumber(); n > 0 {
		if n <= len(m.tabs) {
			m.setFocus(m.tabs[n-1].ID)
		}
		return nil
	}
	switch a {
	case keys.NewTab, keys.NewClaudeTab:
		kind := "shell"
		if a == keys.NewClaudeTab {
			kind = "claude"
		}
		m.newSeq++
		m.pendingNew++
		m.send(protocol.Message{Type: protocol.TypeNew, ID: "new-" + strconv.Itoa(m.newSeq), Kind: kind})
	case keys.NextTab, keys.PrevTab:
		if len(m.tabs) == 0 {
			return nil
		}
		step := 1
		if a == keys.PrevTab {
			step = -1
		}
		m.setFocus(m.tabs[(max(at, 0)+step+len(m.tabs))%len(m.tabs)].ID)
	case keys.MoveTabEarlier, keys.MoveTabLater:
		m.moveTab(at, a == keys.MoveTabLater)
	case keys.CloseTab:
		m.closeTab(at, modeTab)
	case keys.RenameTab:
		m.renameTab(at, modeTab)
	case keys.TabBar:
		m.mode, m.barSel = modeTabBar, max(at, 0)
		m.nav.Reset()
	case keys.Detach:
		return tea.Quit
	case keys.QuitAll:
		m.ask("Close every tab and stop InOut? y/n", modeTab, func() tea.Cmd {
			m.send(protocol.Message{Type: protocol.TypeShutdown})
			return tea.Quit
		})
	case keys.CopyMode, keys.Palette, keys.Rail, keys.Zoom:
		// Built by later tasks.
	}
	return nil
}

func (m *Model) moveTab(at int, later bool) {
	to := at - 1
	if later {
		to = at + 1
	}
	if at < 0 || to < 0 || to >= len(m.tabs) {
		return
	}
	m.send(protocol.Message{Type: protocol.TypeMove, Tab: m.tabs[at].ID, To: to})
}

// closeTab closes tab at, asking first when something runs in it.
func (m *Model) closeTab(at int, back mode) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	tab := m.tabs[at]
	close := func() tea.Cmd {
		m.send(protocol.Message{Type: protocol.TypeClose, Tab: tab.ID})
		return nil
	}
	if !tab.Running {
		close()
		return
	}
	m.ask("Close "+tab.Name+"? y/n", back, close)
}

func (m *Model) renameTab(at int, back mode) {
	if at < 0 || at >= len(m.tabs) {
		return
	}
	m.mode, m.back = modeRename, back
	m.renaming = m.tabs[at].ID
	m.input = NewInput(m.tabs[at].Name, m.set.Vim)
}

func (m *Model) ask(prompt string, back mode, yes func() tea.Cmd) {
	m.mode, m.back = modeConfirm, back
	m.confirm = &confirmation{prompt: prompt, yes: yes}
}

// tabBarKey handles a key in tab bar mode.
func (m *Model) tabBarKey(k string) tea.Cmd {
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		m.mode = modeTab
		return m.do(keys.GoToTab(int(k[0] - '0')))
	}
	if a, ok := m.keymap.Direct(k); ok && a == keys.TabBar {
		m.mode = modeTab
		return nil
	}
	switch k {
	case "x":
		m.closeTab(m.barSel, modeTabBar)
		return nil
	case "r":
		m.renameTab(m.barSel, modeTabBar)
		return nil
	case "K":
		m.moveTab(m.barSel, false)
		return nil
	case "J":
		m.moveTab(m.barSel, true)
		return nil
	}
	move, count, ok := m.nav.Feed(k)
	if !ok {
		return nil
	}
	last := len(m.tabs) - 1
	page := max(m.barRows(m.h-1)/4, 1)
	switch move {
	case keys.Up:
		m.barSel -= count
	case keys.Down:
		m.barSel += count
	case keys.HalfPageUp:
		m.barSel -= page * count
	case keys.HalfPageDown:
		m.barSel += page * count
	case keys.Top:
		m.barSel = 0
	case keys.Bottom:
		m.barSel = last
	case keys.Accept:
		m.mode = modeTab
		if m.barSel <= last {
			m.setFocus(m.tabs[m.barSel].ID)
		}
	case keys.Cancel:
		m.mode = modeTab
	}
	m.barSel = max(min(m.barSel, last), 0)
	return nil
}

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	if m.w <= 0 || m.h <= 0 {
		return v
	}
	barW := m.barWidth()
	tabW, tabH := m.tabArea()
	// Layers are drawn lowest Z first.
	var layers []*lipgloss.Layer
	if barW > 0 {
		layers = append(layers, lipgloss.NewLayer(m.tabBar(barW, tabH)))
	}
	s := m.screens[m.focused]
	switch {
	case m.focused == "" && len(m.tabs) == 0:
		empty := "No tabs. Ctrl+t for a new tab, or " + m.keymap.Prefix() + " c for Claude."
		layers = append(layers, lipgloss.NewLayer(lipgloss.NewStyle().Foreground(m.theme.Muted).Width(tabW).Render(empty)).X(barW))
	case s != nil:
		layers = append(layers, lipgloss.NewLayer(s.render(tabH)).X(barW))
	}
	layers = append(layers, lipgloss.NewLayer(fit(m.strip(), m.w)).Y(m.h-1).Z(1))
	if m.mode == modePrefix && m.popupShown {
		x, y, _, _ := m.popupRect()
		layers = append(layers, lipgloss.NewLayer(m.popup()).X(x).Y(y).Z(2))
	}
	canvas := lipgloss.NewCanvas(m.w, m.h)
	canvas.Compose(lipgloss.NewCompositor(layers...))
	v.Content = canvas.Render()
	v.Cursor = m.cursor(barW, tabW, tabH)
	return v
}

// cursor is where the terminal's cursor goes: in the rename field, or where
// the focused tab's program has it.
func (m *Model) cursor(barW, tabW, tabH int) *tea.Cursor {
	if m.link != linkUp {
		return nil
	}
	if m.mode == modeRename {
		return tea.NewCursor(min(renamePrefixWidth+m.input.Cursor(), m.w-1), m.h-1)
	}
	if m.mode == modeConfirm || m.mode == modeTabBar {
		return nil
	}
	s := m.screens[m.focused]
	if s == nil || s.cursor.Hidden || s.cursor.X >= tabW || s.cursor.Y >= tabH {
		return nil
	}
	return tea.NewCursor(barW+s.cursor.X, s.cursor.Y)
}
