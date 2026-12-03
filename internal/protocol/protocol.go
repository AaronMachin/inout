// Package protocol is the JSON-lines protocol spoken over the server's Unix
// socket between the app and the server: one JSON object per line.
package protocol

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
)

// Version is the protocol version sent in hello and welcome.
const Version = 1

// MaxLine is the longest line a Decoder accepts.
const MaxLine = 16 << 20

// ErrTooLong is returned by Send for a message a Decoder would refuse.
var ErrTooLong = errors.New("protocol: message longer than MaxLine")

// Message types, client to server.
const (
	TypeHello    = "hello"
	TypeShow     = "show"
	TypeKey      = "key"
	TypePaste    = "paste"
	TypeWheel    = "wheel"
	TypeHistory  = "history" // also server to client
	TypeNew      = "new"
	TypeClose    = "close"
	TypeRename   = "rename"
	TypeMove     = "move"
	TypeRestart  = "restart"
	TypeShutdown = "shutdown"
)

// Message types, server to client.
const (
	TypeWelcome = "welcome"
	TypeTabs    = "tabs"
	TypeScreen  = "screen"
	TypeError   = "error"
)

// Message is every message in both directions. Only the fields a type uses
// are set; the rest are omitted from the JSON.
type Message struct {
	Type string `json:"type"`
	// ID pairs a history request with its reply, and an error with the request it answers.
	ID string `json:"id,omitempty"`

	// hello, welcome
	Version int `json:"version,omitempty"`
	// Build, in welcome, is the server's build (its version string), so an
	// app can tell when it is talking to a server from an older build.
	Build string `json:"build,omitempty"`

	// show: what the client displays, at what size, and which one has focus.
	Shown   []ShownTab `json:"shown,omitempty"`
	Focused string     `json:"focused,omitempty"`

	// Tab names the tab the message is about (key, paste, wheel, history,
	// close, rename, move, screen).
	Tab string `json:"tab,omitempty"`

	// key
	Key *Key `json:"key,omitempty"`

	// paste text, error text.
	Text string `json:"text,omitempty"`

	// wheel
	Up  bool `json:"up,omitempty"`
	X   int  `json:"x,omitempty"`
	Y   int  `json:"y,omitempty"`
	Mod int  `json:"mod,omitempty"`

	// history request. Plain asks for text without styling. From is a line
	// number: Dropped plus the index from the oldest line held, so it names
	// the same line however many have dropped off since.
	From  int  `json:"from,omitempty"`
	Count int  `json:"count,omitempty"`
	Plain bool `json:"plain,omitempty"`

	// new
	Kind string   `json:"kind,omitempty"`
	Argv []string `json:"argv,omitempty"`
	Cwd  string   `json:"cwd,omitempty"`
	Name string   `json:"name,omitempty"`
	// FloatOf, in new, asks for that tab's floating terminal: a shell in
	// the tab's folder, made on first use. Asking again makes no second one.
	FloatOf string `json:"floatOf,omitempty"`

	// move: the new position.
	To int `json:"to,omitempty"`

	// tabs: the server's list of tabs.
	Tabs []TabInfo `json:"tabs,omitempty"`

	// screen
	Rows       int            `json:"rows,omitempty"`
	Lines      map[int]string `json:"lines,omitempty"` // row -> styled string (also history reply)
	Full       bool           `json:"full,omitempty"`
	Cursor     *Cursor        `json:"cursor,omitempty"`
	WantsWheel bool           `json:"wantsWheel,omitempty"`
	// History is the lines of history held above the screen and Dropped
	// the lines that have left the top of it, read with the screen, so the
	// screen's first row is line Dropped+History. Dropped is also in a
	// history reply.
	History int `json:"history,omitempty"`
	Dropped int `json:"dropped,omitempty"`

	// history reply: total lines held (history, plus the screen's rows for
	// plain ones), and the unstyled rows when asked for. From (above) is the
	// line number the reply actually starts at, which differs from the
	// request when it was clamped; Lines are keyed by line number too.
	Total      int         `json:"total,omitempty"`
	PlainLines []PlainLine `json:"plainLines,omitempty"`
}

// PlainLine is one unstyled history row. Wrapped means the row continues on
// the next one (a soft wrap), so copying joins them.
type PlainLine struct {
	Text    string `json:"text"`
	Wrapped bool   `json:"wrapped,omitempty"`
}

// ShownTab is one tab a client displays and the size it displays it at.
type ShownTab struct {
	Tab  string `json:"tab"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// TabInfo is one tab record in a tabs message.
type TabInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Cwd     string `json:"cwd"`
	Running bool   `json:"running"`
	Order   int    `json:"order"`
	// Project is the git root of Cwd (or Cwd outside git) and Colour its
	// colour as "#rrggbb"; both are empty until the server has worked them out.
	Project string `json:"project"`
	Colour  string `json:"colour"`
	// FloatOf is set on a floating terminal: the id of the tab it belongs to.
	FloatOf string `json:"floatOf,omitempty"`
}

// Cursor is the cursor position in a screen message.
type Cursor struct {
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Hidden bool `json:"hidden"`
}

// Key is a key press in a form that survives JSON.
type Key struct {
	Text    string `json:"text,omitempty"`
	Mod     int    `json:"mod,omitempty"`
	Code    rune   `json:"code,omitempty"`
	Shifted rune   `json:"shifted,omitempty"`
	Base    rune   `json:"base,omitempty"`
}

// KeyFrom converts an uv.Key. Key repeat is not carried.
func KeyFrom(k uv.Key) Key {
	return Key{Text: k.Text, Mod: int(k.Mod), Code: k.Code, Shifted: k.ShiftedCode, Base: k.BaseCode}
}

// UV converts back to a uv.Key.
func (k Key) UV() uv.Key {
	return uv.Key{Text: k.Text, Mod: uv.KeyMod(k.Mod), Code: k.Code, ShiftedCode: k.Shifted, BaseCode: k.Base}
}

// Encoder writes messages, one per line. Send is safe for concurrent use.
type Encoder struct {
	mu sync.Mutex
	w  io.Writer
}

func NewEncoder(w io.Writer) *Encoder { return &Encoder{w: w} }

// Send writes m as a single line in one Write call.
func (e *Encoder) Send(m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) >= MaxLine {
		return ErrTooLong
	}
	b = append(b, '\n')
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err = e.w.Write(b)
	return err
}

// Decoder reads messages, one per line.
type Decoder struct {
	s *bufio.Scanner
}

func NewDecoder(r io.Reader) *Decoder {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 0, 64<<10), MaxLine)
	return &Decoder{s: s}
}

// Next returns the next message, skipping blank lines. It returns io.EOF at
// the end of the stream and bufio.ErrTooLong for a line over MaxLine.
func (d *Decoder) Next() (Message, error) {
	for d.s.Scan() {
		line := d.s.Bytes()
		if len(line) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			return Message{}, err
		}
		return m, nil
	}
	if err := d.s.Err(); err != nil {
		return Message{}, err
	}
	return Message{}, io.EOF
}
