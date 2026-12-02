package kitty

import (
	"strconv"
	"strings"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
)

// Encode returns the kitty keyboard protocol sequence for k under flags f.
// ok is false when the key is not for this encoder and the caller should use
// its legacy encoding; that is always the case when f is 0.
//
// Stage 1 encodes Disambiguate and ReportAllKeys. ReportEvents,
// ReportAlternates and ReportText are treated as Disambiguate.
func Encode(k uv.Key, f Flags) (seq string, ok bool) {
	if f == 0 || k.Code == 0 {
		return "", false
	}
	mod := modifierValue(k.Mod)
	allKeys := f&ReportAllKeys != 0

	// Keys that keep a legacy final byte: arrows, Home, End, F1-F4.
	if final, found := csiFinal[k.Code]; found {
		if mod == 1 {
			return "\x1b[" + final, true
		}
		return "\x1b[1;" + strconv.Itoa(mod) + final, true
	}

	// Keys sent as CSI <number> ~.
	if number, found := csiTilde[k.Code]; found {
		if mod == 1 {
			return "\x1b[" + strconv.Itoa(number) + "~", true
		}
		return "\x1b[" + strconv.Itoa(number) + ";" + strconv.Itoa(mod) + "~", true
	}

	// F13 and up have no legacy form; the protocol gives them private-use code points.
	if k.Code >= uv.KeyF13 && k.Code <= uv.KeyF35 {
		return csiU(57376+int(k.Code-uv.KeyF13), mod), true
	}

	if k.Code >= uv.KeyExtended {
		return "", false
	}

	switch k.Code {
	case uv.KeyEscape:
		return csiU(27, mod), true
	case uv.KeyEnter, uv.KeyTab, uv.KeyBackspace:
		if mod == 1 && !allKeys {
			return string(k.Code), true
		}
		return csiU(int(k.Code), mod), true
	}

	// Text keys. Shift alone still sends the typed text, unless every key is
	// being reported as an escape sequence.
	if !allKeys && (mod == 1 || mod == 2) {
		if text := typedText(k, mod == 2); text != "" {
			return text, true
		}
	}
	return csiU(int(unicode.ToLower(k.Code)), mod), true
}

// csiFinal maps keys that keep a legacy final byte to that byte.
var csiFinal = map[rune]string{
	uv.KeyUp:    "A",
	uv.KeyDown:  "B",
	uv.KeyRight: "C",
	uv.KeyLeft:  "D",
	uv.KeyBegin: "E",
	uv.KeyEnd:   "F",
	uv.KeyHome:  "H",
	uv.KeyF1:    "P",
	uv.KeyF2:    "Q",
	uv.KeyF4:    "S",
}

// csiTilde maps keys sent as CSI <number> ~ to that number.
var csiTilde = map[rune]int{
	uv.KeyInsert: 2,
	uv.KeyDelete: 3,
	uv.KeyPgUp:   5,
	uv.KeyPgDown: 6,
	uv.KeyF3:     13,
	uv.KeyF5:     15,
	uv.KeyF6:     17,
	uv.KeyF7:     18,
	uv.KeyF8:     19,
	uv.KeyF9:     20,
	uv.KeyF10:    21,
	uv.KeyF11:    23,
	uv.KeyF12:    24,
}

// modifierValue is the protocol's modifier field: 1 plus the bits shift 1,
// alt 2, ctrl 4, super 8, hyper 16, meta 32. Lock states are not reported.
func modifierValue(m uv.KeyMod) int {
	bits := 0
	if m.Contains(uv.ModShift) {
		bits |= 1
	}
	if m.Contains(uv.ModAlt) {
		bits |= 2
	}
	if m.Contains(uv.ModCtrl) {
		bits |= 4
	}
	if m.Contains(uv.ModSuper) {
		bits |= 8
	}
	if m.Contains(uv.ModHyper) {
		bits |= 16
	}
	if m.Contains(uv.ModMeta) {
		bits |= 32
	}
	return 1 + bits
}

func csiU(code, mod int) string {
	var b strings.Builder
	b.WriteString("\x1b[")
	b.WriteString(strconv.Itoa(code))
	if mod != 1 {
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(mod))
	}
	b.WriteByte('u')
	return b.String()
}

// typedText is what a key with no modifiers beyond Shift types: its Text if
// set, otherwise the shifted or plain character.
func typedText(k uv.Key, shifted bool) string {
	if k.Text != "" {
		return k.Text
	}
	if shifted {
		if k.ShiftedCode != 0 {
			return string(k.ShiftedCode)
		}
		return string(unicode.ToUpper(k.Code))
	}
	return string(k.Code)
}
