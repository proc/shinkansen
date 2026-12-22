package bot

import (
	"errors"
	"fmt"
	"sort"
	"strings"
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

	// Solo mode: one bot gets the machine (see Solo).
	soloMu sync.Mutex
	solo   string
	soloSt *soloState
}

func NewManager(store Persister) *Manager {
	m := &Manager{Hub: NewHub(), store: store, bots: map[string]*Bot{}}
	m.slots = &slots{bots: m.List}
	m.threads = &threadPool{}
	if s, err := store.LoadSettings(); err == nil {
		s.MaxGames, s.Threads = max(s.MaxGames, 0), max(s.Threads, 0)
		m.settings = s
		m.slots.max, m.slots.manyFast = s.MaxGames, s.ManyFastGames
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
	m.slots.max, m.slots.manyFast = s.MaxGames, s.ManyFastGames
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
	b.lossSaver, b.settings, b.soloBot = m.store, m.Settings, m.SoloBot
	b.OnGameFinished = func(r GameRecord) {
		if err := m.store.AppendHistory(id, r); err != nil {
			b.logf("warn", "saving history: %v", err)
		}
	}
	if hist, err := m.store.LoadHistory(id); err == nil {
		b.LoadHistory(hist)
	}
	if cs, ok := m.store.(ChallengeStatsStore); ok {
		if s, err := cs.LoadChallengeStats(id); err == nil {
			b.LoadChallengeStats(s)
		}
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
	m.EndSolo(id)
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

// SoloBot returns the bot playing solo, or "".
func (m *Manager) SoloBot() string {
	m.soloMu.Lock()
	defer m.soloMu.Unlock()
	return m.solo
}

// soloState is what solo mode changed, to put back when it ends.
type soloState struct {
	paused  []*Bot // bots it paused
	hashKey string // the solo bot's UCI hash option ("": left alone)
	hashSet int    // the size solo mode set
	hashWas any    // the value before (nil: none was set)
}

// Solo gives one bot the whole machine until EndSolo:
//
//   - every other running bot is paused (SetPaused): it takes no new games,
//     and plays the ones it has to the end, untouched apart from its engine
//     threads;
//   - the server takes one game at a time, whatever max games says;
//   - the solo bot's engines get every thread but one for each other game
//     still being played;
//   - its UCI hash is set to 1024, 2048 or 3072 MB, as much as the free
//     memory allows, saved to its config (taking effect from its next
//     game).
//
// The solo bot is started if it was stopped. Solo on the bot that already
// has it ends solo mode; on another bot, moves it there.
func (m *Manager) Solo(id string) error {
	b := m.Get(id)
	if b == nil {
		return errors.New("no such bot")
	}
	prev := m.SoloBot()
	if prev == id {
		m.EndSolo(id)
		return nil
	}
	if st := b.Status(); st == StatusStopping {
		// Finishing its games before stopping: cancel the stop. A forced stop
		// cannot be.
		if err := b.Start(); err != nil {
			return errors.New("the bot is stopping; wait for it to stop, then try again")
		}
	}
	cfg := b.Config()
	if cfg.Token == "" {
		return errors.New("no lichess API token configured")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if prev != "" {
		m.EndSolo(prev)
	}

	st := &soloState{}
	if cfg.Engine.Protocol == "" || cfg.Engine.Protocol == "uci" {
		avail, known := availableMemory()
		hash := soloHashMB(avail, known, cfg.Challenge.Concurrency)
		key := "Hash"
		for k := range cfg.Engine.UCIOptions {
			if strings.EqualFold(k, "hash") {
				key = k
			}
		}
		if cfg.Engine.UCIOptions == nil {
			cfg.Engine.UCIOptions = map[string]any{}
		}
		st.hashKey, st.hashSet, st.hashWas = key, hash, cfg.Engine.UCIOptions[key]
		cfg.Engine.UCIOptions[key] = hash
		if err := m.Update(id, cfg); err != nil {
			return fmt.Errorf("saving the hash size: %w", err)
		}
		free := "unknown"
		if known {
			free = fmt.Sprintf("%.1f GB", float64(avail)/(1<<30))
		}
		b.logf("info", "Playing solo: one game at a time, every thread, hash %d MB (memory free: %s; from the next game)", hash, free)
	}

	m.soloMu.Lock()
	m.solo, m.soloSt = id, st
	m.soloMu.Unlock()
	m.slots.setSolo(true)
	m.threads.setSolo(id)
	for _, o := range m.List() {
		if o.id != id {
			if s := o.Status(); s == StatusRunning || s == StatusStarting {
				st.paused = append(st.paused, o)
				o.SetPaused(id + " is playing solo")
			}
		}
	}
	if s := b.Status(); s == StatusStopped || s == StatusError {
		if err := b.Start(); err != nil {
			m.EndSolo(id)
			return err
		}
	}
	m.Hub.Publish(Event{Kind: "settings", Time: time.Now()})
	return nil
}

// EndSolo ends solo mode if bot id has it, and puts everything back: the
// paused bots take games again, the server's game limit and thread sharing
// are the settings' again, and the solo bot's hash is what it was (unless
// it was changed meanwhile).
func (m *Manager) EndSolo(id string) {
	m.soloMu.Lock()
	if m.solo == "" || m.solo != id {
		m.soloMu.Unlock()
		return
	}
	st := m.soloSt
	m.solo, m.soloSt = "", nil
	m.soloMu.Unlock()
	m.slots.setSolo(false)
	m.threads.setSolo("")
	for _, o := range st.paused {
		o.SetPaused("")
	}
	if b := m.Get(id); b != nil && st.hashKey != "" {
		cfg := b.Config()
		if cur, ok := cfg.Engine.UCIOptions[st.hashKey]; ok && fmt.Sprint(cur) == fmt.Sprint(st.hashSet) {
			if st.hashWas == nil {
				delete(cfg.Engine.UCIOptions, st.hashKey)
			} else {
				cfg.Engine.UCIOptions[st.hashKey] = st.hashWas
			}
			if err := m.Update(id, cfg); err != nil {
				b.logf("warn", "Restoring the hash size after solo: %v", err)
			} else {
				b.logf("info", "Solo ended: hash back to %v", orDefault(st.hashWas))
			}
		}
	}
	m.Hub.Publish(Event{Kind: "settings", Time: time.Now()})
}

func orDefault(v any) any {
	if v == nil {
		return "the engine's default"
	}
	return fmt.Sprint(v, " MB")
}
