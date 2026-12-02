# Local patches to github.com/charmbracelet/x/vt

This is a copy of `github.com/charmbracelet/x/vt` at
`v0.1.2-0.20261201154430-9873cb51a918` (the newest commit on main when it was
copied, 3 December 2026), used through a `replace` in InOut's go.mod. It
differs from upstream in two places.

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
