package bot

import (
	"context"
	"reflect"
	"testing"

	"shinkansen/internal/config"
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

// Solo mode: the solo bot's engines share every thread the others' games
// are not using, one each; with no solo game the others share as usual.
func TestThreadPoolSolo(t *testing.T) {
	p := &threadPool{}
	p.configure(false, 8)
	other1, other2 := &threadEngine{}, &threadEngine{}
	p.joinBot("a", other1)
	p.joinBot("b", other2)
	p.setSolo("solo")
	if len(other1.got) != 1 || other1.last() != 0 {
		t.Fatalf("no solo game yet, but threads changed: %v", other1.got)
	}
	s1 := &threadEngine{}
	p.joinBot("solo", s1)
	if s1.last() != 6 || other1.last() != 1 || other2.last() != 1 {
		t.Fatalf("solo game: %d (others %d, %d), want 6 (1, 1)", s1.last(), other1.last(), other2.last())
	}
	p.leave(other1)
	if s1.last() != 7 {
		t.Fatalf("one other game left: solo got %d, want 7", s1.last())
	}
	p.setSolo("")
	if s1.last() != 0 || other2.last() != 0 {
		t.Fatalf("solo off, sharing off: %d and %d, want 0 and 0", s1.last(), other2.last())
	}
}

// fakeRunning makes a bot look like it is running, with no connection.
func fakeRunning(b *Bot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = StatusRunning
	b.cancel = func() {}
	b.done = make(chan struct{})
	b.games = map[string]*gameRunner{}
	b.outgoing = map[string]*outgoingChallenge{}
	b.accepting = map[string]bool{}
}

func TestSolo(t *testing.T) {
	m := NewManager(&memStore{settings: Settings{MaxGames: 4}})
	cfg := config.Default()
	cfg.Token = "x"
	cfg.Engine.UCIOptions = map[string]any{"Hash": 256}
	a, _ := m.Add("a", cfg.Clone(), false)
	o, _ := m.Add("o", cfg.Clone(), false)
	idle, _ := m.Add("idle", cfg.Clone(), false)
	fakeRunning(a)
	fakeRunning(o)
	// o is in the middle of a game.
	o.mu.Lock()
	o.games["g1"] = &gameRunner{}
	o.mu.Unlock()

	if err := m.Solo("a"); err != nil {
		t.Fatal(err)
	}
	if m.SoloBot() != "a" || m.threads.solo != "a" {
		t.Fatalf("solo %q, pool %q", m.SoloBot(), m.threads.solo)
	}
	// o's game, running from before, does not count against solo's one.
	if used, limit := m.GameSlots(); used != 1 || limit != 1 || m.slots.full() {
		t.Fatalf("slots %d/%d full=%v, want 1/1 and not full", used, limit, m.slots.full())
	}
	a.mu.Lock()
	a.games["s1"] = &gameRunner{}
	a.mu.Unlock()
	if used, _ := m.GameSlots(); used != 2 || !m.slots.full() {
		t.Fatalf("solo game: %d used, full=%v; want 2/1 and full", used, m.slots.full())
	}
	a.mu.Lock()
	delete(a.games, "s1")
	a.mu.Unlock()
	o.mu.Lock()
	oStatus, oPaused, oGames := o.status, o.paused, len(o.games)
	o.mu.Unlock()
	if oStatus != StatusRunning || oPaused == "" || oGames != 1 {
		t.Fatalf("other bot: %s, paused %q, %d games; want running, paused, its game kept", oStatus, oPaused, oGames)
	}
	if idle.Status() != StatusStopped {
		t.Fatalf("idle bot %s", idle.Status())
	}
	h := a.Config().Engine.UCIOptions["Hash"]
	if h != 1024 && h != 2048 && h != 3072 {
		t.Fatalf("hash %v", h)
	}

	// Again on the same bot: everything goes back.
	if err := m.Solo("a"); err != nil {
		t.Fatal(err)
	}
	if m.SoloBot() != "" || m.threads.solo != "" {
		t.Fatalf("solo still on: %q %q", m.SoloBot(), m.threads.solo)
	}
	if _, limit := m.GameSlots(); limit != 4 {
		t.Fatalf("limit %d after solo, want 4", limit)
	}
	o.mu.Lock()
	oPaused = o.paused
	o.mu.Unlock()
	if oPaused != "" {
		t.Fatalf("other bot still paused: %q", oPaused)
	}
	if h := a.Config().Engine.UCIOptions["Hash"]; h != 256 {
		t.Fatalf("hash after solo %v, want 256", h)
	}
}

// A hash the bot had no value for is removed again; one changed during solo
// is kept.
func TestSoloHashRestore(t *testing.T) {
	m := NewManager(&memStore{})
	cfg := config.Default()
	cfg.Token = "x"
	delete(cfg.Engine.UCIOptions, "Hash")
	a, _ := m.Add("a", cfg.Clone(), false)
	fakeRunning(a)
	if err := m.Solo("a"); err != nil {
		t.Fatal(err)
	}
	m.EndSolo("a")
	if _, ok := a.Config().Engine.UCIOptions["Hash"]; ok {
		t.Fatalf("hash left set: %v", a.Config().Engine.UCIOptions)
	}
	if err := m.Solo("a"); err != nil {
		t.Fatal(err)
	}
	c := a.Config()
	c.Engine.UCIOptions["Hash"] = 64
	if err := m.Update("a", c); err != nil {
		t.Fatal(err)
	}
	m.EndSolo("a")
	if h := a.Config().Engine.UCIOptions["Hash"]; h != 64 {
		t.Fatalf("hash %v, want the 64 set during solo", h)
	}
}

// A bot stopping after its games can be told to carry on, and can go solo.
func TestStartCancelsGracefulStop(t *testing.T) {
	m := NewManager(&memStore{})
	cfg := config.Default()
	cfg.Token = "x"
	a, _ := m.Add("a", cfg.Clone(), false)
	fakeRunning(a)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.mu.Lock()
	a.ctx = ctx
	a.games["g1"] = &gameRunner{}
	a.mu.Unlock()
	a.Stop(true)
	if a.Status() != StatusStopping {
		t.Fatalf("status %s, want stopping", a.Status())
	}
	if err := m.Solo("a"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	st, q, games := a.status, a.quitting, len(a.games)
	a.mu.Unlock()
	if st != StatusRunning || q || games != 1 {
		t.Fatalf("after solo: %s quitting=%v games=%d; want running, not quitting, game kept", st, q, games)
	}
	// A forced stop cannot be cancelled.
	cancel()
	a.mu.Lock()
	a.status = StatusStopping
	a.mu.Unlock()
	if err := a.Start(); err == nil {
		t.Fatal("restarted a bot whose connection is closing")
	}
}

// Solo mode with an engine whose thread count cannot be set (XBoard,
// homemade): the other bots' engines still drop to one thread each.
func TestThreadPoolSoloFixedEngine(t *testing.T) {
	p := &threadPool{}
	p.configure(true, 8)
	other1, other2 := &threadEngine{}, &threadEngine{}
	p.joinBot("a", other1)
	p.joinBot("b", other2)
	if other1.last() != 4 || other2.last() != 4 {
		t.Fatalf("sharing: %d and %d, want 4 and 4", other1.last(), other2.last())
	}
	p.setSolo("solo")
	solo := &threadEngine{fixed: true}
	p.joinBot("solo", solo)
	if other1.last() != 1 || other2.last() != 1 {
		t.Fatalf("solo game on: others have %d and %d threads, want 1 and 1", other1.last(), other2.last())
	}
	p.leave(solo)
	if other1.last() != 4 || other2.last() != 4 {
		t.Fatalf("solo game over: %d and %d, want 4 and 4", other1.last(), other2.last())
	}
}

// Lichess lists every game in progress when the event stream connects. A
// correspondence game waiting for the opponent gets no runner (and no
// engine) for that.
func TestWaitingCorrespondenceGameGetsNoRunner(t *testing.T) {
	b := New("b", &config.Config{}, NewHub())
	fakeRunning(b)
	b.startGame(context.Background(), "corr0001", true, false)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.games) != 0 {
		t.Fatal("a runner was started for a correspondence game that waits for the opponent")
	}
}
