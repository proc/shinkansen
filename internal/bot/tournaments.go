package bot

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// Joining arenas is retried after a refusal no sooner than this; a token
// without the tournament:write scope is retried after authRetry.
const (
	arenaRetry      = 30 * time.Minute
	authRetry       = time.Hour
	arenaMinTimeOut = 3 * time.Minute // don't join an arena ending sooner
)

// tourneys joins the bot's teams' Arena tournaments (config: tournaments).
type tourneys struct {
	b *Bot

	mu        sync.Mutex
	joined    map[string]joinedArena
	retryAt   map[string]time.Time // arena id -> no join attempt before
	skipped   map[string]string    // arena id -> reason last logged
	details   map[string]*lichess.ArenaDetails
	authUntil time.Time // token lacks tournament:write: wait
	lastCheck time.Time
	busy      bool
	status    string
}

type joinedArena struct {
	a    lichess.Arena
	team string
}

func newTourneys(b *Bot) *tourneys {
	return &tourneys{b: b, joined: map[string]joinedArena{}, retryAt: map[string]time.Time{}, skipped: map[string]string{}, details: map[string]*lichess.ArenaDetails{}, status: "off"}
}

func (t *tourneys) setStatus(s string) {
	t.mu.Lock()
	t.status = s
	t.mu.Unlock()
}

// tick runs a check when one is due; called from the control loop.
func (t *tourneys) tick(ctx context.Context, cfg *config.Config) {
	tc := cfg.Tournaments
	if !tc.AutoJoin || len(tc.Teams) == 0 {
		t.setStatus("off")
		return
	}
	t.mu.Lock()
	if t.busy || time.Since(t.lastCheck) < time.Duration(tc.CheckPeriod)*time.Second {
		t.mu.Unlock()
		return
	}
	t.busy, t.lastCheck = true, time.Now()
	t.mu.Unlock()
	go func() {
		defer func() { t.mu.Lock(); t.busy = false; t.mu.Unlock() }()
		t.check(ctx, cfg)
	}()
}

// check lists each team's arenas and joins those the bot may play in.
func (t *tourneys) check(ctx context.Context, cfg *config.Config) {
	b := t.b
	now := time.Now()
	t.mu.Lock()
	authWait := now.Before(t.authUntil)
	t.mu.Unlock()
	if authWait {
		t.setStatus("waiting: the token lacks the tournament:write scope")
		return
	}
	seen := map[string]bool{}
	for _, team := range cfg.Tournaments.Teams {
		arenas, err := b.client.TeamArenas(ctx, team, 50)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.logf("warn", "tournaments: listing team %s arenas: %v", team, err)
			continue
		}
		for i := range arenas {
			a := arenas[i]
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			if !t.consider(ctx, cfg, team, &a) {
				return // stop for now (auth failure or shutting down)
			}
		}
	}
	t.mu.Lock()
	for id := range t.details {
		if !seen[id] {
			delete(t.details, id)
		}
	}
	t.mu.Unlock()
	t.forgetFinished(now)
	t.setStatus(t.summary())
}

// consider joins arena a if it qualifies. It returns false when checking
// should stop for now.
func (t *tourneys) consider(ctx context.Context, cfg *config.Config, team string, a *lichess.Arena) bool {
	b := t.b
	t.mu.Lock()
	_, joined := t.joined[a.ID]
	if joined {
		t.joined[a.ID] = joinedArena{a: *a, team: t.joined[a.ID].team}
	}
	retry := time.Now().Before(t.retryAt[a.ID])
	t.mu.Unlock()
	if joined || retry || a.Status == lichess.ArenaFinished {
		return true
	}
	skip := func(reason string) bool {
		t.mu.Lock()
		logIt := t.skipped[a.ID] != reason
		t.skipped[a.ID] = reason
		t.mu.Unlock()
		if logIt {
			b.logf("debug", "tournaments: not joining %s (%s): %s", a.FullName, a.ID, reason)
		}
		return true
	}
	// The team arena list leaves out botsAllowed and the entry conditions:
	// they come from the arena's own page, fetched once for arenas that
	// pass every other rule.
	t.mu.Lock()
	d := t.details[a.ID]
	t.mu.Unlock()
	if d == nil {
		probe := *a
		probe.BotsAllowed = true
		if reason := arenaSkipReason(cfg, &probe, time.Now()); reason != "" {
			return skip(reason)
		}
		var err error
		if d, err = b.client.ArenaInfo(ctx, a.ID); err != nil {
			if ctx.Err() != nil {
				return false
			}
			t.mu.Lock()
			t.retryAt[a.ID] = time.Now().Add(arenaRetry)
			t.mu.Unlock()
			b.logf("warn", "tournaments: reading %s: %v", arenaURL(b, a.ID), err)
			return true
		}
		t.mu.Lock()
		t.details[a.ID] = d
		t.mu.Unlock()
	}
	a.BotsAllowed = d.BotsAllowed
	a.Private = a.Private || d.Private
	if reason := arenaSkipReason(cfg, a, time.Now()); reason != "" {
		return skip(reason)
	}
	if refused := d.Refusals(); len(refused) > 0 {
		return skip("entry conditions not met: " + strings.Join(refused, "; "))
	}
	// No free slot: leave it for a later check rather than overload.
	b.mu.Lock()
	quitting := b.quitting
	ownFull := b.activeCount() >= cfg.Challenge.Concurrency
	b.mu.Unlock()
	if quitting {
		return false
	}
	if ownFull || b.slots.full() {
		return true
	}
	battleTeam := ""
	if a.TeamBattle != nil {
		battleTeam = team
	}
	err := b.client.JoinArena(ctx, a.ID, battleTeam, a.Status == lichess.ArenaStarted)
	if err != nil {
		var he *lichess.HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			t.mu.Lock()
			t.authUntil = time.Now().Add(authRetry)
			t.mu.Unlock()
			b.logf("warn", "tournaments: lichess refused to let the bot join arenas (HTTP %d). The API token needs the tournament:write scope as well as bot:play: create a new token with both and set it in the bot's Settings tab", he.Status)
			t.setStatus("waiting: the token lacks the tournament:write scope")
			return false
		}
		t.mu.Lock()
		t.retryAt[a.ID] = time.Now().Add(arenaRetry)
		t.mu.Unlock()
		b.logf("warn", "tournaments: could not join %s (%s): %v", a.FullName, arenaURL(b, a.ID), err)
		return ctx.Err() == nil
	}
	t.mu.Lock()
	t.joined[a.ID] = joinedArena{a: *a, team: team}
	t.mu.Unlock()
	when := "starts " + a.Starts().Format("Jan 2 15:04 MST")
	if a.Status == lichess.ArenaStarted {
		when = "in progress"
	}
	b.logf("info", "Joined arena %s of team %s, %s: %s", a.FullName, team, when, arenaURL(b, a.ID))
	b.publishState()
	return true
}

// arenaSkipReason says why the bot should not join a, or "".
func arenaSkipReason(cfg *config.Config, a *lichess.Arena, now time.Time) string {
	tc, cc := cfg.Tournaments, cfg.Challenge
	switch {
	case !a.BotsAllowed:
		return "bots are not allowed"
	case a.Private:
		return "needs a password"
	case a.Status == lichess.ArenaStarted && !tc.JoinStarted:
		return "already started"
	case a.FinishesAt > 0 && a.Finishes().Sub(now) < arenaMinTimeOut:
		return "about to finish"
	}
	if !tc.MatchChallengeSettings {
		return ""
	}
	base, inc := a.Clock.Limit, a.Clock.Increment
	speed := speedOf(base, inc)
	mode := "casual"
	if a.Rated {
		mode = "rated"
	}
	switch v := orStr(a.Variant.Key, "standard"); {
	case !contains(cc.Variants, v):
		return fmt.Sprintf("variant %s is not in challenge.variants", v)
	case !contains(cc.TimeControls, speed):
		return fmt.Sprintf("%s is not in challenge.time_controls", speed)
	case !contains(cc.Modes, mode):
		return fmt.Sprintf("%s games are not in challenge.modes", mode)
	case base > cc.MaxBase:
		return fmt.Sprintf("base time %ds is over challenge.max_base", base)
	case base < cc.MinBase:
		return fmt.Sprintf("base time %ds is under challenge.min_base", base)
	case inc > cc.MaxIncrement:
		return fmt.Sprintf("increment %ds is over challenge.max_increment", inc)
	case inc < cc.MinIncrement:
		return fmt.Sprintf("increment %ds is under challenge.min_increment", inc)
	case cc.BulletRequiresIncrement && (speed == "bullet" || speed == "ultraBullet") && inc == 0:
		return "bullet without increment (challenge.bullet_requires_increment)"
	}
	return ""
}

// forgetFinished drops arenas that are over from what the bot tracks.
func (t *tourneys) forgetFinished(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, j := range t.joined {
		if j.a.Status == lichess.ArenaFinished || (j.a.FinishesAt > 0 && now.After(j.a.Finishes())) {
			delete(t.joined, id)
		}
	}
	for id, until := range t.retryAt {
		if now.After(until) {
			delete(t.retryAt, id)
		}
	}
}

// inPlay reports whether a joined arena is running now: matchmaking waits
// so the bot is free when lichess pairs it.
func (t *tourneys) inPlay(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, j := range t.joined {
		if !now.Before(j.a.Starts()) && now.Before(j.a.Finishes()) {
			return true
		}
	}
	return false
}

func (t *tourneys) summary() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.joined) == 0 {
		return "no arenas to join"
	}
	return fmt.Sprintf("in %d arena%s", len(t.joined), map[bool]string{true: "", false: "s"}[len(t.joined) == 1])
}

// views lists joined arenas for the panel, soonest first.
func (t *tourneys) views(b *Bot) []TournamentView {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []TournamentView{}
	for _, j := range t.joined {
		out = append(out, TournamentView{
			ID: j.a.ID, Name: j.a.FullName, Team: j.team, URL: arenaURL(b, j.a.ID),
			StartsAt: j.a.Starts(), FinishesAt: j.a.Finishes(),
		})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].StartsAt.Before(out[k].StartsAt) })
	return out
}

// withdrawAll leaves every joined arena (bot stopping).
func (t *tourneys) withdrawAll(client *lichess.Client) {
	t.mu.Lock()
	ids := make([]string, 0, len(t.joined))
	for id := range t.joined {
		ids = append(ids, id)
	}
	t.joined = map[string]joinedArena{}
	t.mu.Unlock()
	if len(ids) == 0 || client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, id := range ids {
		if err := client.WithdrawArena(ctx, id); err != nil {
			t.b.logf("warn", "tournaments: withdrawing from %s: %v", id, err)
		} else {
			t.b.logf("info", "Withdrew from arena %s", arenaURL(t.b, id))
		}
	}
}

func arenaURL(b *Bot, id string) string {
	base := "https://lichess.org"
	if b.client != nil {
		if u := strings.TrimRight(b.client.BaseURL(), "/"); u != "" {
			base = u
		}
	}
	return base + "/tournament/" + id
}
