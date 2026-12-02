package kitty

import (
	"slices"
	"testing"
)

func TestStack(t *testing.T) {
	var s Stack
	if s.Current() != 0 {
		t.Fatalf("empty stack Current = %d, want 0", s.Current())
	}
	s.Push(1)
	s.Push(3)
	if got := s.Current(); got != 3 {
		t.Fatalf("after push 1, push 3: Current = %d, want 3", got)
	}
	s.Pop(1)
	if got := s.Current(); got != 1 {
		t.Fatalf("after Pop(1): Current = %d, want 1", got)
	}
	s.Set(8, 2)
	if got := s.Current(); got != 9 {
		t.Fatalf("after Set(8, add): Current = %d, want 9", got)
	}
	s.Set(1, 3)
	if got := s.Current(); got != 8 {
		t.Fatalf("after Set(1, remove): Current = %d, want 8", got)
	}
	s.Set(5, 1)
	if got := s.Current(); got != 5 {
		t.Fatalf("after Set(5, replace): Current = %d, want 5", got)
	}
	s.Set(8, 1)
	s.Pop(5)
	if got := s.Current(); got != 0 {
		t.Fatalf("after Pop(5): Current = %d, want 0", got)
	}
}

func TestStackSetOnEmpty(t *testing.T) {
	var s Stack
	s.Set(Disambiguate, 2)
	if got := s.Current(); got != Disambiguate {
		t.Fatalf("Set on empty stack: Current = %d, want %d", got, Disambiguate)
	}
}

func TestStackDepthLimit(t *testing.T) {
	var s Stack
	for i := 1; i <= 20; i++ {
		s.Push(Flags(i))
	}
	if got := len(s.Snapshot()); got != 16 {
		t.Fatalf("depth = %d, want 16", got)
	}
	if got := s.Snapshot()[0]; got != 5 {
		t.Fatalf("oldest = %d, want 5 (1-4 dropped)", got)
	}
	s.Pop(16)
	if got := s.Current(); got != 0 {
		t.Fatalf("after Pop(16): Current = %d, want 0", got)
	}
}

func TestStackSnapshotRestore(t *testing.T) {
	var s Stack
	s.Push(1)
	s.Push(9)
	snap := s.Snapshot()

	var r Stack
	r.Restore(snap)
	if !slices.Equal(r.Snapshot(), snap) || r.Current() != 9 {
		t.Fatalf("restored %v (Current %d), want %v (Current 9)", r.Snapshot(), r.Current(), snap)
	}

	// The snapshot is a copy: changing the original does not alter it.
	s.Push(2)
	if !slices.Equal(snap, []Flags{1, 9}) {
		t.Fatalf("snapshot changed to %v", snap)
	}
}
