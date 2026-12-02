package layout

import "testing"

func TestTabArea(t *testing.T) {
	for _, c := range []struct{ cols, rows, w, h int }{
		{100, 30, 72, 29}, // room for the 28-column bar
		{80, 30, 76, 29},  // a 4-column rail
		{60, 30, 56, 29},
		{59, 20, 59, 19}, // too narrow for the sidebar
		{1, 1, 1, 1},     // never below 1×1
	} {
		if w, h := TabArea(c.cols, c.rows); w != c.w || h != c.h {
			t.Errorf("TabArea(%d, %d) = %d×%d, want %d×%d", c.cols, c.rows, w, h, c.w, c.h)
		}
	}
}
