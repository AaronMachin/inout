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
	modeHelp                // the help page shows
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
	tabs    []protocol.TabInfo // by order, floats left out
	focused string             // the tab: the float, when it shows, sits over it
	screens map[string]*screen

	floats     []protocol.TabInfo // the floating terminals, by order
	floatShown bool               // the focused tab's float shows over it
	floatAsked string             // the tab whose float was asked for and hasn't come yet
	floatAskID string             // the id of that new message
	floatSeq   int
	floatHeld  []protocol.Message // keys and pastes typed while the float is being made
	heldBytes  int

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

	palette *palette  // the command palette, while it's open
	help    *helpPage // the help page, while it shows

	railChosen  bool                // the user chose the rail (for this window's life)
	zoomed      bool                // only the tab and the strip show
	sentShown   []protocol.ShownTab // what the last show said, so it is only sent again when it changes
	sentFocused string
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
		if m.floatShown && !m.floatFits() {
			m.hideFloat()
			m.notice = floatTooSmall
		}
		// The program redraws at the new size, so a frozen or scrolled view is out of date.
		m.leaveCopy()
		m.sendShow()
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.MouseWheelMsg:
		if m.mode == modeHelp {
			m.helpWheel(msg.Button == tea.MouseWheelUp)
			return nil
		}
		m.wheel(msg)
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
		if m.mode == modeHelp {
			return nil
		}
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
		case m.mode == modeHelp:
			if m.help.search != nil {
				m.help.search.Insert(msg.Content)
			}
		case m.mode == modeTabBar || m.mode == modeConfirm:
			// Nowhere to put it: drop it and go back to the tab.
			m.mode, m.confirm = modeTab, nil
		default: // the tab, or the prefix pending, which the paste cancels
			m.mode, m.popupShown = modeTab, false
			m.toLive()
			m.toTerm(protocol.Message{Type: protocol.TypePaste, Text: msg.Content})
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
		m.pendingNew, m.floatAsked = 0, ""
		m.dropHeld()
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

// tabArea is the focused tab's size in the window: inside the frame, when it shows.
func (m *Model) tabArea() (w, h int) { return layout.TabAreaFor(m.w, m.h, m.barWidth()) }

// framed reports whether the tab has its frame (not in a tiny window).
func (m *Model) framed() bool { return layout.Framed(m.w, m.h, m.barWidth()) }

// tabOrigin is where the tab's top left cell is in the window: beside the
// bar, and inside the frame when it shows.
func (m *Model) tabOrigin() (x, y int) {
	if m.framed() {
		return m.barWidth() + 1, 1
	}
	return m.barWidth(), 0
}

// bodyRows is the rows above the strip: the bar's height, and the frame's.
func (m *Model) bodyRows() int { return layout.BodyRows(m.h) }

// barWidth is the tab bar's width with its border: a rail when the user chose
// one or the window is narrow, nothing when zoomed or when there's no room.
func (m *Model) barWidth() int { return layout.BarCols(m.w, m.railChosen, m.zoomed) }

// railShown reports whether the bar is a rail.
func (m *Model) railShown() bool { return m.barWidth() == layout.RailCols }

// syncShow tells the server what the window shows when it is not what the
// last show said: after rail or zoom changed the tab area, or the float
// came or went.
func (m *Model) syncShow() {
	if m.w == 0 || m.h == 0 {
		return
	}
	shown, focused := m.shown()
	if slices.Equal(shown, m.sentShown) && focused == m.sentFocused {
		return
	}
	// The program redraws at the new size, so a frozen or scrolled view is out of date.
	m.leaveCopy()
	m.sendShow()
}

// sendShow tells the server what the window shows.
func (m *Model) sendShow() {
	if m.w == 0 || m.h == 0 {
		return
	}
	m.sentShrink = m.shrink()
	m.sentShown, m.sentFocused = m.shown()
	m.send(protocol.Message{Type: protocol.TypeShow, Shown: m.sentShown, Focused: m.sentFocused})
}

// shown is what the window shows and which has focus: the focused tab at
// the tab area's size, and while it shows, its float at the size inside the
// box, with focus. Each is less the gutter with lineNumbers "always".
func (m *Model) shown() ([]protocol.ShownTab, string) {
	if m.focused == "" {
		return nil, ""
	}
	w, h := m.tabArea()
	shown := []protocol.ShownTab{{Tab: m.focused, Cols: w - m.shrinkFor(w, h), Rows: h}}
	f := m.shownFloat()
	if f == "" {
		return shown, m.focused
	}
	w, h = m.floatInner()
	return append(shown, protocol.ShownTab{Tab: f, Cols: w - m.shrinkFor(w, h), Rows: h}), f
}

func (m *Model) setFocus(id string) {
	if id == m.focused {
		return
	}
	m.focused = id
	m.leaveCopy()
	m.dropHeld() // typed for another tab's float
	m.askFloat()
	m.sendShow()
}

func (m *Model) focusedIndex() int {
	return slices.IndexFunc(m.tabs, func(t protocol.TabInfo) bool { return t.ID == m.focused })
}
