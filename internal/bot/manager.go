package bot

import (
	"errors"
	"sort"
	"sync"
	"time"

	"shinkansen/internal/config"
)

// Persister is implemented by the store; kept as an interface to avoid an
// import cycle.
type Persister interface {
	SaveBot(id string, c *config.Config) error
	DeleteBot(id string) error
	AppendHistory(id string, r GameRecord) error
	LoadHistory(id string) ([]GameRecord, error)
	LoadSettings() (Settings, error)
	SaveSettings(Settings) error
}

type Manager struct {
	Hub   *Hub
	store Persister

	mu   sync.Mutex
	bots map[string]*Bot

	slots   *slots
	threads *threadPool

	settingsMu sync.Mutex
	settings   Settings
}

func NewManager(store Persister) *Manager {
	m := &Manager{Hub: NewHub(), store: store, bots: map[string]*Bot{}}
	m.slots = &slots{bots: m.List}
	m.threads = &threadPool{}
	if s, err := store.LoadSettings(); err == nil {
		s.MaxGames, s.Threads = max(s.MaxGames, 0), max(s.Threads, 0)
		m.settings = s
		m.slots.max = s.MaxGames
		m.threads.configure(s.ShareThreads, s.Threads)
	}
	return m
}

// Settings returns the server-wide settings.
func (m *Manager) Settings() Settings {
	m.settingsMu.Lock()
	defer m.settingsMu.Unlock()
	return m.settings
}

// SetSettings saves and applies server-wide settings. Lowering MaxGames
// below the games now running ends none of them: no new ones start until
// there is room. A change to thread sharing reaches the games being played
// too.
func (m *Manager) SetSettings(s Settings) error {
	if s.MaxGames < 0 {
		return errors.New("max games must be 0 (no limit) or more")
	}
	if s.Threads < 0 {
		return errors.New("threads must be 0 (one per CPU core) or more")
	}
	m.settingsMu.Lock()
	defer m.settingsMu.Unlock()
	if err := m.store.SaveSettings(s); err != nil {
		return err
	}
	m.settings = s
	m.slots.mu.Lock()
	m.slots.max = s.MaxGames
	m.slots.mu.Unlock()
	m.threads.configure(s.ShareThreads, s.Threads)
	m.Hub.Publish(Event{Kind: "settings", Time: time.Now()})
	return nil
}

// LagSamples returns the most recent move lag samples across all bots,
// oldest first, at most n.
func (m *Manager) LagSamples(n int) []LagSample {
	var all []LagSample
	for _, b := range m.List() {
		all = append(all, b.LagSamples()...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Time.Before(all[j].Time) })
	if len(all) > n {
		all = all[len(all)-n:]
	}
	return all
}

// GameSlots returns the game slots in use across all bots and the
// server-wide limit (0: none).
func (m *Manager) GameSlots() (used, max int) {
	return m.slots.usage()
}

func (m *Manager) Add(id string, cfg *config.Config, persist bool) (*Bot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bots[id]; ok {
		return nil, errors.New("a bot with that id already exists")
	}
	if persist {
		if err := m.store.SaveBot(id, cfg); err != nil {
			return nil, err
		}
	}
	b := New(id, cfg, m.Hub)
	b.slots = m.slots
	b.threads = m.threads
	b.OnGameFinished = func(r GameRecord) {
		if err := m.store.AppendHistory(id, r); err != nil {
			b.logf("warn", "saving history: %v", err)
		}
	}
	if hist, err := m.store.LoadHistory(id); err == nil {
		b.LoadHistory(hist)
	}
	m.bots[id] = b
	return b, nil
}

func (m *Manager) Get(id string) *Bot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bots[id]
}

func (m *Manager) List() []*Bot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Bot, 0, len(m.bots))
	for _, b := range m.bots {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

func (m *Manager) Update(id string, cfg *config.Config) error {
	b := m.Get(id)
	if b == nil {
		return errors.New("no such bot")
	}
	if err := m.store.SaveBot(id, cfg); err != nil {
		return err
	}
	b.SetConfig(cfg)
	return nil
}

func (m *Manager) Delete(id string) error {
	b := m.Get(id)
	if b == nil {
		return errors.New("no such bot")
	}
	if s := b.Status(); s != StatusStopped && s != StatusError {
		return errors.New("stop the bot before deleting it")
	}
	m.mu.Lock()
	delete(m.bots, id)
	m.mu.Unlock()
	return m.store.DeleteBot(id)
}

// StopAll stops every bot; graceful waits for games to finish.
func (m *Manager) StopAll(graceful bool) {
	for _, b := range m.List() {
		b.Stop(graceful)
	}
	for _, b := range m.List() {
		b.Wait()
	}
}
