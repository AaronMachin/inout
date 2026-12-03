# Local patches to github.com/charmbracelet/x/vt

This is a copy of `github.com/charmbracelet/x/vt` at
`v0.1.2-0.20261201154430-9873cb51a918` (the newest commit on main when it was
copied, 3 December 2026), used through a `replace` in InOut's go.mod. It
differs from upstream in three places.

## Wide characters wrap whole at the end of a row

File: `utf8.go`, `handleGrapheme`, straight after the pending-wrap block.

```go
// InOut patch: a wide character that doesn't fit in what is left of the
// row wraps whole to the next row, as xterm does, instead of being
// replaced by blanks at the row's end. See PATCHES.md.
if awm && width > 1 && x > 0 && x+width > e.scr.Width() {
	e.index()
	_, y = e.scr.CursorPosition()
	x = 0
}
```

Why: upstream writes a two-cell character at the last column anyway.
`uv.Line.Set` sees it doesn't fit and writes a blank instead, so the
character is lost. Printing 39 `x` then `😀` in 40 columns gave a row of
39 `x` and no emoji anywhere. With the patch, the last column is left as it
was and the emoji starts the next row, which is what xterm and most
terminals do. Autowrap off keeps upstream's behaviour, and so does a
character wider than the whole screen (`x > 0` stops it wrapping forever).
The wrap uses the screen's width, not left and right margins set with
DECSLRM, the same as upstream's own pending wrap does.

Covered by `TestWideCharacterWrapsWhole` in `internal/term`. Upstream's own
tests still pass with the patch (`go test ./...` in this directory).

Drop this copy and the `replace` once upstream wraps wide characters itself:
run that test against the new upstream version first.

## The scrollback counts the lines it drops

File: `scrollback.go`: a `dropped` field, `Dropped()`, and the three places
lines leave the buffer (the ring overwriting its oldest line, `SetMaxLines`
and `Clear`) adding to it.

Why: the app asks for history rows by index. Once the buffer is full, every
new line moves every index down by one, so an index the app held a moment
ago now names a different line. `Dropped() + index` is a line's number from
the first line ever pushed, which stays the same, so the server can hand
out line numbers that don't shift.

Covered by `TestScrollbackDropped` in this directory.

## A UTF-8 character inside a title doesn't end it

Files: `strutf8.go` (new), and in `emulator.go` the `str` field, `Write`
calling `e.advance` instead of `e.parser.Advance`, and the OSC and DCS
handlers calling `restoreNines` first.

Why: the parser in `github.com/charmbracelet/x/ansi` treats a 0x9C byte in
an OSC or DCS string as ST (the 8-bit string terminator), even when it is
the middle byte of a UTF-8 character. Claude Code sets its title to things
like "✳ Greeting reply", and "✳" is E2 9C B3, so the title ended after E2
and " Greeting reply" was printed on the screen at the cursor, which sits
in Claude Code's prompt. Claude Code doesn't know that text is there and
draws a space by moving the cursor past it, so typing over it left a
letter of the title wherever a space was typed ("okay,EI've gotait").

The patch follows UTF-8 characters while the parser is in an OSC or DCS
string, gives the parser a 0x9C that is inside one as 0x9D (which it keeps
in the string), and puts 0x9C back in the string before it is handled. A
0x9C that isn't inside a character still ends the string. SOS, PM and APC
strings are left alone: the parser doesn't take UTF-8 in them at all.

Covered by `TestStringKeepsUTF8WithByte9C` in this directory.

Drop this patch once the parser stops ending strings on a 0x9C inside a
UTF-8 character: run that test against the new upstream version first.
