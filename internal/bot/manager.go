package bot

import (
	"errors"
	"sort"
	"sync"

	"shinkansen/internal/config"
)

// Persister is implemented by the store; kept as an interface to avoid an
// import cycle.
type Persister interface {
	SaveBot(id string, c *config.Config) error
	DeleteBot(id string) error
	AppendHistory(id string, r GameRecord) error
	LoadHistory(id string) ([]GameRecord, error)
}

type Manager struct {
	Hub   *Hub
	store Persister

	mu   sync.Mutex
	bots map[string]*Bot
}

func NewManager(store Persister) *Manager {
	return &Manager{Hub: NewHub(), store: store, bots: map[string]*Bot{}}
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
