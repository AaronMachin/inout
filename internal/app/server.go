package app

// This file is the window's side of the connection: listening, reconnecting,
// and what the server's messages do.

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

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

// reconnect tries to reach a server, starting one if need be, for reconnectFor.
// reconnectBackoff is the wait before the first reconnect, doubling after
// each failure up to reconnectBackoffMax.
const reconnectBackoff, reconnectBackoffMax = 50 * time.Millisecond, time.Second

func (m *Model) reconnect() tea.Cmd {
	connect, wait := m.connect, m.reconnectFor
	return func() tea.Msg {
		if connect == nil {
			return reconnectFailedMsg{context.Canceled}
		}
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		backoff := reconnectBackoff
		var lastErr error = context.DeadlineExceeded
		for {
			select {
			case <-ctx.Done():
				return reconnectFailedMsg{lastErr}
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, reconnectBackoffMax)
			srv, err := connect(ctx)
			if err == nil {
				return reconnectedMsg{srv}
			}
			log.Printf("app: reconnecting: %v", err)
			lastErr = err
		}
	}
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
		if msg.Focused != "" && msg.Focused != m.focused && m.isTab(msg.Focused) {
			// The server moved this window on from a tab that went. A float
			// it names is ignored: the window says which float it shows.
			m.focused = msg.Focused
			m.leaveCopy()
		}
		if msg.Tab == m.termID() {
			m.screenChanged()
		}
	case protocol.TypeHistory:
		m.historyReply(msg)
	case protocol.TypeError:
		log.Printf("app: the server says: %s", msg.Text)
		m.historyFailed(msg.ID)
		m.notice = msg.Text
		if strings.HasPrefix(msg.ID, "new-") && m.pendingNew > 0 {
			m.pendingNew--
		}
		if strings.HasPrefix(msg.ID, "float-") {
			m.floatRefused(msg.ID)
		}
	}
}

// applyTabs takes the server's tab list, floats apart. A tab this window
// asked for takes focus when it comes; when the focused tab has gone, the
// next one by order takes it, else the previous, else nothing. When the
// float that shows has gone, the float hides.
func (m *Model) applyTabs(list []protocol.TabInfo) {
	old, shownFloat := m.tabs, m.shownFloat()
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b protocol.TabInfo) int { return a.Order - b.Order })
	m.tabs, m.floats = nil, nil
	for _, t := range list {
		if t.FloatOf != "" {
			m.floats = append(m.floats, t)
		} else {
			m.tabs = append(m.tabs, t)
		}
	}
	has := func(tabs []protocol.TabInfo, id string) bool {
		return slices.ContainsFunc(tabs, func(t protocol.TabInfo) bool { return t.ID == id })
	}
	for id := range m.screens {
		if !has(m.tabs, id) && !has(m.floats, id) {
			delete(m.screens, id)
		}
	}
	m.floatsChanged(shownFloat)
	if m.floatShown && m.focused != "" && !m.isTab(m.focused) {
		// The tab under the float went: the float hides, and the next
		// tab gets none.
		m.hideFloat()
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
	m.askFloat()
	m.syncShow()
	m.sendHeld()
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
