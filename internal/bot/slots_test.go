package bot

import (
	"context"
	"fmt"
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

// Bots racing for the last slots never take more than the limit.
func TestServerGameLimitRace(t *testing.T) {
	m := NewManager(&memStore{settings: Settings{MaxGames: 3}})
	var bots []*Bot
	for i := 0; i < 4; i++ {
		bots = append(bots, runtimeBot(t, m, fmt.Sprintf("b%d", i), 10))
	}
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		b, id := bots[i%len(bots)], fmt.Sprintf("c%d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.slots.take(func() bool {
				b.mu.Lock()
				defer b.mu.Unlock()
				b.accepting[id] = true
				return true
			})
		}()
	}
	wg.Wait()
	if used, _ := m.GameSlots(); used != 3 {
		t.Fatalf("%d slots taken, limit 3", used)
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
