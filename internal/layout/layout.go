// Package layout works out where things go in an app window.
package layout

// sidebarCols is the sidebar's width, shown once the window is at least
// minSidebarWindow columns wide.
const sidebarCols, minSidebarWindow = 28, 60

// TabArea is the size of the tab in a window of cols×rows: the window less
// the sidebar (when there is room for it) and the status line, never below 1×1.
func TabArea(cols, rows int) (w, h int) {
	w, h = cols, rows-1
	if cols >= minSidebarWindow {
		w = cols - sidebarCols
	}
	return max(w, 1), max(h, 1)
}
