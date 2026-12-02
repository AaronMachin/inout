package term

import (
	"fmt"
	"io"
	"slices"

	"github.com/AaronMachin/inout/internal/kitty"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

// Modes the server tracks itself, by DECSET number.
var (
	mouseTracking = []int{1000, 1002, 1003}
	mouseModes    = []int{1000, 1002, 1003, 1006}
	altModes      = []int{1049, 1047, 47}
)

// modeState is what a program has asked of its terminal that x/vt either
// doesn't handle (the kitty keyboard flags) or that the server needs to know
// (mouse tracking and the alternate screen). It is guarded by Term.mu; the
// handlers run inside emu.Write, which is only called with Term.mu held.
type modeState struct {
	kitty kitty.Stack
	mouse map[int]bool
	alt   bool
}

// registerModeHandlers adds the kitty keyboard handlers and the DECSET
// trackers to emu. Handlers registered later run first, and returning false
// lets x/vt's own handler run after ours.
func registerModeHandlers(emu *vt.Emulator, s *modeState) {
	reply := emu.InputPipe()

	emu.RegisterCsiHandler(ansi.Command('>', 0, 'u'), func(p ansi.Params) bool {
		f, _, _ := p.Param(0, 0)
		s.kitty.Push(kitty.Flags(f))
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('<', 0, 'u'), func(p ansi.Params) bool {
		n, _, _ := p.Param(0, 1)
		s.kitty.Pop(n)
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('=', 0, 'u'), func(p ansi.Params) bool {
		f, _, _ := p.Param(0, 0)
		mode, _, _ := p.Param(1, 1)
		s.kitty.Set(kitty.Flags(f), mode)
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'u'), func(ansi.Params) bool {
		// The reader goroutine drains the pipe, so this write can't block for long.
		io.WriteString(reply, fmt.Sprintf("\x1b[?%du", s.kitty.Current()))
		return true
	})

	track := func(set bool) vt.CsiHandler {
		return func(p ansi.Params) bool {
			p.ForEach(-1, func(_, mode int, _ bool) {
				switch {
				case slices.Contains(mouseModes, mode):
					if set {
						s.mouse[mode] = true
					} else {
						delete(s.mouse, mode)
					}
				case slices.Contains(altModes, mode):
					s.alt = set
				}
			})
			return false
		}
	}
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'h'), track(true))
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'l'), track(false))
}

// restore puts saved modes back: the kitty stack directly, the alternate
// screen and mouse modes as the DECSET sequences the program sent, so x/vt's
// own state matches ours.
func (s *modeState) restore(emu *vt.Emulator, m store.Modes) {
	s.restoreKitty(m.Kitty)
	if m.AltScreen {
		emu.WriteString("\x1b[?1049h")
	}
	for _, mode := range m.Mouse {
		if slices.Contains(mouseModes, mode) {
			emu.WriteString(fmt.Sprintf("\x1b[?%dh", mode))
		}
	}
}

// restoreKitty replaces the kitty stack with a saved snapshot.
func (s *modeState) restoreKitty(saved []int) {
	flags := make([]kitty.Flags, len(saved))
	for i, f := range saved {
		flags[i] = kitty.Flags(f)
	}
	s.kitty.Restore(flags)
}

// snapshot is the modes to save with the tab's record.
func (s *modeState) snapshot() store.Modes {
	m := store.Modes{AltScreen: s.alt}
	for _, f := range s.kitty.Snapshot() {
		m.Kitty = append(m.Kitty, int(f))
	}
	for mode := range s.mouse {
		m.Mouse = append(m.Mouse, mode)
	}
	slices.Sort(m.Mouse)
	return m
}

// tracksMouse reports whether the program asked for mouse reports.
func (s *modeState) tracksMouse() bool {
	for _, mode := range mouseTracking {
		if s.mouse[mode] {
			return true
		}
	}
	return false
}
