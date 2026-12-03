package layout

import "testing"

func TestTabArea(t *testing.T) {
	for _, c := range []struct{ cols, rows, w, h int }{
		{100, 30, 70, 27}, // the 28-column bar, the frame and the strip
		{80, 30, 74, 27},  // a 4-column rail
		{60, 30, 54, 27},
		{59, 20, 57, 17}, // too narrow for the sidebar, still framed
		{20, 5, 18, 2},   // the smallest framed tab
		{20, 4, 20, 3},   // too short for the frame
		{12, 30, 12, 29}, // too narrow for the frame
		{1, 1, 1, 1},     // never below 1×1
	} {
		if w, h := TabArea(c.cols, c.rows); w != c.w || h != c.h {
			t.Errorf("TabArea(%d, %d) = %d×%d, want %d×%d", c.cols, c.rows, w, h, c.w, c.h)
		}
	}
}

func TestFrameFollowsTheBar(t *testing.T) {
	// Zoomed (no bar) the frame stays; the tab takes the window less the frame.
	if w, h := TabAreaFor(120, 30, 0); w != 118 || h != 27 {
		t.Errorf("zoomed: %d×%d, want 118×27", w, h)
	}
	if !Framed(120, 30, 0) || Framed(20, 4, 0) {
		t.Error("the frame shows when there's room for it and not otherwise")
	}
	if got := BodyRows(30); got != 29 {
		t.Errorf("BodyRows(30) = %d, want 29: the window less the strip", got)
	}
}
