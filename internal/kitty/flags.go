// Package kitty tracks the kitty keyboard protocol flags a program has asked
// for and encodes keys the way the protocol describes.
package kitty

// Flags is the set of progressive enhancement bits a program has requested.
type Flags int

const (
	Disambiguate     Flags = 1
	ReportEvents     Flags = 2
	ReportAlternates Flags = 4
	ReportAllKeys    Flags = 8
	ReportText       Flags = 16
)

// maxDepth is how many pushed flag sets a Stack keeps; pushing past it drops
// the oldest.
const maxDepth = 16

// Stack is the per-screen stack of flags a program manipulates with CSI > u,
// CSI < u and CSI = u. The zero value is an empty stack, which reads as 0.
type Stack struct {
	entries []Flags
}

// Push adds a new flag set on top, dropping the oldest once the stack is full.
func (s *Stack) Push(f Flags) {
	if len(s.entries) >= maxDepth {
		s.entries = append(s.entries[:0], s.entries[1:]...)
	}
	s.entries = append(s.entries, f)
}

// Pop removes n entries from the top. Popping past empty leaves the stack
// empty; n below 1 does nothing.
func (s *Stack) Pop(n int) {
	if n < 1 {
		return
	}
	if n >= len(s.entries) {
		s.entries = s.entries[:0]
		return
	}
	s.entries = s.entries[:len(s.entries)-n]
}

// Set changes the top entry: mode 1 replaces it with f, mode 2 adds the bits
// in f, mode 3 removes them. Any other mode does nothing. On an empty stack
// the change applies to a new entry starting at 0.
func (s *Stack) Set(f Flags, mode int) {
	if mode < 1 || mode > 3 {
		return
	}
	if len(s.entries) == 0 {
		s.entries = append(s.entries, 0)
	}
	top := &s.entries[len(s.entries)-1]
	switch mode {
	case 1:
		*top = f
	case 2:
		*top |= f
	case 3:
		*top &^= f
	}
}

// Current returns the flags in force: the top entry, or 0 when empty.
func (s *Stack) Current() Flags {
	if len(s.entries) == 0 {
		return 0
	}
	return s.entries[len(s.entries)-1]
}

// Snapshot returns a copy of the stack, oldest entry first.
func (s *Stack) Snapshot() []Flags {
	return append([]Flags(nil), s.entries...)
}

// Restore replaces the stack with a snapshot, keeping only the newest
// entries if it is deeper than the maximum.
func (s *Stack) Restore(entries []Flags) {
	if len(entries) > maxDepth {
		entries = entries[len(entries)-maxDepth:]
	}
	s.entries = append([]Flags(nil), entries...)
}
