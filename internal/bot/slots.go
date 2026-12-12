package bot

import "sync"

// Settings apply to the whole server: every bot shares them.
type Settings struct {
	// MaxGames caps games at once across all bots, to keep the machine from
	// being overloaded; 0 means no limit. A bot's own challenge.concurrency
	// still applies within it.
	MaxGames int `json:"max_games"`
	// ShareThreads splits the machine's threads between the engines of all
	// games being played: a lone game searches with every thread, two games
	// with half each, and so on. It overrides each engine's own Threads
	// option while on. Threads is how many to share; 0 means one per CPU
	// core.
	ShareThreads bool `json:"share_threads"`
	Threads      int  `json:"threads"`
}

// slots enforces Settings.MaxGames. Only games being played take a slot. A
// bot taking on a game (accepting a challenge, sending a matchmaking
// challenge, picking up a correspondence game) checks for room in one step
// under mu, and none does while another bot's game may be about to start
// (Bot.starting), so two bots cannot both take the last slot. Games lichess has already started (resumed
// after a restart, or a challenge sent by hand that was accepted) are never
// refused: they count toward the total, but are played.
//
// Lock order: slots.mu, then Manager.mu, then Bot.mu. Never call into slots
// while holding a bot's mu.
type slots struct {
	mu   sync.Mutex
	max  int
	bots func() []*Bot
}

// take runs claim if the server has a free slot and reports what it
// returned. claim does the bot's own checks and records the claim (it locks
// the bot's mu itself). A nil slots has no server-wide limit.
func (s *slots) take(claim func() bool) bool {
	if s == nil {
		return claim()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fullLocked() || s.startingLocked() {
		return false
	}
	return claim()
}

// startingLocked reports whether any bot has a game about to start.
func (s *slots) startingLocked() bool {
	for _, b := range s.bots() {
		b.mu.Lock()
		st := b.starting()
		b.mu.Unlock()
		if st {
			return true
		}
	}
	return false
}

// full reports whether the server-wide limit is reached.
func (s *slots) full() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fullLocked()
}

func (s *slots) fullLocked() bool {
	return s.max > 0 && s.usedLocked() >= s.max
}

// usedLocked counts games being played across all bots (see activeCount).
func (s *slots) usedLocked() int {
	n := 0
	for _, b := range s.bots() {
		b.mu.Lock()
		n += b.activeCount()
		b.mu.Unlock()
	}
	return n
}

// usage returns the slots in use and the limit (0: none).
func (s *slots) usage() (used, max int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usedLocked(), s.max
}
