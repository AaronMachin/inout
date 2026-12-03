package vt

import "github.com/charmbracelet/x/ansi/parser"

// InOut patch, see PATCHES.md.
//
// The parser treats a 0x9C byte inside an OSC or DCS string as ST, the
// 8-bit string terminator, even when it is the middle byte of a UTF-8
// character. "✳" is E2 9C B3, so a title like "✳ Greeting reply" ended
// after E2 and the rest was printed on the screen at the cursor.
//
// advance hands such a byte to the parser as 0x9D, which it keeps in the
// string like any other byte, notes where it went, and the string's handler
// puts 0x9C back before it reads the string. A 0x9C that isn't inside a
// character still ends the string.

// nineStandIn is the byte a UTF-8 0x9C is given to the parser as.
const nineStandIn = 0x9D

// stringUTF8 follows the UTF-8 characters in the OSC or DCS string being read.
type stringUTF8 struct {
	pending int   // continuation bytes the current character still needs
	put     int   // bytes the parser has put in the string so far
	nines   []int // where in the string a 0x9C went in as nineStandIn
}

func inUTF8String(s parser.State) bool {
	return s == parser.OscStringState || s == parser.DcsStringState
}

// advance feeds one byte to the parser.
func (e *Emulator) advance(b byte) {
	from := e.parser.State()
	if !inUTF8String(from) {
		action := e.parser.Advance(b)
		if inUTF8String(e.parser.State()) {
			e.str = stringUTF8{nines: e.str.nines[:0]}
			if action == parser.PutAction {
				e.str.put = 1
			}
		}
		return
	}
	switch {
	case e.str.pending > 0 && b >= 0x80 && b <= 0xBF:
		e.str.pending--
		if b == 0x9C {
			e.str.nines = append(e.str.nines, e.str.put)
			b = nineStandIn
		}
	case b >= 0xC2 && b <= 0xDF:
		e.str.pending = 1
	case b >= 0xE0 && b <= 0xEF:
		e.str.pending = 2
	case b >= 0xF0 && b <= 0xF4:
		e.str.pending = 3
	default:
		e.str.pending = 0
	}
	if e.parser.Advance(b) == parser.PutAction && e.parser.State() == from {
		e.str.put++
	}
}

// restoreNines puts back the 0x9C bytes advance gave the parser as
// nineStandIn, in the string about to be handled.
func (e *Emulator) restoreNines(data []byte) {
	for _, i := range e.str.nines {
		if i < len(data) && data[i] == nineStandIn {
			data[i] = 0x9C
		}
	}
	e.str.nines = e.str.nines[:0]
}
