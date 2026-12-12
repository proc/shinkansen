package bot

import (
	"reflect"
	"testing"

	"shinkansen/internal/engine"
)

// threadEngine records the thread counts it is given.
type threadEngine struct {
	engine.Engine
	fixed bool // no Threads option
	got   []int
}

func (e *threadEngine) SetThreads(n int) bool {
	if e.fixed {
		return false
	}
	e.got = append(e.got, n)
	return true
}

func (e *threadEngine) last() int { return e.got[len(e.got)-1] }

func TestSplitThreads(t *testing.T) {
	cases := []struct {
		total, n int
		want     []int
	}{
		{6, 1, []int{6}},
		{6, 2, []int{3, 3}},
		{6, 3, []int{2, 2, 2}},
		{6, 4, []int{2, 2, 1, 1}},
		{4, 3, []int{2, 1, 1}},
		{2, 5, []int{1, 1, 1, 1, 1}},
		{0, 2, []int{1, 1}},
		{6, 0, []int{}},
	}
	for _, c := range cases {
		if got := splitThreads(c.total, c.n); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitThreads(%d, %d) = %v, want %v", c.total, c.n, got, c.want)
		}
	}
}

func TestThreadPoolShares(t *testing.T) {
	p := &threadPool{}
	p.configure(true, 6)
	a, b, c := &threadEngine{}, &threadEngine{}, &threadEngine{}

	p.join(a)
	if a.last() != 6 {
		t.Fatalf("one game should get all 6 threads, got %d", a.last())
	}
	p.join(b)
	if a.last() != 3 || b.last() != 3 {
		t.Fatalf("two games: %d and %d, want 3 and 3", a.last(), b.last())
	}
	p.join(c)
	if a.last() != 2 || b.last() != 2 || c.last() != 2 {
		t.Fatalf("three games: %d, %d, %d, want 2 each", a.last(), b.last(), c.last())
	}
	p.leave(b)
	if a.last() != 3 || c.last() != 3 {
		t.Fatalf("back to two games: %d and %d, want 3 and 3", a.last(), c.last())
	}
	// An engine whose share does not change is not told again.
	told := len(a.got)
	p.configure(true, 7)
	if a.last() != 4 || c.last() != 3 {
		t.Fatalf("7 threads, two games: %d and %d, want 4 and 3", a.last(), c.last())
	}
	if p.configure(true, 7); len(a.got) != told+1 {
		t.Fatalf("unchanged share was sent again: %v", a.got)
	}
	// Sharing off: every engine goes back to its configured count (0).
	p.configure(false, 0)
	if a.last() != 0 || c.last() != 0 {
		t.Fatalf("sharing off: %d and %d, want 0 and 0", a.last(), c.last())
	}
	p.leave(a)
	p.leave(c)
	if len(p.members) != 0 {
		t.Fatalf("%d members left", len(p.members))
	}
}

// An engine with no thread count to set uses one thread; the rest share
// what is left.
func TestThreadPoolFixedEngine(t *testing.T) {
	p := &threadPool{}
	p.configure(true, 6)
	fixed, a := &threadEngine{fixed: true}, &threadEngine{}
	p.join(fixed)
	p.join(a)
	if a.last() != 5 {
		t.Fatalf("got %d threads beside a one-thread engine, want 5", a.last())
	}
	if len(fixed.got) != 0 {
		t.Fatalf("fixed engine was given threads: %v", fixed.got)
	}
}

func TestSettingsThreadSharing(t *testing.T) {
	st := &memStore{}
	m := NewManager(st)
	if err := m.SetSettings(Settings{Threads: -1}); err == nil {
		t.Fatal("negative threads accepted")
	}
	want := Settings{MaxGames: 3, ShareThreads: true, Threads: 6}
	if err := m.SetSettings(want); err != nil {
		t.Fatal(err)
	}
	if got := m.Settings(); got != want {
		t.Fatalf("settings %+v, want %+v", got, want)
	}
	// Loaded again on the next start.
	m2 := NewManager(st)
	if got := m2.Settings(); got != want || !m2.threads.share || m2.threads.total != 6 {
		t.Fatalf("after restart: settings %+v, pool %+v", got, m2.threads)
	}
}
