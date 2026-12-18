package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

func arenaJSON(id string, status int, botsAllowed bool, variant string, limit, inc int, rated bool, startIn time.Duration, extra string) string {
	start := time.Now().Add(startIn)
	return fmt.Sprintf(`{"id":%q,"fullName":"Arena %s","status":%d,"startsAt":%d,"finishesAt":%d,"minutes":60,
		"clock":{"limit":%d,"increment":%d},"variant":{"key":%q,"short":"x","name":"x"},"rated":%v,"botsAllowed":%v,
		"nbPlayers":3,"createdBy":"someone","system":"arena","perf":{"key":"blitz","name":"Blitz"}%s}`,
		id, id, status, start.UnixMilli(), start.Add(time.Hour).UnixMilli(), limit, inc, variant, rated, botsAllowed, extra)
}

func tournamentConfig() *config.Config {
	cfg := config.Default()
	cfg.Tournaments.AutoJoin = true
	cfg.Tournaments.Teams = []string{"bots"}
	cfg.Tournaments.JoinWithin = 180
	return cfg
}

func TestArenaSkipReason(t *testing.T) {
	cfg := tournamentConfig()
	now := time.Now()
	parse := func(s string) *lichess.Arena {
		var a lichess.Arena
		if err := json.Unmarshal([]byte(s), &a); err != nil {
			t.Fatal(err)
		}
		return &a
	}
	cases := []struct {
		arena, want string
	}{
		{arenaJSON("ok", 10, true, "standard", 180, 2, true, time.Hour, ""), ""},
		{arenaJSON("nobots", 10, false, "standard", 180, 2, true, time.Hour, ""), "bots are not allowed"},
		{arenaJSON("priv", 10, true, "standard", 180, 2, true, time.Hour, `,"private":true`), "needs a password"},
		{arenaJSON("var", 10, true, "atomic", 180, 2, true, time.Hour, ""), "variant atomic"},
		{arenaJSON("slow", 10, true, "standard", 3600, 0, true, time.Hour, ""), "over challenge.max_base"},
		{arenaJSON("ending", 20, true, "standard", 180, 2, true, -58*time.Minute, ""), "about to finish"},
		{arenaJSON("running", 20, true, "standard", 180, 2, true, -10*time.Minute, ""), ""},
		{arenaJSON("later", 10, true, "standard", 180, 2, true, 5*time.Hour, ""), "tournaments.join_within"},
	}
	for _, c := range cases {
		got := arenaSkipReason(cfg, parse(c.arena), now)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: reason %q, want %q", c.arena[:16], got, c.want)
		}
	}
	cfg.Tournaments.JoinWithin = 0
	if got := arenaSkipReason(cfg, parse(cases[7].arena), now); got != "" {
		t.Errorf("join_within 0 should not limit: %q", got)
	}
	cfg.Tournaments.JoinStarted = false
	if got := arenaSkipReason(cfg, parse(cases[6].arena), now); got != "already started" {
		t.Errorf("join_started off: %q", got)
	}
	// Not matching challenge settings: only the hard rules apply.
	cfg.Tournaments.MatchChallengeSettings = false
	if got := arenaSkipReason(cfg, parse(cases[3].arena), now); got != "" {
		t.Errorf("variant filter applied with match_challenge_settings off: %q", got)
	}
	// tournaments.variants applies on its own, whatever the challenge settings.
	cfg.Tournaments.Variants = []string{"standard", "chess960"}
	if got := arenaSkipReason(cfg, parse(cases[3].arena), now); !strings.Contains(got, "tournaments.variants") {
		t.Errorf("atomic arena with variants [standard chess960]: %q", got)
	}
	if got := arenaSkipReason(cfg, parse(cases[6].arena), now); got != "already started" {
		t.Errorf("standard arena with variants [standard chess960]: %q", got)
	}
	cfg.Tournaments.JoinStarted = true
	for _, v := range []string{"standard", "chess960"} {
		if got := arenaSkipReason(cfg, parse(arenaJSON("v", 10, true, v, 180, 2, true, time.Hour, "")), now); got != "" {
			t.Errorf("%s arena with variants [standard chess960]: %q", v, got)
		}
	}
	// Both filters on: the arena's variant must pass each.
	cfg.Tournaments.MatchChallengeSettings = true
	if got := arenaSkipReason(cfg, parse(arenaJSON("v", 10, true, "chess960", 180, 2, true, time.Hour, "")), now); !strings.Contains(got, "challenge.variants") {
		t.Errorf("chess960 arena, not in challenge.variants: %q", got)
	}
}

// fakeArenas serves a team's arenas and records joins.
type fakeArenas struct {
	mu           sync.Mutex
	arenas       []string
	joins        []string // "id team pairMeAsap"
	refuse       int      // HTTP status for joins, 0 = accept
	limitDetails bool     // answer detail reads with 429
	listed       int
	details      int
	// arena ids whose entry conditions the bot fails
	notMember map[string]bool
	// arena ids the bot is already in
	member  map[string]bool
	withdrw []string
	// teams lichess reports the bot ("mybot") is in
	teams       []string
	teamLookups int
	teamJoins   []string // "team message password"
}

func (f *fakeArenas) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	// One pattern for /api/team/of/{user} and /api/team/{team}/arena: the
	// mux refuses the two as overlapping.
	mux.HandleFunc("GET /api/team/{a}/{b}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("a") == "of" {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.teamLookups++
			out := []map[string]string{}
			if r.PathValue("b") == "mybot" {
				for _, id := range f.teams {
					out = append(out, map[string]string{"id": id, "name": "Team " + id})
				}
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		if r.PathValue("b") != "arena" {
			http.NotFound(w, r)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.listed++
		if r.PathValue("a") != "bots" {
			http.NotFound(w, r)
			return
		}
		for _, a := range f.arenas {
			// Like lichess, the list leaves out botsAllowed.
			var m map[string]any
			if err := json.Unmarshal([]byte(a), &m); err != nil {
				t.Error(err)
				return
			}
			delete(m, "botsAllowed")
			line, _ := json.Marshal(m)
			_, _ = w.Write(append(line, '\n'))
		}
	})
	mux.HandleFunc("GET /api/tournament/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.details++
		if f.limitDetails {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		for _, a := range f.arenas {
			var m map[string]any
			_ = json.Unmarshal([]byte(a), &m)
			if m["id"] != r.PathValue("id") {
				continue
			}
			bots, _ := m["botsAllowed"].(bool)
			verdict := "ok"
			if f.notMember[r.PathValue("id")] {
				verdict = "Must be in team X"
			}
			resp := map[string]any{
				"id": m["id"], "botsAllowed": bots, "variant": "standard",
				"verdicts": map[string]any{"accepted": verdict == "ok", "list": []map[string]string{
					{"condition": "Must be in team X", "verdict": verdict},
				}},
			}
			if f.member[r.PathValue("id")] {
				resp["me"] = map[string]any{"rank": 1}
			}
			out, _ := json.Marshal(resp)
			_, _ = w.Write(out)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /api/tournament/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.refuse != 0 {
			w.WriteHeader(f.refuse)
			_, _ = w.Write([]byte(`{"error":"Missing scope"}`))
			return
		}
		f.joins = append(f.joins, strings.Join(strings.Fields(fmt.Sprintf("%s %s %s", r.PathValue("id"), r.Form.Get("team"), r.Form.Get("pairMeAsap"))), " "))
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	// As on lichess: not under /api, and JSON only when asked for.
	mux.HandleFunc("POST /team/{id}/join", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Accept") != "application/json" {
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>the team page</body></html>"))
			return
		}
		if r.PathValue("id") == "picky" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"This team requires confirmation."}`))
			return
		}
		if f.refuse != 0 {
			w.WriteHeader(f.refuse)
			return
		}
		f.teamJoins = append(f.teamJoins, fmt.Sprintf("%s %s %s", r.PathValue("id"), r.Form.Get("message"), r.Form.Get("password")))
		f.teams = append(f.teams, r.PathValue("id"))
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /api/tournament/{id}/withdraw", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.withdrw = append(f.withdrw, r.PathValue("id"))
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func tournamentBot(t *testing.T, srvURL string, cfg *config.Config) *Bot {
	gap := detailGap
	detailGap = 0
	t.Cleanup(func() { detailGap = gap })
	b := New("t", cfg, NewHub())
	b.client = lichess.New(srvURL, "tok")
	b.games = map[string]*gameRunner{}
	b.accepting = map[string]bool{}
	b.outgoing = map[string]*outgoingChallenge{}
	b.tourneys = newTourneys(b)
	return b
}

func TestTournamentAutoJoin(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("now", 20, true, "standard", 180, 2, true, -5*time.Minute, ""),
		arenaJSON("nobots", 10, false, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("battle", 10, true, "standard", 300, 3, true, 2*time.Hour, `,"teamBattle":{"teams":["bots","rivals"],"nbLeaders":5}`),
		arenaJSON("old", 30, true, "standard", 180, 2, true, -3*time.Hour, ""),
		arenaJSON("atomic", 10, true, "atomic", 180, 2, true, time.Hour, ""),
		arenaJSON("closed", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("empty", 10, true, "standard", 180, 2, true, time.Hour, `,"nbPlayers":0`),
	}, notMember: map[string]bool{"closed": true}}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.Teams = []string{"bots", "missing-team"}
	cfg.Challenge.Concurrency = 5
	b := tournamentBot(t, srv.URL, cfg)

	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	got := strings.Join(f.joins, " | ")
	f.mu.Unlock()
	if got != "soon | now true | battle bots" {
		t.Fatalf("joins = %q", got)
	}
	if v := b.tourneys.views(b); len(v) != 3 || v[0].ID != "now" || !strings.HasSuffix(v[0].URL, "/tournament/now") {
		t.Fatalf("views = %+v", v)
	}
	if !b.tourneys.inPlay(time.Now()) {
		t.Error("a running joined arena should pause matchmaking")
	}

	// Details are read once for every arena not finished and not empty.
	f.mu.Lock()
	details := f.details
	f.mu.Unlock()
	if details != 6 {
		t.Fatalf("read details of %d arenas, want 6", details)
	}

	// A second check does not join again.
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	n, details := len(f.joins), f.details
	f.mu.Unlock()
	if n != 3 {
		t.Fatalf("rejoined: %d joins", n)
	}
	if details != 6 {
		t.Fatalf("re-read details: %d", details)
	}

	// Stopping leaves every joined arena.
	b.tourneys.withdrawAll(b.client)
	f.mu.Lock()
	w := len(f.withdrw)
	f.mu.Unlock()
	if w != 3 || len(b.tourneys.views(b)) != 0 {
		t.Fatalf("withdrew from %d arenas", w)
	}
}

// An arena no one has joined is left alone, except in a team listed in
// tournaments.join_empty_teams.
func TestTournamentJoinsEmptyArena(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("empty", 10, true, "standard", 180, 2, true, time.Hour, `,"nbPlayers":0`),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.JoinEmptyTeams = []string{"some-other-team"} // the fake's team is "bots"
	b := tournamentBot(t, srv.URL, cfg)
	joins := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Join(f.joins, " | ")
	}

	b.tourneys.check(context.Background(), cfg)
	if got := joins(); got != "" {
		t.Fatalf("joined an empty arena of a team not listed: %q", got)
	}
	cfg.Tournaments.JoinEmptyTeams = []string{"some-other-team", "bots"}
	b.tourneys.check(context.Background(), cfg)
	if got := joins(); got != "empty" {
		t.Fatalf("joins = %q, want the empty arena joined", got)
	}
}

func TestTournamentLooksUpTeams(t *testing.T) {
	f := &fakeArenas{teams: []string{"bots", "missing-team"}, arenas: []string{
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.Teams = nil
	b := tournamentBot(t, srv.URL, cfg)

	// Account not known yet: nothing is looked up.
	b.tourneys.check(context.Background(), cfg)
	if f.teamLookups != 0 || len(f.joins) != 0 {
		t.Fatalf("checked before the account was known: %d lookups, joins %q", f.teamLookups, f.joins)
	}

	b.account = &lichess.User{Username: "mybot"}
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	got, listed := strings.Join(f.joins, " | "), f.listed
	f.mu.Unlock()
	if got != "soon" || listed != 2 {
		t.Fatalf("joins = %q, teams listed %d", got, listed)
	}
	// The lookup is reused by later checks.
	b.tourneys.check(context.Background(), cfg)
	if f.teamLookups != 1 {
		t.Fatalf("team lookups = %d, want 1", f.teamLookups)
	}

	// Configured teams take over from the lookup.
	cfg.Tournaments.Teams = []string{"other"}
	b.tourneys.check(context.Background(), cfg)
	if f.teamLookups != 1 {
		t.Fatalf("looked up teams although tournaments.teams is set")
	}

	// A bot in no team says so.
	f.teams = nil
	cfg.Tournaments.Teams = nil
	b.tourneys.teamsAt = time.Time{}
	b.tourneys.check(context.Background(), cfg)
	if s := b.tourneys.status; !strings.Contains(s, "not a member") {
		t.Fatalf("status = %q", s)
	}
}

func TestTournamentNeedsScope(t *testing.T) {
	f := &fakeArenas{refuse: 403, arenas: []string{
		arenaJSON("a1", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("a2", 10, true, "standard", 180, 2, true, time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	b.tourneys.check(context.Background(), cfg)
	b.tourneys.mu.Lock()
	status, wait := b.tourneys.status, time.Until(b.tourneys.authUntil)
	b.tourneys.mu.Unlock()
	if !strings.Contains(status, "tournament:write") || wait < 50*time.Minute {
		t.Fatalf("status %q, wait %v", status, wait)
	}
	// While waiting it does not even list arenas.
	f.mu.Lock()
	listed := f.listed
	f.mu.Unlock()
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listed != listed {
		t.Error("listed arenas while waiting for a token with the right scope")
	}
}

// No free slot: a running arena waits for a later check, an upcoming one
// (no game until it starts) is joined, and the status says so.
func TestTournamentWaitsForRoom(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("now", 20, true, "standard", 180, 2, true, -5*time.Minute, ""),
		arenaJSON("later", 10, true, "standard", 180, 2, true, 3*24*time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	b.games["g"] = &gameRunner{} // concurrency 1, in use
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	joins := strings.Join(f.joins, " | ")
	f.mu.Unlock()
	if joins != "soon" {
		t.Fatalf("joins = %q", joins)
	}
	b.tourneys.mu.Lock()
	status := b.tourneys.status
	b.tourneys.mu.Unlock()
	want := "in 1 arena; 1 running arena waiting for a free game slot; 1 skipped, next: Arena later (starts in more than 180 minutes"
	if !strings.HasPrefix(status, want) {
		t.Fatalf("status %q", status)
	}
}

// A full server (max_games reached by other bots) does not hold back a
// running arena: arena games may overflow the server-wide limit. Solo mode's
// one-game limit still does.
func TestTournamentOverflowsServerLimit(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("now", 20, true, "standard", 180, 2, true, -5*time.Minute, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	other := New("o", config.Default(), NewHub())
	other.games = map[string]*gameRunner{"x": {}}
	b.slots = &slots{max: 1, bots: func() []*Bot { return []*Bot{b, other} }}
	if !b.slots.full() {
		t.Fatal("server should be full")
	}
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	joins := strings.Join(f.joins, " | ")
	f.mu.Unlock()
	if joins != "now true" {
		t.Fatalf("joins = %q, want the running arena joined", joins)
	}

	f2 := &fakeArenas{arenas: f.arenas}
	srv2 := f2.server(t)
	b2 := tournamentBot(t, srv2.URL, cfg)
	b2.slots = &slots{max: 0, solo: true, bots: func() []*Bot { return []*Bot{b2, other} }}
	b2.tourneys.check(context.Background(), cfg)
	f2.mu.Lock()
	joins = strings.Join(f2.joins, " | ")
	f2.mu.Unlock()
	if joins != "" {
		t.Fatalf("solo: joins = %q, want none", joins)
	}
}

// Far-off arenas are neither read nor joined; a 429 stops the whole check.
func TestTournamentJoinWindowAndRateLimit(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("far", 10, true, "standard", 180, 2, true, 3*24*time.Hour, ""),
		arenaJSON("a1", 10, true, "standard", 180, 2, true, 30*time.Minute, ""),
		arenaJSON("a2", 10, true, "standard", 180, 2, true, 40*time.Minute, ""),
	}, limitDetails: true}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.JoinWithin = 60
	b := tournamentBot(t, srv.URL, cfg)
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	details, listed := f.details, f.listed
	f.mu.Unlock()
	if details != 1 {
		t.Fatalf("read details %d times, want 1 (stop at the first 429, skip far)", details)
	}
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listed != listed || f.details != details {
		t.Fatal("kept calling lichess while rate limited")
	}
	b.tourneys.mu.Lock()
	defer b.tourneys.mu.Unlock()
	if time.Until(b.tourneys.rateUntil) < 4*time.Minute || !strings.Contains(b.tourneys.status, "rate limited") {
		t.Fatalf("rateUntil %v, status %q", b.tourneys.rateUntil, b.tourneys.status)
	}
}

// Leaving from the panel withdraws once and auto-join does not rejoin.
func TestTournamentLeave(t *testing.T) {
	f := &fakeArenas{arenas: []string{arenaJSON("a1", 10, true, "standard", 180, 2, true, time.Hour, "")}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	b.tourneys.check(context.Background(), cfg)
	if err := b.tourneys.leave(context.Background(), b.client, "a1"); err != nil {
		t.Fatal(err)
	}
	if err := b.tourneys.leave(context.Background(), b.client, "nope"); err == nil {
		t.Error("left an arena the bot is not in")
	}
	b.tourneys.check(context.Background(), cfg)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.joins) != 1 || len(f.withdrw) != 1 || len(b.tourneys.views(b)) != 0 {
		t.Fatalf("joins %v, withdrawals %v", f.joins, f.withdrw)
	}
}

// With auto_join off the teams' arenas are still listed, and the panel can
// join and leave them, whatever the auto-join rules would say.
func TestTournamentUpcomingByHand(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("later", 10, true, "atomic", 180, 2, true, 5*time.Hour, ""),
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("old", 30, true, "standard", 180, 2, true, -3*time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.AutoJoin = false
	b := tournamentBot(t, srv.URL, cfg)
	b.status = StatusRunning
	ctx := context.Background()
	b.tourneys.check(ctx, cfg)
	up, teams := b.tourneys.upcomingViews(b, false)
	if len(up) != 2 || up[0].ID != "soon" || up[1].ID != "later" || up[0].Joined || up[0].Clock != "3+2" || up[1].Variant != "atomic" || up[0].Note != "" {
		t.Fatalf("upcoming = %+v", up)
	}
	if len(teams) != 1 || teams[0] != "bots" {
		t.Errorf("teams = %v", teams)
	}
	f.mu.Lock()
	joins, details := len(f.joins), f.details
	f.mu.Unlock()
	if joins != 0 || details != 0 {
		t.Fatalf("auto_join off, yet %d joins and %d arena pages read", joins, details)
	}

	// Joined by hand, though atomic and beyond join_within.
	if err := b.JoinArena(ctx, "later"); err != nil {
		t.Fatal(err)
	}
	if err := b.JoinArena(ctx, "later"); err == nil {
		t.Error("joined twice")
	}
	if err := b.JoinArena(ctx, "old"); err == nil {
		t.Error("joined a finished arena")
	}
	if up, _ := b.tourneys.upcomingViews(b, false); !up[1].Joined || up[0].Joined {
		t.Fatalf("after joining: %+v", up)
	}
	if err := b.LeaveArena(ctx, "later"); err != nil {
		t.Fatal(err)
	}
	if up, _ := b.tourneys.upcomingViews(b, false); up[1].Joined || !strings.HasPrefix(up[1].Note, "left") {
		t.Fatalf("after leaving: %+v", up)
	}
	// And joined again: leaving does not bar the user.
	if err := b.JoinArena(ctx, "later"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := strings.Join(f.joins, " | "); got != "later | later" || len(f.withdrw) != 1 {
		t.Fatalf("joins %q, withdrawals %v", got, f.withdrw)
	}
}

// With auto_join on, the list says why an arena was not joined.
func TestTournamentUpcomingNotes(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
		arenaJSON("atomic", 10, true, "atomic", 180, 2, true, 2*time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	b.tourneys.check(context.Background(), cfg)
	up, _ := b.tourneys.upcomingViews(b, true)
	if len(up) != 2 || !up[0].Joined || up[0].Note != "" || up[1].Joined || !strings.Contains(up[1].Note, "variant atomic") {
		t.Fatalf("upcoming = %+v", up)
	}
}

// Joining a team looks the bot's teams up again, so its arenas are listed.
func TestJoinTeam(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("soon", 10, true, "standard", 180, 2, true, time.Hour, ""),
	}}
	srv := f.server(t)
	cfg := tournamentConfig()
	cfg.Tournaments.AutoJoin, cfg.Tournaments.Teams = false, nil
	b := tournamentBot(t, srv.URL, cfg)
	b.status = StatusRunning
	b.account = &lichess.User{ID: "mybot", Username: "mybot"}
	ctx := context.Background()
	b.tourneys.check(ctx, cfg)
	if up, _ := b.tourneys.upcomingViews(b, false); len(up) != 0 {
		t.Fatalf("in no team, yet upcoming = %+v", up)
	}
	if _, _, err := b.JoinTeam(ctx, "  ", "", ""); err == nil {
		t.Error("joined a team with no name")
	}
	id, note, err := b.JoinTeam(ctx, "https://lichess.org/team/Bots", "hello", "secret")
	if err != nil || id != "bots" || note != "" {
		t.Fatalf("JoinTeam: %q %q %v", id, note, err)
	}
	b.tourneys.check(ctx, cfg)
	up, teams := b.tourneys.upcomingViews(b, false)
	if len(up) != 1 || up[0].ID != "soon" || len(teams) != 1 || teams[0] != "bots" {
		t.Fatalf("after joining the team: %+v, teams %v", up, teams)
	}
	f.mu.Lock()
	got := strings.Join(f.teamJoins, " | ")
	f.refuse = 403
	f.mu.Unlock()
	if got != "bots hello secret" {
		t.Errorf("team joins = %q", got)
	}
	if _, _, err := b.JoinTeam(ctx, "other", "", ""); err == nil || !strings.Contains(err.Error(), "team:write") {
		t.Errorf("refused join: %v", err)
	}
	f.mu.Lock()
	f.refuse = 0
	f.mu.Unlock()
	// Lichess's own reason is passed on as plain words.
	if _, _, err := b.JoinTeam(ctx, "picky", "", ""); err == nil || !strings.HasSuffix(err.Error(), "This team requires confirmation.") {
		t.Errorf("team that reviews requests: %v", err)
	}
	// A team outside tournaments.teams is joined, with a word of warning.
	b.cfg.Tournaments.Teams = []string{"bots"}
	if _, note, err := b.JoinTeam(ctx, "other", "", ""); err != nil || note == "" {
		t.Errorf("team outside the list: note %q, err %v", note, err)
	}
}

// Arenas joined before (another run, by hand) are tracked, even far ones
// auto-join would not pick, so the panel can leave them.
func TestTournamentAdoptsJoined(t *testing.T) {
	f := &fakeArenas{arenas: []string{
		arenaJSON("far", 10, true, "standard", 180, 2, true, 5*24*time.Hour, ""),
		arenaJSON("farOut", 10, true, "standard", 180, 2, true, 6*24*time.Hour, ""),
	}, member: map[string]bool{"far": true}}
	srv := f.server(t)
	cfg := tournamentConfig()
	b := tournamentBot(t, srv.URL, cfg)
	b.tourneys.check(context.Background(), cfg)
	v := b.tourneys.views(b)
	if len(v) != 1 || v[0].ID != "far" {
		t.Fatalf("views = %+v", v)
	}
	if err := b.tourneys.leave(context.Background(), b.client, "far"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.joins) != 0 || len(f.withdrw) != 1 {
		t.Fatalf("joins %v, withdrawals %v", f.joins, f.withdrw)
	}
}

func TestTournamentPace(t *testing.T) {
	tr := newTourneys(nil)
	gap := detailGap
	detailGap = 50 * time.Millisecond
	defer func() { detailGap = gap }()
	start := time.Now()
	for range 3 {
		tr.pace(context.Background())
	}
	if el := time.Since(start); el < 100*time.Millisecond {
		t.Fatalf("3 paced reads took %v", el)
	}
}
