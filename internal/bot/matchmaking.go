package bot

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// matchmaker challenges random online bots when the bot is idle,
// following lichess-bot's matchmaking section.
type matchmaker struct {
	b *Bot

	mu            sync.Mutex
	lastChallenge time.Time
	status        string
	busy          bool
	// Opponents to skip: coarse filter keys on username, fine filter on
	// username+game type. Value is when the block expires.
	blocked map[string]time.Time
	pending map[string]string // challenge id -> fine key
}

func newMatchmaker(b *Bot) *matchmaker {
	return &matchmaker{b: b, blocked: map[string]time.Time{}, pending: map[string]string{}, status: "idle"}
}

func (m *matchmaker) statusString() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *matchmaker) setStatus(s string) {
	m.mu.Lock()
	m.status = s
	m.mu.Unlock()
}

const minChallengeInterval = 60 * time.Second

func (m *matchmaker) tick(ctx context.Context, cfg *config.Config) {
	mc := cfg.Matchmaking
	if !mc.AllowMatchmaking {
		m.setStatus("disabled")
		return
	}
	b := m.b
	b.mu.Lock()
	paused := b.paused
	b.mu.Unlock()
	if paused != "" {
		m.setStatus("paused: " + paused)
		return
	}
	serverFull := b.slots.full()
	b.mu.Lock()
	// Arena games count toward the limits (busy, serverFull) but are not
	// waited for: the bot keeps challenging while it plays in an arena.
	nGames := 0
	for _, g := range b.games {
		if !g.arena {
			nGames++
		}
	}
	busy := b.activeCount() >= cfg.Challenge.Concurrency || len(b.queue) > 0 || b.starting()
	nOut := 0
	for _, o := range b.outgoing {
		if !o.manual {
			nOut++
		}
	}
	idleFor := time.Since(b.lastGameEnd)
	b.mu.Unlock()

	switch {
	case nOut > 0:
		m.setStatus("waiting for a challenge to be accepted")
		return
	case busy:
		m.setStatus("busy")
		return
	case serverFull:
		m.setStatus("busy: server-wide game limit reached")
		return
	case nGames > 0 && !mc.AllowDuringGames:
		m.setStatus("playing")
		return
	}
	wait := time.Duration(mc.ChallengeTimeout) * time.Minute
	if nGames == 0 && idleFor < wait {
		m.setStatus(fmt.Sprintf("next challenge in %s", (wait - idleFor).Round(time.Second)))
		return
	}
	// Lichess limits challenges per account: after a 429 this bot sends none
	// until it expires. Other bots have their own clients and carry on.
	if until := b.client.ChallengeLimitedUntil(); !until.IsZero() {
		m.setStatus("rate limited: next challenge in " + time.Until(until).Round(time.Second).String())
		return
	}
	m.mu.Lock()
	if m.busy || time.Since(m.lastChallenge) < minChallengeInterval {
		m.mu.Unlock()
		return
	}
	m.busy = true
	m.lastChallenge = time.Now()
	m.mu.Unlock()
	go func() {
		defer func() { m.mu.Lock(); m.busy = false; m.mu.Unlock() }()
		if err := m.challenge(ctx, cfg); err != nil {
			b.logf("warn", "matchmaking: %v", err)
			m.setStatus("error: " + err.Error())
		}
	}()
}

type gameType struct {
	variant string
	base    int
	inc     int
	days    int
	rated   bool
	perf    string
}

func (t gameType) key() string {
	return fmt.Sprintf("%s/%d+%d/%dd/%v", t.variant, t.base, t.inc, t.days, t.rated)
}

func (t gameType) fast() bool {
	return t.days == 0 && isFastClock(int64(t.base)*1000, int64(t.inc)*1000)
}

func (t gameType) String() string {
	mode := "casual"
	if t.rated {
		mode = "rated"
	}
	if t.days > 0 {
		return fmt.Sprintf("%s %s %d days", mode, t.variant, t.days)
	}
	return fmt.Sprintf("%s %s %s", mode, t.variant, formatClock(t.base, t.inc))
}

func speedOf(base, inc int) string {
	est := base + 40*inc
	switch {
	case est < 30:
		return "ultraBullet"
	case est < 180:
		return "bullet"
	case est < 480:
		return "blitz"
	case est < 1500:
		return "rapid"
	}
	return "classical"
}

func pickInt(xs []int) int {
	if len(xs) == 0 {
		return 0
	}
	return xs[rand.Intn(len(xs))]
}

func (m *matchmaker) chooseGameType(cfg *config.Config) gameType {
	mc := cfg.Matchmaking
	t := gameType{variant: mc.ChallengeVariant}
	if t.variant == "" || t.variant == "random" {
		pool := mc.RandomVariants
		if len(pool) == 0 {
			pool = cfg.Challenge.Variants
		}
		var vs []string
		for _, v := range pool {
			if v != "fromPosition" {
				vs = append(vs, v)
			}
		}
		if len(vs) == 0 {
			vs = []string{"standard"}
		}
		t.variant = vs[rand.Intn(len(vs))]
	}
	useDays := len(mc.ChallengeDays) > 0 && (len(mc.ChallengeInitialTime) == 0 || rand.Intn(2) == 0)
	if useDays {
		t.days = pickInt(mc.ChallengeDays)
		t.perf = "correspondence"
	} else {
		t.base = pickInt(mc.ChallengeInitialTime)
		t.inc = pickInt(mc.ChallengeIncrement)
		t.perf = speedOf(t.base, t.inc)
	}
	switch mc.ChallengeMode {
	case "rated":
		t.rated = true
	case "random":
		t.rated = rand.Intn(2) == 0
	}
	if t.variant != "standard" {
		t.perf = t.variant
	}
	return t
}

func (m *matchmaker) challenge(ctx context.Context, cfg *config.Config) error {
	b := m.b
	mc := cfg.Matchmaking
	t := m.chooseGameType(cfg)
	if b.slots.fastBusy() {
		// Only one fast game at a time: look for another kind to offer.
		for i := 0; i < 50 && t.fast(); i++ {
			t = m.chooseGameType(cfg)
		}
		if t.fast() {
			m.mu.Lock()
			m.lastChallenge = time.Time{} // none sent: try again as soon as it ends
			m.mu.Unlock()
			m.setStatus("waiting: a fast game is being played")
			return nil
		}
	}
	m.setStatus("looking for an opponent (" + t.String() + ")")

	bots, err := b.client.OnlineBots(lichess.Background(ctx), 200)
	if err != nil {
		return fmt.Errorf("listing online bots: %w", err)
	}
	me := strings.ToLower(b.username())
	b.mu.Lock()
	myRating := 1500
	if b.account != nil {
		if p, ok := b.account.Perfs[t.perf]; ok {
			myRating = p.Rating
		}
	}
	b.mu.Unlock()

	blockList := append([]string{}, mc.BlockList...)
	if mc.IncludeChallengeBlockList {
		blockList = append(blockList, cfg.Challenge.BlockList...)
	}
	m.mu.Lock()
	now := time.Now()
	for k, until := range m.blocked {
		if now.After(until) {
			delete(m.blocked, k)
		}
	}
	type cand struct {
		u      lichess.User
		rating int
	}
	var cands []cand
	for _, u := range bots {
		id := strings.ToLower(u.ID)
		if id == me || u.Disabled || contains(blockList, id) {
			continue
		}
		if u.TOSViolation && !mc.OpponentAllowTOSViolation {
			continue
		}
		if _, ok := m.blocked[id]; ok {
			continue
		}
		if _, ok := m.blocked[id+"|"+t.key()]; ok {
			continue
		}
		p, ok := u.Perfs[t.perf]
		r := 1500
		if ok {
			r = p.Rating
		}
		if r < mc.OpponentMinRating || (mc.OpponentMaxRating > 0 && r > mc.OpponentMaxRating) {
			continue
		}
		if d := mc.OpponentRatingDifference; d > 0 && (r-myRating > d || myRating-r > d) {
			continue
		}
		cands = append(cands, cand{u, r})
	}
	m.mu.Unlock()
	if len(cands) == 0 {
		m.setStatus("no suitable opponents online")
		return nil
	}

	// Weighted choice honouring rating_preference.
	weights := make([]float64, len(cands))
	total := 0.0
	for i, c := range cands {
		w := 1.0
		switch mc.RatingPreference {
		case "high":
			w = float64(max(c.rating-mc.OpponentMinRating, 0)+1) * float64(max(c.rating-mc.OpponentMinRating, 0)+1)
		case "low":
			hi := mc.OpponentMaxRating
			if hi == 0 {
				hi = 4000
			}
			w = float64(max(hi-c.rating, 0)+1) * float64(max(hi-c.rating, 0)+1)
		}
		weights[i] = w
		total += w
	}
	r := rand.Float64() * total
	pick := cands[len(cands)-1]
	for i, w := range weights {
		r -= w
		if r < 0 {
			pick = cands[i]
			break
		}
	}

	req := lichess.ChallengeRequest{
		Username: pick.u.Username, Rated: t.rated, Base: t.base, Inc: t.inc, Days: t.days,
		Color: "random", Variant: t.variant,
	}
	// An incoming challenge may have been accepted while we looked for an
	// opponent: check again and hold the slot while the request is in flight.
	reserved := b.slots.take(func() bool {
		if t.fast() && b.slots.fastBusyLocked() {
			return false
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.activeCount() >= cfg.Challenge.Concurrency || len(b.queue) > 0 || b.starting() || b.quitting || b.paused != "" {
			return false
		}
		b.mmReserving++
		return true
	})
	if !reserved {
		m.setStatus("busy")
		return nil
	}
	c, err := b.client.CreateChallenge(ctx, req)
	if err != nil {
		b.mu.Lock()
		b.mmReserving--
		b.mu.Unlock()
		if until := b.client.ChallengeLimitedUntil(); !until.IsZero() {
			// Our own rate limit, not the opponent's doing: don't block them.
			b.logf("warn", "Matchmaking: rate limited challenging %s; pausing challenges for %s", pick.u.Username, time.Until(until).Round(time.Second))
			m.setStatus("rate limited: next challenge in " + time.Until(until).Round(time.Second).String())
			return nil
		}
		m.mu.Lock()
		m.blocked[strings.ToLower(pick.u.ID)] = time.Now().Add(30 * time.Minute)
		m.mu.Unlock()
		return fmt.Errorf("challenging %s: %w", pick.u.Username, err)
	}
	m.mu.Lock()
	m.pending[c.ID] = strings.ToLower(pick.u.ID) + "|" + t.key()
	m.mu.Unlock()
	b.mu.Lock()
	b.mmReserving--
	b.countSent(c.ID, false)
	if _, started := b.games[c.ID]; !started {
		b.outgoing[c.ID] = &outgoingChallenge{c: c, sentAt: time.Now(), matchKey: t.key()}
	} else {
		b.countOutcome(c.ID, true) // accepted before we got here
	}
	b.mu.Unlock()
	b.logf("info", "Matchmaking: challenged %s (%d) to %s", pick.u.Username, pick.rating, t)
	m.setStatus("challenged " + pick.u.Username)
	b.publishState()
	return nil
}

// declined applies challenge_filter to an opponent's decline.
func (m *matchmaker) declined(c *lichess.Challenge) {
	cfg := m.b.cfgSnapshot()
	m.mu.Lock()
	defer m.mu.Unlock()
	fine := m.pending[c.ID]
	delete(m.pending, c.ID)
	user := ""
	if c.DestUser != nil {
		user = strings.ToLower(c.DestUser.ID)
	}
	if user == "" {
		return
	}
	switch cfg.Matchmaking.ChallengeFilter {
	case "coarse":
		m.blocked[user] = time.Now().Add(24 * time.Hour)
	case "fine":
		if fine != "" {
			m.blocked[fine] = time.Now().Add(24 * time.Hour)
		}
	default:
		// Generic "later"-style declines: leave that bot alone for a while.
		m.blocked[user] = time.Now().Add(30 * time.Minute)
	}
}

// withdrawn forgets a challenge we cancelled ourselves (no free slot): the
// opponent did nothing wrong, so unlike timedOut it blocks no one.
func (m *matchmaker) withdrawn(id string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	delete(m.pending, id)
	m.mu.Unlock()
}

func (m *matchmaker) timedOut(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if k, ok := m.pending[id]; ok {
		user := strings.SplitN(k, "|", 2)[0]
		m.blocked[user] = time.Now().Add(time.Hour)
		delete(m.pending, id)
	}
}
