// Package layout works out where things go in an app window.
package layout

// FullBarCols and RailCols are the tab bar's widths with its border. The
// full bar shows from fullBarWindow columns, a rail from minBarWindow, and
// below that there is no bar.
const (
	FullBarCols, RailCols       = 28, 4
	minBarWindow, fullBarWindow = 60, 100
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

// TabArea is the size of the tab in a window of cols×rows with the bar the
// window gets on its own, never below 1×1.
func TabArea(cols, rows int) (w, h int) { return TabAreaFor(cols, rows, BarCols(cols, false, false)) }

// TabAreaFor is the tab's size beside a bar barCols wide, less the status line.
func TabAreaFor(cols, rows, barCols int) (w, h int) {
	return max(cols-barCols, 1), max(rows-1, 1)
}
