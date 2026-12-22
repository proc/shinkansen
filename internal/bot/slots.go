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
	// ManyFastGames lets the bots play several fast games (isFastClock) at
	// once. Off by default: lichess takes one request per 300 ms from the
	// whole server once moves come fast, so two such games run each other's
	// clocks down.
	ManyFastGames bool `json:"many_fast_games"`
}

// slots enforces Settings.MaxGames. Only games being played take a slot. A
// bot taking on a game (accepting a challenge, sending a matchmaking
// challenge, picking up a correspondence game) checks for room in one step
// under mu, and none does while another bot's game may be about to start
// (Bot.starting), so two bots cannot both take the last slot. Games lichess has already started (resumed
// after a restart, or a challenge sent by hand that was accepted) are never
// refused: they count toward the total, but are played. Arena games are let
// through too: a bot joins a running arena even with the server full.
//
// Lock order: slots.mu, then Manager.mu, then Bot.mu. Never call into slots
// while holding a bot's mu.
type slots struct {
	mu   sync.Mutex
	max  int
	bots func() []*Bot
	// solo caps the server at one game while a bot plays solo (Manager.Solo),
	// whatever max says. Games of paused bots, running from before, play on
	// beside it and do not count: the usage can read 3/1.
	solo bool
	// manyFast lifts the limit of one fast game (Settings.ManyFastGames).
	// Like max, that limit lets through games lichess has already started,
	// arena games and challenges sent or accepted by hand.
	manyFast bool
}

// fastBusy reports whether a fast game is being played and no other may be
// taken on.
func (s *slots) fastBusy() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fastBusyLocked()
}

// fastBusyLocked is fastBusy for a claim run by take. Call it without
// holding a bot's mu.
func (s *slots) fastBusyLocked() bool {
	if s == nil || s.manyFast {
		return false
	}
	for _, b := range s.bots() {
		b.mu.Lock()
		for _, g := range b.games {
			if g.fast.Load() {
				b.mu.Unlock()
				return true
			}
		}
		b.mu.Unlock()
	}
	return false
}

// limitLocked is the limit in force (0: none).
func (s *slots) limitLocked() int {
	if s.solo {
		return 1
	}
	return s.max
}

// setSolo turns the one-game solo limit on or off.
func (s *slots) setSolo(on bool) {
	s.mu.Lock()
	s.solo = on
	s.mu.Unlock()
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

// soloFull reports whether solo mode's one-game limit is reached. Arena
// games ignore the server-wide limit (MaxGames) but not this one.
func (s *slots) soloFull() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.solo && s.fullLocked()
}

func (s *slots) fullLocked() bool {
	limit := s.limitLocked()
	if limit <= 0 {
		return false
	}
	if s.solo {
		return s.countLocked(false) >= limit
	}
	return s.usedLocked() >= limit
}

// usedLocked counts games being played across all bots (see activeCount).
func (s *slots) usedLocked() int { return s.countLocked(true) }

// countLocked counts games being played, those of paused bots only if
// withPaused.
func (s *slots) countLocked(withPaused bool) int {
	n := 0
	for _, b := range s.bots() {
		b.mu.Lock()
		if withPaused || b.paused == "" {
			n += b.activeCount()
		}
		b.mu.Unlock()
	}
	return n
}

// usage returns the slots in use and the limit in force (0: none).
func (s *slots) usage() (used, max int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usedLocked(), s.limitLocked()
}
