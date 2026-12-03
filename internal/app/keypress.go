package app

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.link != linkUp {
		if m.link == linkUnreachable && k == "q" {
			return tea.Quit
		}
		return nil
	}
	m.notice = ""
	if m.scrolledBack() && !m.keepsScroll(k) {
		// Any key returns to the live screen, and still does what it does
		// there, except copy mode's keys: copy mode starts where you are.
		m.toLive()
	}
	switch m.mode {
	case modeHelp:
		return m.helpKey(msg)
	case modePalette:
		return m.paletteKey(msg)
	case modeCopy:
		return m.copyKey(msg)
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
		if a == keys.SendToTab {
			m.sendKey(msg)
			return nil
		}
		if a == keys.Palette {
			return m.openPalette(k == ":")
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

// keepsScroll reports whether k, pressed while scrolled back, leaves the
// view where it is: the copy-mode key, the prefix, and the copy-mode key
// after the prefix.
func (m *Model) keepsScroll(k string) bool {
	switch m.mode {
	case modeTab:
		a, ok := m.keymap.Direct(k)
		return k == m.keymap.Prefix() || ok && a == keys.CopyMode
	case modePalette:
		return true // the palette's keys leave the tab under it where it is
	case modePrefix:
		a, ok := m.keymap.AfterPrefix(k)
		return ok && a == keys.CopyMode
	}
	return false
}

// sendKey sends a key to the focused terminal's program.
func (m *Model) sendKey(msg tea.KeyPressMsg) {
	pk := protocol.KeyFrom(uv.Key(msg))
	m.toTerm(protocol.Message{Type: protocol.TypeKey, Key: &pk})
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
		if m.shownFloat() != "" {
			m.closeFloat()
			return nil
		}
		m.closeTab(at, modeTab)
	case keys.RenameTab:
		m.renameTab(at, modeTab)
	case keys.TabBar:
		if m.zoomed {
			m.zoomed = false // there's no bar to move through while zoomed
			m.syncShow()
		}
		m.mode, m.barSel = modeTabBar, max(at, 0)
		m.nav.Reset()
	case keys.Detach:
		return tea.Quit
	case keys.QuitAll:
		m.ask("Close every tab and stop InOut? y/n", modeTab, func() tea.Cmd {
			m.send(protocol.Message{Type: protocol.TypeShutdown})
			return tea.Quit
		})
	case keys.CopyMode:
		m.startCopy()
	case keys.Palette:
		return m.openPalette(false)
	case keys.Rail:
		m.railChosen = !m.railChosen
		m.syncShow()
	case keys.Zoom:
		m.zoomed = !m.zoomed
		m.syncShow()
	case keys.Float:
		m.toggleFloat()
	case keys.Help:
		m.openHelp()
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
	page := max(m.barRows()/4, 1)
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
