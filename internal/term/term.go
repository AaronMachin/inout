// Package term keeps one tab's terminal on the server: an emulator rebuilt
// from what the tab's holder replays, kept up to date with its live output,
// and the way keys, pastes and the mouse wheel reach the program.
package term

import (
	"encoding/json"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/kitty"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
)

// infoTimeout is how long Info waits for the holder to answer.
const infoTimeout = time.Second

// infoMaxAge is how long an answer from the holder is reused: a little under
// the server's 2 s refresh, so each refresh gets a fresh answer.
const infoMaxAge = 1800 * time.Millisecond

// infoGiveUp is how long a request goes unanswered before Info asks again.
// Until then a slow holder isn't sent more requests to fall behind on.
const infoGiveUp = 10 * time.Second

// wheelLines is how many arrow keys one wheel notch sends on the alternate screen.
const wheelLines = 3

// Plain is one row of text without styles.
type Plain struct {
	Text    string
	Wrapped bool // the row continues on the next one
}

// Term is one tab's terminal on the server.
type Term struct {
	mu    sync.Mutex // guards emu and modes
	emu   *vt.Emulator
	modes modeState

	conn *holder.Conn

	changed   chan struct{}
	exited    chan int
	detached  chan struct{}
	detaching atomic.Bool   // Detach was called, so the connection ending isn't the holder dying
	done      chan struct{} // closed when readFrames returns

	infoMu    sync.Mutex
	info      holderInfo
	infoTime  time.Time     // when the newest answer came, zero before the first
	infoAsked time.Time     // when the last request went, zero before the first
	infoAge   time.Time     // what the newest answer is aged from (see keepInfo)
	infoNew   chan struct{} // closed, and replaced, when an answer comes
}

type holderInfo struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// Attach builds the tab's terminal from what the holder on c sends: the
// replay, then live output. Bytes the emulator sends back to the program
// (key presses, query replies) go to the holder as Input.
//
// When the holder's ring has not wrapped, the replay is the program's whole
// output and sets every mode itself, so m is not used. When it has wrapped
// (or the holder doesn't say), the replay may have lost the sequences that
// set them: the alternate screen and mouse modes from m go in before the
// replay, and the kitty stack is overwritten with m's snapshot after it,
// so a push that is still in the replay isn't stacked on top of the saved one.
//
// The screen is built at the pty's size when the holder says what it is, and
// at cols by rows otherwise: the replay was drawn for the pty's size, and a
// window that then shows the tab at that size sends the program no resize,
// so it never redraws.
func Attach(c *holder.Conn, cols, rows, scrollback int, m store.Modes) *Term {
	if h := c.Hello(); h.Cols > 0 && h.Rows > 0 {
		cols, rows = h.Cols, h.Rows
	}
	wrapped := c.Hello().Wrapped == nil || *c.Hello().Wrapped
	var kittyAfterReplay []int
	if wrapped {
		kittyAfterReplay = m.Kitty
		if kittyAfterReplay == nil {
			kittyAfterReplay = []int{}
		}
		m.Kitty = nil
	} else {
		m = store.Modes{}
	}
	t := newTerm(cols, rows, scrollback, m, func(p []byte) { c.Send(holder.Input, p) })
	t.conn = c
	go t.readFrames(kittyAfterReplay)
	return t
}

// newTerm makes a Term whose program input goes to send, with no holder.
func newTerm(cols, rows, scrollback int, m store.Modes, send func([]byte)) *Term {
	t := &Term{
		emu:      vt.NewEmulator(cols, rows),
		modes:    modeState{mouse: map[int]bool{}},
		changed:  make(chan struct{}, 1),
		exited:   make(chan int, 1),
		detached: make(chan struct{}),
		done:     make(chan struct{}),
		infoNew:  make(chan struct{}),
	}
	if scrollback > 0 {
		t.emu.SetScrollbackSize(scrollback)
	}
	go t.pumpInput(send)
	registerModeHandlers(t.emu, &t.modes)
	t.mu.Lock()
	t.modes.restore(t.emu, m)
	t.mu.Unlock()
	return t
}

// pumpInput forwards what the emulator writes to its input pipe. It runs
// without the lock, so handlers that reply while emu.Write holds it can't
// deadlock.
func (t *Term) pumpInput(send func([]byte)) {
	buf := make([]byte, 32<<10)
	for {
		n, err := t.emu.Read(buf)
		if n > 0 {
			send(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}

// readFrames applies what the holder sends. kittyAfterReplay, when not nil,
// replaces the kitty stack once the replay (the first Output) is applied.
func (t *Term) readFrames(kittyAfterReplay []int) {
	defer close(t.done)
	gotExit := false
	replayed := false
	for f := range t.conn.Frames() {
		switch f.Type {
		case holder.Output:
			if replayed || kittyAfterReplay == nil {
				t.output(f.Payload)
			} else {
				t.apply(f.Payload, func() { t.modes.restoreKitty(kittyAfterReplay) })
			}
			replayed = true
		case holder.Info:
			t.keepInfo(f.Payload)
		case holder.Exit:
			var e struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(f.Payload, &e); err != nil {
				log.Printf("term: holder sent an exit code that isn't JSON (%v); reporting -1", err)
				e.Code = -1
			}
			gotExit = true
			select {
			case t.exited <- e.Code:
			default: // a second Exit; the first one stands
			}
		}
	}
	if !gotExit && !t.detaching.Load() {
		close(t.detached)
	}
	t.closeEmulator()
}

// output applies program output, then signals Changed. The first output is
// the holder's replay, whose ring may have cut a character in two at its
// start; x/vt's parser drops the leftover continuation bytes rather than
// drawing them, so the rest of the row stays where it was.
func (t *Term) output(p []byte) { t.apply(p, nil) }

// apply is output, with then (if not nil) run under the same lock straight
// after the output is written.
func (t *Term) apply(p []byte, then func()) {
	t.mu.Lock()
	t.emu.Write(p)
	if then != nil {
		then()
	}
	t.mu.Unlock()
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

func (t *Term) closeEmulator() {
	t.emu.Close()
}

// Changed is signalled after output is applied. It has one slot, so a
// reader that falls behind sees one signal for many updates.
func (t *Term) Changed() <-chan struct{} { return t.changed }

// Exited delivers the program's exit code once the holder reports it.
func (t *Term) Exited() <-chan int { return t.exited }

// Detached is closed when the holder connection drops without an exit code
// and without Detach being called, which means the holder died.
func (t *Term) Detached() <-chan struct{} { return t.detached }

// SendKey sends k to the program, kitty-encoded when the program asked for
// that and the encoder handles the key, otherwise the legacy way.
func (t *Term) SendKey(k uv.Key) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sendKey(k)
}

func (t *Term) sendKey(k uv.Key) {
	if seq, ok := kitty.Encode(k, t.modes.kitty.Current()); ok {
		t.emu.SendText(seq)
		return
	}
	t.emu.SendKey(uv.KeyPressEvent(k))
}

// Paste sends text as a paste, bracketed if the program asked for that.
func (t *Term) Paste(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.Paste(text)
}

// Resize resizes the emulator and the program's pty.
func (t *Term) Resize(cols, rows int) {
	t.mu.Lock()
	t.emu.Resize(cols, rows)
	t.mu.Unlock()
	if t.conn != nil {
		p, _ := json.Marshal(struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}{cols, rows})
		t.conn.Send(holder.Resize, p)
	}
}

// Wheel passes one wheel notch at cell (x, y) to the program: as a mouse
// report if it tracks the mouse, as arrow keys if it is on the alternate
// screen, and not at all otherwise (the app scrolls its own view).
func (t *Term) Wheel(up bool, x, y int, mod uv.KeyMod) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.modes.tracksMouse():
		button := uv.MouseWheelDown
		if up {
			button = uv.MouseWheelUp
		}
		t.emu.SendMouse(uv.MouseWheelEvent{X: x, Y: y, Button: button, Mod: mod})
	case t.modes.alt:
		code := uv.KeyDown
		if up {
			code = uv.KeyUp
		}
		for range wheelLines {
			t.sendKey(uv.Key{Code: code})
		}
	}
}

// WantsWheel reports whether Wheel would send the program anything.
func (t *Term) WantsWheel() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.modes.tracksMouse() || t.modes.alt
}

// View is the screen and where it sits among the tab's lines, all read at
// one moment. A line's number is Dropped plus its index from the oldest
// line held, so the screen's first row is line Dropped+History.
type View struct {
	Lines        []string
	Cursor       uv.Position
	CursorHidden bool
	WantsWheel   bool
	History      int // lines of history held above the screen
	Dropped      int // lines that have left the top of the history
}

// View reads the screen, the cursor, the wheel mode and the history's
// length under one lock, so they agree with each other.
func (t *Term) View() View {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines, cursor, hidden := t.screen()
	sb := t.emu.Scrollback()
	return View{Lines: lines, Cursor: cursor, CursorHidden: hidden,
		WantsWheel: t.modes.tracksMouse() || t.modes.alt, History: sb.Len(), Dropped: sb.Dropped()}
}

// Screen returns one styled string per row, the cursor position and whether
// the program has hidden the cursor.
func (t *Term) Screen() (lines []string, cursor uv.Position, cursorHidden bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen()
}

func (t *Term) screen() (lines []string, cursor uv.Position, cursorHidden bool) {
	rows := t.emu.Height()
	lines = strings.Split(t.emu.Render(), "\n")
	if len(lines) > rows {
		lines = lines[:rows]
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return lines, t.emu.CursorPosition(), t.emu.CursorHidden()
}

// History returns up to count styled lines of scrollback starting at from,
// where 0 is the oldest.
func (t *Term) History(from, count int) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	sb := t.emu.Scrollback()
	var out []string
	for i := max(from, 0); i < from+count && i < sb.Len(); i++ {
		out = append(out, sb.Line(i).Render())
	}
	return out
}

// HistoryLen is how many lines of scrollback there are.
func (t *Term) HistoryLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.ScrollbackLen()
}

// PlainLines returns up to count rows of unstyled text starting at from,
// counting through the scrollback (oldest first) and then the screen.
func (t *Term) PlainLines(from, count int) []Plain {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.plainLines(from, count)
}

// Page is rows read by line number (see View).
type Page struct {
	From    int // the first row's line number, after clamping to what is held
	Dropped int
	// Held is the history lines held, for styled rows, or those plus the
	// screen's rows, for plain ones.
	Held   int
	Styled []string
	Plain  []Plain
}

// HistoryPage returns up to count styled history rows from line number
// first, or plain rows through the history and then the screen.
func (t *Term) HistoryPage(first, count int, plain bool) Page {
	t.mu.Lock()
	defer t.mu.Unlock()
	sb := t.emu.Scrollback()
	p := Page{Dropped: sb.Dropped(), Held: sb.Len()}
	if plain {
		p.Held += t.emu.Height()
	}
	from := min(max(first-p.Dropped, 0), p.Held)
	if end := first + count - p.Dropped; end > from {
		if plain {
			p.Plain = t.plainLines(from, end-from)
		} else {
			for i := from; i < end && i < sb.Len(); i++ {
				p.Styled = append(p.Styled, sb.Line(i).Render())
			}
		}
	}
	p.From = p.Dropped + from
	return p
}

func (t *Term) plainLines(from, count int) []Plain {
	sb := t.emu.Scrollback()
	width, history := t.emu.Width(), sb.Len()
	total := history + t.emu.Height()
	var out []Plain
	for i := max(from, 0); i < from+count && i < total; i++ {
		var line uv.Line
		if i < history {
			line = sb.Line(i)
		} else {
			line = t.screenLine(i - history)
		}
		out = append(out, Plain{Text: line.String(), Wrapped: continues(line, width)})
	}
	return out
}

func (t *Term) screenLine(y int) uv.Line {
	line := make(uv.Line, t.emu.Width())
	for x := range line {
		if c := t.emu.CellAt(x, y); c != nil {
			line[x] = *c
		}
	}
	return line
}

// continues reports whether a row runs on into the next. uv.Line has no wrap
// marker, so a row counts as wrapped when its last column holds something:
// a non-blank character, or the second half of a wide one.
func continues(l uv.Line, width int) bool {
	for i := len(l) - 1; i >= 0; i-- {
		c := &l[i]
		if c.IsZero() {
			continue // the right half of a wide character, or a trimmed cell
		}
		if c.Content == "" || c.Content == " " {
			return false
		}
		return i+max(c.Width, 1) >= width
	}
	return false
}

// Info is the foreground process's pid, name and folder, from the holder's
// newest answer. An answer is reused for infoMaxAge; when it is older, Info
// asks again and waits up to infoTimeout for the answer. An answer that comes
// after that is still kept, for the next call, so a holder that is slow to
// answer is late rather than never heard.
func (t *Term) Info() (pid int, name, cwd string) {
	t.infoMu.Lock()
	if t.conn == nil || (!t.infoTime.IsZero() && time.Since(t.infoAge) < infoMaxAge) {
		defer t.infoMu.Unlock()
		return t.info.PID, t.info.Name, t.info.Cwd
	}
	waiting := t.infoAsked.After(t.infoTime) && time.Since(t.infoAsked) < infoGiveUp
	if !waiting {
		t.infoAsked = time.Now()
	}
	answered := t.infoNew
	t.infoMu.Unlock()
	if waiting || t.conn.Send(holder.InfoRequest, nil) == nil {
		select {
		case <-answered:
		case <-time.After(infoTimeout):
		}
	}
	t.infoMu.Lock()
	defer t.infoMu.Unlock()
	return t.info.PID, t.info.Name, t.info.Cwd
}

// keepInfo stores an answer from the holder, whenever it comes, and wakes
// any Info waiting for one. The answer is aged from when it was asked for,
// so one that took a while still leaves the next 2 s refresh asking again.
func (t *Term) keepInfo(p []byte) {
	var info holderInfo
	if json.Unmarshal(p, &info) != nil {
		return
	}
	t.infoMu.Lock()
	now := time.Now()
	t.info, t.infoTime, t.infoAge = info, now, now
	if !t.infoAsked.IsZero() {
		t.infoAge = t.infoAsked
	}
	close(t.infoNew)
	t.infoNew = make(chan struct{})
	t.infoMu.Unlock()
}

// ProgramPID is the pid of the program the holder started, or 0 when the
// Term has no holder.
func (t *Term) ProgramPID() int {
	if t.conn == nil {
		return 0
	}
	return t.conn.Hello().PID
}

// Modes returns the modes to save with the tab's record.
func (t *Term) Modes() store.Modes {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.modes.snapshot()
}

// Detach drops the holder connection without hanging up, so the program
// keeps running and a later Attach can pick it up. Detached is not closed.
// It returns once the Term has stopped reading from the holder.
func (t *Term) Detach() {
	if t.conn == nil {
		return
	}
	t.detaching.Store(true)
	t.conn.Close()
	<-t.done
}

// Close asks the holder to hang up the program. The Term keeps running
// until the holder reports the exit.
func (t *Term) Close() {
	if t.conn != nil {
		t.conn.Send(holder.Close, nil)
	}
}
