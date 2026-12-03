// Package layout works out where things go in an app window.
package layout

// FullBarCols and RailCols are the tab bar's widths with its border. The
// full bar shows from fullBarWindow columns, a rail from minBarWindow, and
// below that there is no bar.
const (
	FullBarCols, RailCols       = 28, 4
	minBarWindow, fullBarWindow = 60, 100
)

// FrameCols and FrameRows are what the frame round the tab's terminal takes:
// its border on each side. The frame shows when the room beside the bar and
// above the strip is at least minFrameCols×minFrameRows.
const (
	FrameCols, FrameRows       = 2, 2
	minFrameCols, minFrameRows = 16, 4
)

// BarCols is the tab bar's width in a window of cols columns: none when
// zoomed or too narrow, a rail when the user chose one or the window is
// under 100 columns, otherwise the full bar.
func BarCols(cols int, rail, zoom bool) int {
	switch {
	case zoom || cols < minBarWindow:
		return 0
	case rail || cols < fullBarWindow:
		return RailCols
	}
	return FullBarCols
}

// BodyRows is the rows above the strip, where the bar and the framed tab go.
func BodyRows(rows int) int { return max(rows-1, 1) }

// Framed reports whether the tab beside a bar barCols wide gets its frame.
func Framed(cols, rows, barCols int) bool {
	return cols-barCols >= minFrameCols && BodyRows(rows) >= minFrameRows
}

// TabArea is the size of the tab in a window of cols×rows with the bar the
// window gets on its own, never below 1×1.
func TabArea(cols, rows int) (w, h int) { return TabAreaFor(cols, rows, BarCols(cols, false, false)) }

// TabAreaFor is the size of the tab's terminal beside a bar barCols wide:
// less the strip and, when it shows, the frame. It is the size the program
// is given, so everything drawn in the tab works from it.
func TabAreaFor(cols, rows, barCols int) (w, h int) {
	w, h = cols-barCols, BodyRows(rows)
	if Framed(cols, rows, barCols) {
		w, h = w-FrameCols, h-FrameRows
	}
	return max(w, 1), max(h, 1)
}
