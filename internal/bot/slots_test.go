package bot

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

type memStore struct {
	mu       sync.Mutex
	settings Settings
}

func (s *memStore) SaveBot(string, *config.Config) error     { return nil }
func (s *memStore) DeleteBot(string) error                   { return nil }
func (s *memStore) AppendHistory(string, GameRecord) error   { return nil }
func (s *memStore) LoadHistory(string) ([]GameRecord, error) { return nil, nil }
func (s *memStore) LoadSettings() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, nil
}
func (s *memStore) SaveSettings(v Settings) error {
	s.mu.Lock()
	s.settings = v
	s.mu.Unlock()
	return nil
}

func runtimeBot(t *testing.T, m *Manager, id string, concurrency int) *Bot {
	t.Helper()
	cfg := config.Default()
	cfg.Challenge.Concurrency = concurrency
	b, err := m.Add(id, cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	b.games = map[string]*gameRunner{}
	b.accepting = map[string]bool{}
	b.outgoing = map[string]*outgoingChallenge{}
	return b
}

// One bot playing fills a server limit of 1: another bot with room of its
// own must leave its queued challenge alone.
func TestServerGameLimitAcrossBots(t *testing.T) {
	st := &memStore{settings: Settings{MaxGames: 1}}
	m := NewManager(st)
	a := runtimeBot(t, m, "a", 2)
	b := runtimeBot(t, m, "b", 2)
	a.games["g1"] = &gameRunner{}
	b.queue = []*queuedChallenge{{c: &lichess.Challenge{ID: "c1"}, receivedAt: time.Now()}}

	b.acceptFromQueue(context.Background(), b.cfgSnapshot())
	if len(b.accepting) != 0 || len(b.queue) != 1 {
		t.Fatal("bot b accepted a challenge with the server limit reached")
	}
	if used, limit := m.GameSlots(); used != 1 || limit != 1 {
		t.Fatalf("GameSlots = %d/%d, want 1/1", used, limit)
	}

	// Raising the limit makes room; 0 removes it.
	if err := m.SetSettings(Settings{MaxGames: 2}); err != nil {
		t.Fatal(err)
	}
	if m.slots.full() {
		t.Fatal("full at 1/2")
	}
	if st.settings.MaxGames != 2 {
		t.Fatal("settings not saved")
	}
	if err := m.SetSettings(Settings{MaxGames: -1}); err == nil {
		t.Fatal("negative limit accepted")
	}
	_ = m.SetSettings(Settings{MaxGames: 0})
	a.games["g2"], a.games["g3"] = &gameRunner{}, &gameRunner{}
	if m.slots.full() {
		t.Fatal("limit 0 should mean no limit")
	}
}

// Bots racing to start games never start more than one at a time, so they
// cannot overshoot the limit before the games count.
func TestServerGameLimitRace(t *testing.T) {
	m := NewManager(&memStore{settings: Settings{MaxGames: 3}})
	var bots []*Bot
	for i := 0; i < 4; i++ {
		bots = append(bots, runtimeBot(t, m, fmt.Sprintf("b%d", i), 10))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	took := 0
	for i := 0; i < 40; i++ {
		b, id := bots[i%len(bots)], fmt.Sprintf("c%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.slots.take(func() bool {
				b.mu.Lock()
				defer b.mu.Unlock()
				b.accepting[id] = true
				return true
			}) {
				mu.Lock()
				took++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if took != 1 {
		t.Fatalf("%d games set to start at once, want 1", took)
	}
	if used, _ := m.GameSlots(); used != 0 {
		t.Fatalf("challenges took %d slots, want 0", used)
	}
}

// Lag samples from every bot come back merged in time order, capped.
func TestManagerLagSamples(t *testing.T) {
	m := NewManager(&memStore{})
	a := runtimeBot(t, m, "a", 1)
	b := runtimeBot(t, m, "b", 1)
	t0 := time.Now()
	for i := 0; i < 5; i++ {
		a.addLagSample(LagSample{Time: t0.Add(time.Duration(2*i) * time.Second), Bot: "a", LagMs: int64(i)})
		b.addLagSample(LagSample{Time: t0.Add(time.Duration(2*i+1) * time.Second), Bot: "b", LagMs: int64(10 + i)})
	}
	got := m.LagSamples(4)
	if len(got) != 4 || got[0].Bot != "a" || got[0].LagMs != 3 || got[1].LagMs != 13 || got[3].LagMs != 14 {
		t.Fatalf("got %+v", got)
	}
	for i := 0; i < lagHistory+10; i++ {
		a.addLagSample(LagSample{Time: t0, LagMs: int64(i)})
	}
	if s := a.LagSamples(); len(s) != lagHistory || s[len(s)-1].LagMs != lagHistory+9 {
		t.Fatalf("history kept %d, last %d", len(s), s[len(s)-1].LagMs)
	}
}

// A challenge being accepted holds back other accepts until its game starts;
// if the accept fails or the challenger cancels, that must end at once.
func TestAcceptInFlightReleased(t *testing.T) {
	m := NewManager(&memStore{settings: Settings{MaxGames: 2}})
	a := runtimeBot(t, m, "a", 2)
	b := runtimeBot(t, m, "b", 2)
	a.games["g1"] = &gameRunner{}
	try := func() bool {
		return b.slots.take(func() bool { return true })
	}

	a.accepting["c1"] = true
	if used, _ := m.GameSlots(); used != 1 {
		t.Fatalf("used %d, want 1: only the game counts", used)
	}
	if try() {
		t.Fatal("another bot took on a game while one was about to start")
	}
	a.acceptDone("c1", fmt.Errorf("lichess said no"))
	if !try() {
		t.Fatal("a failed accept still holds back other games")
	}

	a.accepting["c2"] = true
	a.handleEvent(context.Background(), &lichess.Event{Type: "challengeCanceled", Challenge: &lichess.Challenge{ID: "c2"}})
	if !try() {
		t.Fatal("a cancelled challenge still holds back other games")
	}
}

// A matchmaking challenge waiting for an answer takes no slot, so it is
// withdrawn once the slots fill up: accepted, it would go over the limit.
func TestWaitingChallengeWithdrawnWhenFull(t *testing.T) {
	var mu sync.Mutex
	var cancelled []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cancelled = append(cancelled, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	m := NewManager(&memStore{settings: Settings{MaxGames: 1}})
	a := runtimeBot(t, m, "a", 2)
	b := runtimeBot(t, m, "b", 2)
	b.client = lichess.New(srv.URL+"/", "t")
	b.outgoing["mm1"] = &outgoingChallenge{c: &lichess.Challenge{ID: "mm1"}, sentAt: time.Now()}
	b.outgoing["man"] = &outgoingChallenge{c: &lichess.Challenge{ID: "man"}, sentAt: time.Now(), manual: true}

	b.expireOutgoing(context.Background())
	if len(b.outgoing) != 2 {
		t.Fatal("withdrew a challenge while there was room")
	}
	a.games["g1"] = &gameRunner{}
	b.expireOutgoing(context.Background())
	if _, ok := b.outgoing["mm1"]; ok {
		t.Fatal("matchmaking challenge kept with the slots full")
	}
	if _, ok := b.outgoing["man"]; !ok {
		t.Fatal("a challenge sent by hand was withdrawn")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(cancelled) != 1 || cancelled[0] != "/api/challenge/mm1/cancel" {
		t.Fatalf("lichess got %v", cancelled)
	}
}

// Bots challenge independently. When one challenge's game takes the last
// free slot, every other bot's waiting challenge is cancelled right away;
// while a slot is still free they keep waiting.
func TestFirstAcceptedChallengeCancelsTheRest(t *testing.T) {
	var mu sync.Mutex
	var cancelled []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		cancelled = append(cancelled, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	got := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), cancelled...)
	}

	m := NewManager(&memStore{settings: Settings{MaxGames: 2}})
	var bots []*Bot
	for _, id := range []string{"a", "b", "c"} {
		b := runtimeBot(t, m, id, 2)
		b.client = lichess.New(srv.URL+"/", "t")
		b.ctx = context.Background()
		b.outgoing["mm-"+id] = &outgoingChallenge{c: &lichess.Challenge{ID: "mm-" + id}, sentAt: time.Now()}
		bots = append(bots, b)
	}
	a, b, c := bots[0], bots[1], bots[2]
	a.games["g0"] = &gameRunner{} // one slot of two taken already

	// a's challenge is accepted while a slot is still free: nothing else
	// would overshoot, but now the slots are full.
	a.mu.Lock()
	delete(a.outgoing, "mm-a")
	a.games["mm-a"] = &gameRunner{}
	a.mu.Unlock()
	a.withdrawWaiting()
	deadline := time.Now().Add(5 * time.Second)
	for len(got()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	want := map[string]bool{"/api/challenge/mm-b/cancel": true, "/api/challenge/mm-c/cancel": true}
	if g := got(); len(g) != 2 || !want[g[0]] || !want[g[1]] {
		t.Fatalf("lichess got %v, want b's and c's challenges cancelled", g)
	}
	for _, o := range []*Bot{b, c} {
		o.mu.Lock()
		n := len(o.outgoing)
		o.mu.Unlock()
		if n != 0 {
			t.Fatalf("bot %s still tracks %d challenges", o.id, n)
		}
	}
}

func TestChallengesKeptWhileSlotsFree(t *testing.T) {
	m := NewManager(&memStore{settings: Settings{MaxGames: 3}})
	a := runtimeBot(t, m, "a", 2)
	b := runtimeBot(t, m, "b", 2)
	a.ctx, b.ctx = context.Background(), context.Background()
	b.outgoing["mm-b"] = &outgoingChallenge{c: &lichess.Challenge{ID: "mm-b"}, sentAt: time.Now()}
	a.games["g1"] = &gameRunner{}
	a.withdrawWaiting()
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.outgoing) != 1 {
		t.Fatal("a challenge was withdrawn with a slot still free")
	}
}

func clockChallenge(id string, limit, inc int) *lichess.Challenge {
	return &lichess.Challenge{ID: id, TimeControl: lichess.TimeControl{Type: "clock", Limit: limit, Increment: inc}}
}

// One fast game at a time across the bots: the next waits in the queue while
// slower ones go ahead, unless the setting allows several.
func TestOneFastGameAtATime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	m := NewManager(&memStore{})
	a, b := runtimeBot(t, m, "a", 5), runtimeBot(t, m, "b", 5)
	b.client = lichess.New(srv.URL, "t")
	playing := &gameRunner{}
	playing.fast.Store(true)
	a.games["g1"] = playing
	queue := func() {
		b.queue = []*queuedChallenge{{c: clockChallenge("fast", 60, 0)}, {c: clockChallenge("slow", 60, 1)}}
	}
	queue()
	b.acceptFromQueue(context.Background(), b.cfgSnapshot())
	if !b.accepting["slow"] || b.accepting["fast"] || len(b.queue) != 1 {
		t.Fatalf("accepting %v with %d queued, want only the slower game", b.accepting, len(b.queue))
	}
	delete(b.accepting, "slow")

	// Fast challenges waiting for an answer are withdrawn, slower ones kept.
	b.outgoing["f"] = &outgoingChallenge{c: clockChallenge("f", 30, 0), sentAt: time.Now()}
	b.outgoing["s"] = &outgoingChallenge{c: clockChallenge("s", 180, 0), sentAt: time.Now()}
	b.expireOutgoing(context.Background())
	if b.outgoing["f"] != nil || b.outgoing["s"] == nil {
		t.Fatalf("left waiting: %v", b.outgoing)
	}

	// Matchmaking offers only slower games.
	cfg := b.cfgSnapshot()
	cfg.Matchmaking.ChallengeInitialTime, cfg.Matchmaking.ChallengeIncrement = []int{60}, []int{0}
	if err := newMatchmaker(b).challenge(context.Background(), cfg); err != nil {
		t.Fatalf("looked for an opponent for a second fast game: %v", err)
	}

	if err := m.SetSettings(Settings{ManyFastGames: true}); err != nil {
		t.Fatal(err)
	}
	queue()
	b.acceptFromQueue(context.Background(), b.cfgSnapshot())
	if !b.accepting["fast"] {
		t.Fatal("fast game refused with several allowed")
	}
	if !b.acceptingFast["fast"] {
		t.Fatal("not noted as a fast game")
	}
}
