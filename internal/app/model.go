// Package app is the InOut window: the tab bar, the focused tab's screen, the
// strip of keys and the key popup. It talks to the server over Server.
package app

import (
	"context"
	"log"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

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
	// Clipboard writes copied text to the clipboard; pbcopy when nil.
	Clipboard func(string) error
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
	modeCopy                // copy mode: moving through the frozen view, selecting
	modePalette             // the command palette is open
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

	scroll      scrollback // how far the focused tab is scrolled back
	copy        *copyMode  // copy mode, while it's on
	gutter      int        // the line number gutter's width
	sentShrink  int        // the columns the last show took off the tab for the gutter
	clipboard   func(string) error
	reqSeq      int      // numbers history requests
	pendingCopy *copyJob // a copy waiting for history rows
	find        *findJob // a search waiting for history rows

	palette *palette // the command palette, while it's open

	railChosen bool // the user chose the rail (for this window's life)
	zoomed     bool // only the tab and the strip show
	sentCols   int  // the size the last show gave the tab, so a resize is only sent when it changes
	sentRows   int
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
	clipboard := o.Clipboard
	if clipboard == nil {
		clipboard = pbcopy
	}
	return &Model{
		srv: srv, connect: o.Connect, reconnectFor: reconnectFor,
		set: o.Settings, keymap: keys.Resolve(o.Settings), nav: keys.NewNav(o.Settings.Vim),
		theme: theme.Default(), home: o.Home, notice: o.Notice,
		screens: map[string]*screen{}, scroll: newScrollback(""), clipboard: clipboard,
	}
}

func (m *Model) Init() tea.Cmd { return m.listen() }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.scrollBar()
	m.scrollPalette()
	m.syncGutter()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		// The program redraws at the new size, so a frozen or scrolled view is out of date.
		m.leaveCopy()
		m.sendShow()
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.MouseWheelMsg:
		m.wheel(msg)
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		m.mouse(msg.(tea.MouseMsg))
	case tea.PasteMsg:
		switch {
		case m.link != linkUp:
		case m.mode == modeRename:
			m.input.Insert(msg.Content)
		case m.mode == modePalette:
			m.palette.input.Insert(msg.Content)
			m.palette.sel = m.paletteBest(m.paletteResults())
		case m.mode == modeCopy:
			if m.copy.search != nil {
				m.copy.search.Insert(msg.Content)
			}
		case m.mode == modeTabBar || m.mode == modeConfirm:
			// Nowhere to put it: drop it and go back to the tab.
			m.mode, m.confirm = modeTab, nil
		default: // the tab, or the prefix pending, which the paste cancels
			m.mode, m.popupShown = modeTab, false
			m.toLive()
			if m.focused != "" {
				m.send(protocol.Message{Type: protocol.TypePaste, Tab: m.focused, Text: msg.Content})
			}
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
		m.leaveCopy()
		m.pendingCopy = nil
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
func (m *Model) tabArea() (w, h int) { return layout.TabAreaFor(m.w, m.h, m.barWidth()) }

// barWidth is the tab bar's width with its border: a rail when the user chose
// one or the window is narrow, nothing when zoomed or when there's no room.
func (m *Model) barWidth() int { return layout.BarCols(m.w, m.railChosen, m.zoomed) }

// railShown reports whether the bar is a rail.
func (m *Model) railShown() bool { return m.barWidth() == layout.RailCols }

// resizeTab sends the tab its new size after rail or zoom changed the tab
// area, when the size is not the one it already has.
func (m *Model) resizeTab() {
	if m.w == 0 || m.h == 0 {
		return
	}
	w, h := m.tabArea()
	if w-m.shrink() == m.sentCols && h == m.sentRows {
		return
	}
	// The program redraws at the new size, so a frozen or scrolled view is out of date.
	m.leaveCopy()
	m.sendShow()
}

// sendShow tells the server what the window shows: the focused tab at the
// tab area's size, less the gutter with lineNumbers "always".
func (m *Model) sendShow() {
	if m.w == 0 || m.h == 0 {
		return
	}
	show := protocol.Message{Type: protocol.TypeShow, Focused: m.focused}
	m.sentShrink = m.shrink()
	m.sentCols, m.sentRows = 0, 0
	if m.focused != "" {
		w, h := m.tabArea()
		m.sentCols, m.sentRows = w-m.sentShrink, h
		show.Shown = []protocol.ShownTab{{Tab: m.focused, Cols: m.sentCols, Rows: m.sentRows}}
	}
	m.send(show)
}

func (m *Model) setFocus(id string) {
	if id == m.focused {
		return
	}
	m.focused = id
	m.leaveCopy()
	m.sendShow()
}

func (m *Model) focusedIndex() int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
}
