package bot

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// Joining arenas is retried after a refusal no sooner than this; a token
// without the tournament:write scope is retried after authRetry.
// detailGap spaces arena page reads; a var so tests can shorten it.
var detailGap = 2 * time.Second

const (
	arenaRetry      = 30 * time.Minute
	authRetry       = time.Hour
	arenaMinTimeOut = 3 * time.Minute  // don't join an arena ending sooner
	arenaRateWait   = 5 * time.Minute  // least pause after a 429
	teamsRefresh    = 30 * time.Minute // how long a team lookup is reused
)

// tourneys joins the bot's teams' Arena tournaments (config: tournaments).
type tourneys struct {
	b *Bot

	mu         sync.Mutex
	joined     map[string]joinedArena
	upcoming   map[string]joinedArena // every arena not over that the last checks listed
	listed     []string               // the teams the last check listed arenas of
	retryAt    map[string]time.Time   // arena id -> no join attempt before
	skipped    map[string]string      // arena id -> reason last logged
	details    map[string]*lichess.ArenaDetails
	left       map[string]bool // arenas left from the panel: never rejoined
	authUntil  time.Time       // token lacks tournament:write: wait
	rateUntil  time.Time       // lichess rate-limited us: wait
	lastCheck  time.Time
	lastDetail time.Time // last arena page read, for pacing
	// From the last check, for the status line.
	waiting  int      // running arenas held back for a free game slot
	skips    int      // arenas skipped
	nextSkip skipNote // soonest-starting skipped arena
	busy     bool
	status   string
	// The bot's own teams, looked up when tournaments.teams is empty.
	teams   []string
	teamsAt time.Time
	teamsOf string // username the lookup was for
}

type skipNote struct {
	name, reason string
	starts       time.Time
}

type joinedArena struct {
	a    lichess.Arena
	team string
}

func newTourneys(b *Bot) *tourneys {
	return &tourneys{b: b, joined: map[string]joinedArena{}, retryAt: map[string]time.Time{}, skipped: map[string]string{}, upcoming: map[string]joinedArena{}, details: map[string]*lichess.ArenaDetails{}, left: map[string]bool{}, status: "off"}
}

func (t *tourneys) setStatus(s string) {
	t.mu.Lock()
	t.status = s
	t.mu.Unlock()
}

// tick runs a check when one is due; called from the control loop.
func (t *tourneys) tick(ctx context.Context, cfg *config.Config) {
	// With auto_join off the teams' arenas are still listed, for the panel
	// and for joining by hand; nothing is joined.
	tc := cfg.Tournaments
	t.b.mu.Lock()
	paused := t.b.paused
	t.b.mu.Unlock()
	if paused != "" {
		if tc.AutoJoin {
			t.setStatus("paused: " + paused)
		}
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
	authWait, rateWait := now.Before(t.authUntil), now.Before(t.rateUntil)
	t.mu.Unlock()
	if authWait && cfg.Tournaments.AutoJoin {
		t.setStatus("waiting: the token lacks the tournament:write scope")
		return
	}
	if rateWait {
		t.setStatus("waiting: rate limited by lichess")
		return
	}
	t.mu.Lock()
	t.waiting, t.skips, t.nextSkip = 0, 0, skipNote{}
	t.mu.Unlock()
	teams, ok := t.teamList(ctx, cfg)
	if !ok {
		return
	}
	seen := map[string]bool{}
	for _, team := range teams {
		arenas, err := b.client.TeamArenas(ctx, team, 50)
		if err != nil {
			if ctx.Err() != nil || t.rateLimited(err) {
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
			if a.Status != lichess.ArenaFinished {
				t.mu.Lock()
				t.upcoming[a.ID] = joinedArena{a: a, team: team}
				t.mu.Unlock()
			}
			if !t.consider(ctx, cfg, team, &a) {
				b.publishState()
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
	for id := range t.left {
		if !seen[id] {
			delete(t.left, id)
		}
	}
	for id, u := range t.upcoming {
		if !seen[id] || u.a.Status == lichess.ArenaFinished {
			delete(t.upcoming, id)
		}
	}
	for id := range t.skipped {
		if !seen[id] {
			delete(t.skipped, id)
		}
	}
	t.listed = append([]string{}, teams...)
	t.mu.Unlock()
	t.forgetFinished(now)
	if cfg.Tournaments.AutoJoin {
		t.setStatus(t.summary())
	} else {
		t.setStatus("off")
	}
	b.publishState()
}

// refresh makes the next tick look the bot's teams up again and list their
// arenas, without waiting out the check period.
func (t *tourneys) refresh() {
	t.mu.Lock()
	t.teamsAt, t.lastCheck = time.Time{}, time.Time{}
	t.mu.Unlock()
}

// teamList gives the teams whose arenas to check: tournaments.teams when
// set, else every team the bot's account is in, looked up from lichess and
// reused for teamsRefresh. ok is false when checking should stop for now.
func (t *tourneys) teamList(ctx context.Context, cfg *config.Config) (teams []string, ok bool) {
	if len(cfg.Tournaments.Teams) > 0 {
		return cfg.Tournaments.Teams, true
	}
	b := t.b
	user := b.username()
	t.mu.Lock()
	cached, fresh := t.teams, t.teamsOf == user && time.Since(t.teamsAt) < teamsRefresh
	t.mu.Unlock()
	if fresh {
		return cached, true
	}
	if user == "" {
		t.setStatus("waiting: the bot's account is not known yet")
		return nil, false
	}
	list, err := b.client.UserTeams(ctx, user)
	if err != nil {
		if ctx.Err() != nil || t.rateLimited(err) {
			return nil, false
		}
		b.logf("warn", "tournaments: looking up the teams of %s: %v", user, err)
		if len(cached) > 0 {
			return cached, true
		}
		t.setStatus("waiting: could not look up the bot's teams")
		return nil, false
	}
	teams = make([]string, 0, len(list))
	for _, tm := range list {
		if tm.ID != "" {
			teams = append(teams, tm.ID)
		}
	}
	t.mu.Lock()
	changed := t.teamsOf != user || strings.Join(t.teams, ",") != strings.Join(teams, ",")
	t.teams, t.teamsAt, t.teamsOf = teams, time.Now(), user
	t.mu.Unlock()
	if changed {
		if len(teams) == 0 {
			b.logf("info", "tournaments: %s is not in any lichess team, so there are no team arenas to join", user)
		} else {
			b.logf("info", "tournaments: %s is in %d team%s: %s", user, len(teams), plural(len(teams)), strings.Join(teams, ", "))
		}
	}
	if len(teams) == 0 {
		t.setStatus("no teams: the bot is not a member of any lichess team")
		return nil, false
	}
	return teams, true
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
	left := t.left[a.ID]
	t.mu.Unlock()
	if joined || retry || left || a.Status == lichess.ArenaFinished || !cfg.Tournaments.AutoJoin {
		return true
	}
	skip := func(reason string) bool {
		t.mu.Lock()
		t.skips++
		if t.nextSkip.name == "" || a.Starts().Before(t.nextSkip.starts) {
			t.nextSkip = skipNote{name: a.FullName, reason: reason, starts: a.Starts()}
		}
		logIt := t.skipped[a.ID] != reason
		t.skipped[a.ID] = reason
		t.mu.Unlock()
		if logIt {
			b.logf("debug", "tournaments: not joining %s (%s): %s", a.FullName, a.ID, reason)
		}
		return true
	}
	// An empty arena has no one to pair the bot with; checked before the
	// arena page is read, and again each check until someone joins. Teams
	// in tournaments.join_empty_teams are the exception: there the bot may
	// be the first in.
	if a.NbPlayers == 0 && !contains(cfg.Tournaments.JoinEmptyTeams, strings.ToLower(team)) {
		return skip("no players have joined yet")
	}
	// The team arena list leaves out botsAllowed, the entry conditions and
	// whether the bot is already in: they come from the arena's own page,
	// read once per arena and paced so lichess doesn't rate-limit us.
	t.mu.Lock()
	d := t.details[a.ID]
	t.mu.Unlock()
	if d == nil {
		if !t.pace(ctx) {
			return false
		}
		var err error
		if d, err = b.client.ArenaInfo(ctx, a.ID); err != nil {
			if ctx.Err() != nil || t.rateLimited(err) {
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
		if d.Joined(b.username()) {
			// Joined earlier (another run, or by hand): track it so the
			// panel lists it and it can be left.
			t.mu.Lock()
			t.joined[a.ID] = joinedArena{a: *a, team: team}
			t.mu.Unlock()
			b.logf("info", "Already in arena %s of team %s: %s", a.FullName, team, arenaURL(b, a.ID))
			b.publishState()
			return true
		}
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
	quitting := b.quitting || b.paused != ""
	ownFull := b.activeCount() >= cfg.Challenge.Concurrency
	b.mu.Unlock()
	if quitting {
		return false
	}
	// An arena that has not started takes no game slot until lichess pairs
	// the bot, so it is joined now; a running one would pair the bot at once.
	// Arena games may go past the server-wide game limit (they count toward
	// it, holding back other games), but not past the bot's own concurrency
	// or a solo bot's one game.
	if a.Status == lichess.ArenaStarted && (ownFull || b.slots.soloFull()) {
		t.mu.Lock()
		t.waiting++
		t.skipped[a.ID] = "waiting for a free game slot"
		t.mu.Unlock()
		return true
	}
	battleTeam := ""
	if a.TeamBattle != nil {
		battleTeam = team
	}
	err := b.client.JoinArena(ctx, a.ID, battleTeam, a.Status == lichess.ArenaStarted)
	if err != nil {
		if t.rateLimited(err) {
			return false
		}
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
	delete(t.skipped, a.ID)
	t.mu.Unlock()
	when := "starts " + a.Starts().Format("Jan 2 15:04 MST")
	if a.Status == lichess.ArenaStarted {
		when = "in progress"
	}
	b.logf("info", "Joined arena %s of team %s, %s: %s", a.FullName, team, when, arenaURL(b, a.ID))
	b.publishState()
	return true
}

// pace spaces out arena page reads (detailGap apart); false if ctx ended.
func (t *tourneys) pace(ctx context.Context) bool {
	t.mu.Lock()
	wait := time.Until(t.lastDetail.Add(detailGap))
	t.lastDetail = time.Now().Add(max(wait, 0))
	t.mu.Unlock()
	if wait <= 0 {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

// rateLimited reports whether err is a lichess rate limit; if so every
// tournament request waits out the back-off (at least arenaRateWait).
func (t *tourneys) rateLimited(err error) bool {
	var he *lichess.HTTPError
	wait := time.Duration(0)
	switch {
	case errors.As(err, &he) && he.Status == 429:
		wait = he.RetryAfter
	case errors.Is(err, lichess.ErrRateLimited):
	default:
		return false
	}
	wait = max(wait, arenaRateWait)
	t.mu.Lock()
	t.rateUntil = time.Now().Add(wait)
	t.mu.Unlock()
	t.b.logf("warn", "tournaments: rate limited by lichess, checking again in %s", wait.Round(time.Second))
	t.setStatus("waiting: rate limited by lichess")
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
	case tc.JoinWithin > 0 && a.Starts().Sub(now) > time.Duration(tc.JoinWithin)*time.Minute:
		return fmt.Sprintf("starts in more than %d minutes (tournaments.join_within)", tc.JoinWithin)
	}
	if v := orStr(a.Variant.Key, "standard"); len(tc.Variants) > 0 && !contains(tc.Variants, v) {
		return fmt.Sprintf("variant %s is not in tournaments.variants", v)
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
	var parts []string
	if n := len(t.joined); n > 0 {
		parts = append(parts, fmt.Sprintf("in %d arena%s", n, plural(n)))
	}
	if t.waiting > 0 {
		parts = append(parts, fmt.Sprintf("%d running arena%s waiting for a free game slot", t.waiting, plural(t.waiting)))
	}
	if len(parts) == 0 {
		parts = append(parts, "no arenas to join")
	}
	if t.skips > 0 {
		note := fmt.Sprintf("%d skipped", t.skips)
		if t.nextSkip.name != "" {
			note += fmt.Sprintf(", next: %s (%s)", t.nextSkip.name, t.nextSkip.reason)
		}
		parts = append(parts, note)
	}
	return strings.Join(parts, "; ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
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

// upcomingViews lists every arena of the bot's teams that is not over,
// soonest first, and the teams they were listed for. auto is the bot's
// tournaments.auto_join (the caller holds b.mu, so it is not read here).
func (t *tourneys) upcomingViews(b *Bot, auto bool) ([]TournamentView, []string) {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []TournamentView{}
	add := func(j joinedArena, joined bool) {
		a := j.a
		if a.FinishesAt > 0 && now.After(a.Finishes()) {
			return
		}
		v := TournamentView{
			ID: a.ID, Name: a.FullName, Team: j.team, URL: arenaURL(b, a.ID), StartsAt: a.Starts(), FinishesAt: a.Finishes(),
			Joined: joined, Variant: orStr(a.Variant.Key, "standard"), Rated: a.Rated, Players: a.NbPlayers,
			Clock: strconv.FormatFloat(float64(a.Clock.Limit)/60, 'f', -1, 64) + "+" + strconv.Itoa(a.Clock.Increment),
		}
		switch {
		case joined:
		case t.left[a.ID]:
			v.Note = "left: auto-join will not rejoin it"
		case auto:
			v.Note = t.skipped[a.ID]
		}
		out = append(out, v)
	}
	for id, u := range t.upcoming {
		_, joined := t.joined[id]
		add(u, joined)
	}
	for id, j := range t.joined {
		if _, ok := t.upcoming[id]; !ok {
			add(j, true)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].StartsAt.Equal(out[k].StartsAt) {
			return out[i].StartsAt.Before(out[k].StartsAt)
		}
		return out[i].ID < out[k].ID
	})
	return out, append([]string{}, t.listed...)
}

// join enters one listed arena at the user's request. The auto-join rules
// are not applied: lichess alone decides whether the bot may enter.
func (t *tourneys) join(ctx context.Context, client *lichess.Client, id string) error {
	t.mu.Lock()
	u, ok := t.upcoming[id]
	_, in := t.joined[id]
	t.mu.Unlock()
	switch {
	case in:
		return fmt.Errorf("the bot is already in arena %s", id)
	case !ok:
		return fmt.Errorf("arena %s is not among the bot's teams' upcoming arenas", id)
	}
	battleTeam := ""
	if u.a.TeamBattle != nil {
		battleTeam = u.team
	}
	started := u.a.Status == lichess.ArenaStarted || !time.Now().Before(u.a.Starts())
	if err := client.JoinArena(ctx, id, battleTeam, started); err != nil {
		var he *lichess.HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return fmt.Errorf("lichess refused (HTTP %d): the API token needs the tournament:write scope, and the arena must admit this bot", he.Status)
		}
		return err
	}
	t.mu.Lock()
	t.joined[id] = u
	delete(t.left, id)
	delete(t.skipped, id)
	t.mu.Unlock()
	t.b.logf("info", "Joined arena %s of team %s by hand: %s", u.a.FullName, u.team, arenaURL(t.b, id))
	return nil
}

// leave withdraws from one joined arena at the user's request; auto-join
// will not join it again.
func (t *tourneys) leave(ctx context.Context, client *lichess.Client, id string) error {
	t.mu.Lock()
	j, ok := t.joined[id]
	wasLeft := t.left[id]
	t.left[id] = true // before withdrawing, so a check running now won't rejoin
	t.mu.Unlock()
	if !ok {
		if !wasLeft {
			t.mu.Lock()
			delete(t.left, id)
			t.mu.Unlock()
		}
		return fmt.Errorf("the bot is not in arena %s", id)
	}
	if err := client.WithdrawArena(ctx, id); err != nil {
		t.mu.Lock()
		delete(t.left, id)
		t.mu.Unlock()
		return err
	}
	t.mu.Lock()
	delete(t.joined, id)
	t.mu.Unlock()
	t.b.logf("info", "Left arena %s: %s", j.a.FullName, arenaURL(t.b, id))
	t.setStatus(t.summary())
	return nil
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
