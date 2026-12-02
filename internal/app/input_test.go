package app

import "testing"

// press feeds keys: a single character is typed as text, anything longer is
// a named key ("esc", "ctrl+w").
func press(in *Input, keys ...string) InputResult {
	var r InputResult
	for _, k := range keys {
		text := ""
		if len([]rune(k)) == 1 {
			text = k
		}
		if k == "space" {
			text = " "
		}
		r = in.Feed(k, text)
	}
	return r
}

func typed(in *Input, s string) {
	for _, r := range s {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		press(in, k)
	}
}

func check(t *testing.T, in *Input, value string, cursor int) {
	t.Helper()
	if in.Value() != value || in.Cursor() != cursor {
		t.Fatalf("got %q cursor %d; want %q cursor %d", in.Value(), in.Cursor(), value, cursor)
	}
}

func TestInputPlainEditing(t *testing.T) {
	in := NewInput("name", false)
	check(t, in, "name", 4)
	typed(in, "s two")
	check(t, in, "names two", 9)
	press(in, "left", "left", "backspace")
	check(t, in, "names wo", 6)
	press(in, "home")
	check(t, in, "names wo", 0)
	press(in, "end", "ctrl+w")
	check(t, in, "names ", 6)
	press(in, "ctrl+a")
	check(t, in, "names ", 0)
	press(in, "ctrl+e", "ctrl+u")
	check(t, in, "", 0)
	// With vim off, j and esc are not special: j is typed, esc cancels.
	typed(in, "jk")
	check(t, in, "jk", 2)
	if press(in, "enter") != Accepted {
		t.Fatal("enter should accept")
	}
	in = NewInput("x", false)
	if press(in, "esc") != Cancelled {
		t.Fatal("esc should cancel with vim off")
	}
}

func TestInputVimModes(t *testing.T) {
	in := NewInput("hello world", true)
	if in.Normal() {
		t.Fatal("starts in insert mode")
	}
	if press(in, "esc") != Editing || !in.Normal() {
		t.Fatal("esc goes to normal mode")
	}
	check(t, in, "hello world", 10)
	press(in, "0")
	check(t, in, "hello world", 0)
	press(in, "w")
	check(t, in, "hello world", 6)
	press(in, "b")
	check(t, in, "hello world", 0)
	press(in, "e")
	check(t, in, "hello world", 4)
	press(in, "$")
	check(t, in, "hello world", 10)
	press(in, "h", "h")
	check(t, in, "hello world", 8)
	press(in, "l", "l", "l") // stops on the last character
	check(t, in, "hello world", 10)
	press(in, "x")
	check(t, in, "hello worl", 9)
	press(in, "0", "d", "w")
	check(t, in, "worl", 0)
	press(in, "u")
	check(t, in, "hello worl", 0)
	press(in, "A")
	if in.Normal() {
		t.Fatal("A enters insert mode")
	}
	typed(in, "d")
	check(t, in, "hello world", 11)
	press(in, "esc", "I")
	typed(in, ">")
	check(t, in, ">hello world", 1)
	press(in, "esc", "a")
	check(t, in, ">hello world", 1)
	press(in, "esc", "l", "i")
	check(t, in, ">hello world", 1)
	press(in, "esc", "w", "c", "w")
	if in.Normal() {
		t.Fatal("cw enters insert mode")
	}
	check(t, in, "> world", 1)
	typed(in, "bye")
	press(in, "esc", "d", "d")
	check(t, in, "", 0)
	press(in, "u")
	check(t, in, ">bye world", 3)
	press(in, "c", "c")
	check(t, in, "", 0)
	if in.Normal() {
		t.Fatal("cc enters insert mode")
	}
	typed(in, "new")
	if press(in, "enter") != Accepted || in.Value() != "new" {
		t.Fatal("enter accepts from insert mode")
	}
	in = NewInput("x", true)
	if press(in, "esc", "esc") != Cancelled {
		t.Fatal("esc in normal mode cancels")
	}
	in = NewInput("x", true)
	if press(in, "esc", "enter") != Accepted {
		t.Fatal("enter accepts from normal mode")
	}
}

func TestInputVimNormalLettersAreNotTyped(t *testing.T) {
	in := NewInput("ab", true)
	press(in, "esc", "q", "z", "d", "j")
	check(t, in, "ab", 1)
}

func TestInputPaste(t *testing.T) {
	in := NewInput("ac", false)
	press(in, "left")
	in.Insert("b\nb")
	check(t, in, "abbc", 3) // one line: the newline is dropped
}
