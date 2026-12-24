// Package bot is the lichess-bot runtime: it follows the event stream,
// accepts and declines challenges, plays games with an engine, issues
// matchmaking challenges and reports everything to subscribers.
package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

const Version = "2.0.1"

type Bot struct {
	id  string
	hub *Hub
	// OnGameFinished persists finished games (set by the manager).
	OnGameFinished func(GameRecord)
	// For loss reports (set by the manager): where they are saved (a
	// LossSaver), the server settings and the bot in solo mode.
	lossSaver any
	// greetedGames are the games in progress whose hello has been sent, so
	// that a game's later runners do not say it again. Guarded by mu.
	greetedGames map[string]bool
	// ratingDiffWaits overrides the package's (tests).
	ratingDiffWaits []time.Duration
	settings        func() Settings
	soloBot         func() string

	logs *ring

	mu        sync.Mutex
	cfg       *config.Config
	status    Status
	lastErr   string
	startedAt time.Time
	cancel    context.CancelFunc
	ctx       context.Context // lives while the bot runs
	done      chan struct{}
	quitting  bool
	// paused says why the bot takes no new games, while it stays connected
	// and plays the ones it has ("": not paused). See SetPaused.
	paused string

	// runtime (valid while running)
	client   *lichess.Client
	account  *lichess.User
	games    map[string]*gameRunner
	queue    []*queuedChallenge
	outgoing map[string]*outgoingChallenge
	recent   []GameRecord
	stats    Stats
	// Challenges sent: counts, and the ids sent lately (to count each
	// once and match its answer).
	chStats     ChallengeStats
	chSeen      map[string]sentChallenge
	chDirty     bool
	recentBotCh map[string][]time.Time // challenger -> times, for recent_bot_challenge_age
	mm          *matchmaker
	tourneys    *tourneys
	engineName  string
	lastGameEnd time.Time // when a game other than an arena game last ended
	accepting   map[string]bool
	// acceptingFast has the accepted challenges for fast games, so that a
	// game counts as one from its start.
	acceptingFast map[string]bool
	// mmReserving counts matchmaking challenges being sent: they hold a
	// game slot from before the request until they are tracked in outgoing.
	mmReserving int
	// Recent move lag, for the panel (own lock: written from game loops).
	lagMu      sync.Mutex
	lagSamples []LagSample

	// slots is the server-wide game limit shared with the other bots (nil:
	// none). Set once by the manager.
	slots *slots
	// threads shares the machine's threads between all games' engines (nil:
	// every engine keeps its configured count).
	threads *threadPool
}

type queuedChallenge struct {
	c          *lichess.Challenge
	receivedAt time.Time
}

type outgoingChallenge struct {
	c        *lichess.Challenge
	sentAt   time.Time
	manual   bool
	matchKey string
}

func New(id string, cfg *config.Config, hub *Hub) *Bot {
	return &Bot{id: id, cfg: cfg, hub: hub, logs: newRing(1000), status: StatusStopped}
}

func (b *Bot) ID() string { return b.id }

func (b *Bot) Config() *config.Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg.Clone()
}

// SetConfig replaces the configuration. A running bot picks up most
// settings immediately; engine changes apply to the next game.
func (b *Bot) SetConfig(c *config.Config) {
	b.mu.Lock()
	b.cfg = c
	b.mu.Unlock()
	b.publishState()
}

func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

func (b *Bot) Logs() []Event { return b.logs.list() }

func (b *Bot) logf(level, format string, args ...any) {
	b.log(level, "", fmt.Sprintf(format, args...))
}

func (b *Bot) log(level, gameID, msg string) {
	e := Event{Bot: b.id, Kind: "log", Time: time.Now(), Level: level, Message: msg, GameID: gameID}
	b.logs.add(e)
	b.hub.Publish(e)
	prefix := b.id
	if gameID != "" {
		prefix += "/" + gameID
	}
	log.Printf("[%s] %s: %s", prefix, level, msg)
}

func (b *Bot) publishState() {
	b.hub.Publish(Event{Bot: b.id, Kind: "state", Time: time.Now()})
}

func (b *Bot) publishGame(id string) {
	b.hub.Publish(Event{Bot: b.id, Kind: "game", Time: time.Now(), GameID: id})
}

// ---- lifecycle ----

func (b *Bot) Start() error {
	b.mu.Lock()
	// Stopping after its games (a graceful stop): just carry on running.
	if b.status == StatusStopping && b.quitting && b.ctx != nil && b.ctx.Err() == nil {
		b.quitting = false
		b.status = StatusRunning
		b.mu.Unlock()
		b.logf("info", "Stop cancelled: taking new games again")
		b.publishState()
		return nil
	}
	if b.status == StatusRunning || b.status == StatusStarting || b.status == StatusStopping {
		b.mu.Unlock()
		return fmt.Errorf("bot is %s", b.status)
	}
	if b.cfg.Token == "" {
		b.mu.Unlock()
		return errors.New("no lichess API token configured")
	}
	if err := b.cfg.Validate(); err != nil {
		b.mu.Unlock()
		return err
	}
	// A bot that failed (a rejected token) is in the Error state at once, but
	// its last run is still waiting for its games to end. That run would then
	// write its end over this one's state: stopped while running, the new
	// games forgotten, done closed twice.
	if b.done != nil {
		select {
		case <-b.done:
		default:
			b.mu.Unlock()
			return errors.New("bot is still shutting down; try again in a moment")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.ctx, b.cancel = ctx, cancel
	b.done = make(chan struct{})
	b.status = StatusStarting
	b.lastErr = ""
	b.quitting = false
	b.paused = ""
	b.startedAt = time.Now()
	b.client = lichess.New(b.cfg.URL, b.cfg.Token)
	b.client.SetLabel(b.id)
	b.games = map[string]*gameRunner{}
	b.queue = nil
	b.outgoing = map[string]*outgoingChallenge{}
	b.recentBotCh = map[string][]time.Time{}
	b.accepting = map[string]bool{}
	b.mm = newMatchmaker(b)
	b.tourneys = newTourneys(b)
	b.lastGameEnd = time.Now()
	b.mu.Unlock()
	b.publishState()
	go b.run(ctx)
	return nil
}

// Stop shuts the bot down. Graceful stops stop taking challenges and wait
// for running games to end; forced stops disconnect immediately (games
// stay alive on lichess and resume on the next start).
func (b *Bot) Stop(graceful bool) {
	b.mu.Lock()
	if b.status != StatusRunning && b.status != StatusStarting && b.status != StatusStopping {
		b.mu.Unlock()
		return
	}
	cancel := b.cancel
	nGames := len(b.games)
	tr, client, withdraw := b.tourneys, b.client, b.cfg.Tournaments.WithdrawOnStop
	b.mu.Unlock()
	// Leave arenas first, so lichess stops pairing the bot while it winds down.
	if withdraw && tr != nil {
		tr.withdrawAll(client)
	}
	b.mu.Lock()
	if graceful && nGames > 0 {
		b.quitting = true
		b.status = StatusStopping
		b.mu.Unlock()
		b.logf("info", "Stopping after %d running game(s) finish", nGames)
		b.publishState()
		b.cancelOutgoing()
		b.declineQueue("later")
		return
	}
	b.status = StatusStopping
	b.mu.Unlock()
	b.publishState()
	cancel()
}

// Wait blocks until the bot has fully stopped.
func (b *Bot) Wait() {
	b.mu.Lock()
	d := b.done
	b.mu.Unlock()
	if d != nil {
		<-d
	}
}

func (b *Bot) run(ctx context.Context) {
	defer func() {
		b.mu.Lock()
		games := make([]*gameRunner, 0, len(b.games))
		for _, g := range b.games {
			games = append(games, g)
		}
		b.mu.Unlock()
		for _, g := range games {
			<-g.done
		}
		b.mu.Lock()
		if b.status != StatusError {
			b.status = StatusStopped
		}
		b.games = map[string]*gameRunner{}
		close(b.done)
		b.mu.Unlock()
		b.logf("info", "Bot stopped")
		b.publishState()
	}()

	acct, err := b.client.Account(ctx)
	if err != nil {
		b.fail(fmt.Errorf("fetching account: %w", err))
		return
	}
	if acct.Title != "BOT" {
		b.fail(fmt.Errorf("%s is not a BOT account; upgrade it from the bot's Account tab first (this is irreversible)", acct.Username))
		return
	}
	b.mu.Lock()
	b.account = acct
	b.status = StatusRunning
	b.mu.Unlock()
	b.logf("info", "Logged in as %s (shinkansen %s)", acct.Username, VersionString())
	b.publishState()

	go b.resumeOngoing(ctx)
	go b.controlLoop(ctx)
	b.eventLoop(ctx)
}

func (b *Bot) fail(err error) {
	b.mu.Lock()
	b.status = StatusError
	b.lastErr = err.Error()
	b.mu.Unlock()
	b.logf("error", "%v", err)
	if b.cancel != nil {
		b.cancel()
	}
}

func (b *Bot) username() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.account == nil {
		return ""
	}
	return b.account.Username
}

func (b *Bot) cfgSnapshot() *config.Config {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// ---- event stream ----

func (b *Bot) eventLoop(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := b.client.Stream(ctx, "api/stream/event", 30*time.Second, func(line []byte) error {
			if line == nil {
				return nil
			}
			var ev lichess.Event
			if err := json.Unmarshal(line, &ev); err != nil {
				b.logf("warn", "bad event: %v", err)
				return nil
			}
			b.handleEvent(ctx, &ev)
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		if err != nil && !errors.Is(err, io.EOF) {
			b.logf("warn", "event stream: %v; reconnecting in %s", err, backoff)
			var he *lichess.HTTPError
			if errors.As(err, &he) && he.Status == 401 {
				b.fail(errors.New("lichess rejected the API token (401)"))
				return
			}
			if errors.As(err, &he) && he.Status == 429 {
				backoff = time.Minute
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (b *Bot) handleEvent(ctx context.Context, ev *lichess.Event) {
	switch ev.Type {
	case "challenge":
		if ev.Challenge != nil {
			b.onChallenge(ctx, ev.Challenge)
		}
	case "challengeCanceled":
		if ev.Challenge != nil {
			b.removeFromQueue(ev.Challenge.ID)
			b.mu.Lock()
			delete(b.outgoing, ev.Challenge.ID)
			delete(b.accepting, ev.Challenge.ID)
			b.mu.Unlock()
			b.publishState()
		}
	case "challengeDeclined":
		if ev.Challenge != nil {
			b.onChallengeDeclined(ev.Challenge)
		}
	case "gameStart":
		if ev.Game != nil {
			b.startGame(ctx, ev.Game.GameIDOrID(), ev.Game.Speed == "correspondence" && !ev.Game.IsMyTurn, ev.Game.Source == "arena")
		}
	case "gameFinish":
		// The game stream reports the result; nothing to do here.
	}
}

// ---- challenges ----

func (b *Bot) onChallenge(ctx context.Context, c *lichess.Challenge) {
	me := strings.ToLower(b.username())
	if c.Challenger != nil && strings.ToLower(c.Challenger.ID) == me {
		b.mu.Lock()
		if _, ok := b.outgoing[c.ID]; !ok {
			b.outgoing[c.ID] = &outgoingChallenge{c: c, sentAt: time.Now(), manual: true}
		}
		// Sent from lichess itself, or the echo of one sent here (counted
		// once; matchmaking's reply may come after and reclassify it).
		b.countSent(c.ID, true)
		b.mu.Unlock()
		b.publishState()
		return
	}
	cfg := b.cfgSnapshot()
	b.mu.Lock()
	quitting := b.quitting || b.paused != ""
	// Lichess sends pending challenges again each time the event stream
	// connects, and they are listed at start too: one already known must not
	// be queued (and counted against its sender) a second time.
	_, known := b.games[c.ID]
	known = known || b.accepting[c.ID]
	for _, q := range b.queue {
		known = known || q.c.ID == c.ID
	}
	b.mu.Unlock()
	if known {
		return
	}
	reason := ""
	if quitting {
		reason = "later"
	} else {
		reason = b.declineReason(cfg, c)
	}
	desc := fmt.Sprintf("%s (%d) %s %s %s", c.ChallengerName(), challengerRating(c), c.Mode(), c.Variant.Key, timeControlString(c.TimeControl))
	if reason != "" {
		b.logf("info", "Declining challenge %s from %s: %s", c.ID, desc, reason)
		if err := b.client.DeclineChallenge(ctx, c.ID, reason); err != nil {
			b.logf("warn", "decline %s: %v", c.ID, err)
		}
		return
	}
	if c.IsFromBot() {
		b.mu.Lock()
		b.recentBotCh[strings.ToLower(c.Challenger.ID)] = append(b.recentBotCh[strings.ToLower(c.Challenger.ID)], time.Now())
		b.mu.Unlock()
	}
	b.mu.Lock()
	b.queue = append(b.queue, &queuedChallenge{c: c, receivedAt: time.Now()})
	b.sortQueueLocked(cfg)
	b.mu.Unlock()
	b.logf("info", "Queued challenge %s from %s", c.ID, desc)
	b.publishState()
}

// challengePerf is the lichess perf key a challenge is rated in: the
// variant for non-standard games, otherwise the speed.
func challengePerf(c *lichess.Challenge) string {
	switch c.Variant.Key {
	case "", "standard", "fromPosition":
		return c.Speed
	}
	return c.Variant.Key
}

func challengerRating(c *lichess.Challenge) int {
	if c.Challenger == nil {
		return 0
	}
	return c.Challenger.Rating
}

func (b *Bot) sortQueueLocked(cfg *config.Config) {
	pref := func(q *queuedChallenge) int {
		switch cfg.Challenge.Preference {
		case "human":
			if !q.c.IsFromBot() {
				return 0
			}
			return 1
		case "bot":
			if q.c.IsFromBot() {
				return 0
			}
			return 1
		}
		return 0
	}
	sort.SliceStable(b.queue, func(i, j int) bool {
		pi, pj := pref(b.queue[i]), pref(b.queue[j])
		if pi != pj {
			return pi < pj
		}
		if cfg.Challenge.SortBy == "best" {
			return challengerRating(b.queue[i].c) > challengerRating(b.queue[j].c)
		}
		return b.queue[i].receivedAt.Before(b.queue[j].receivedAt)
	})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// declineReason returns a lichess decline reason key, or "" to accept.
func (b *Bot) declineReason(cfg *config.Config, c *lichess.Challenge) string {
	cc := cfg.Challenge
	name := ""
	if c.Challenger != nil {
		name = c.Challenger.ID
	}
	if contains(cc.BlockList, name) {
		return "generic"
	}
	if len(cc.AllowList) > 0 && !contains(cc.AllowList, name) {
		return "generic"
	}
	if c.IsFromBot() && !cc.AcceptBot {
		return "noBot"
	}
	if !c.IsFromBot() && cc.OnlyBot {
		return "onlyBot"
	}
	if !contains(cc.Variants, c.Variant.Key) {
		return "variant"
	}
	if !contains(cc.Modes, c.Mode()) {
		if c.Rated {
			return "casual"
		}
		return "rated"
	}
	tc := c.TimeControl
	switch tc.Type {
	case "clock":
		if !contains(cc.TimeControls, c.Speed) {
			return "timeControl"
		}
		if tc.Increment > cc.MaxIncrement || tc.Limit > cc.MaxBase {
			return "tooSlow"
		}
		if tc.Increment < cc.MinIncrement || tc.Limit < cc.MinBase {
			return "tooFast"
		}
		if cc.BulletRequiresIncrement && (c.Speed == "bullet" || c.Speed == "ultraBullet") && tc.Increment == 0 {
			return "timeControl"
		}
	case "correspondence":
		if !contains(cc.TimeControls, "correspondence") {
			return "timeControl"
		}
		if tc.DaysPerTurn > cc.MaxDays {
			return "tooSlow"
		}
		if tc.DaysPerTurn < cc.MinDays {
			return "tooFast"
		}
	default:
		return "timeControl"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// An unknown rating (0) passes: lichess always sends one for real accounts.
	if r := challengerRating(c); r > 0 {
		if cc.MinRating > 0 && r < cc.MinRating {
			return "generic"
		}
		if cc.MaxRating > 0 && r > cc.MaxRating {
			return "generic"
		}
		if d := cc.RatingDifference; d > 0 && b.account != nil {
			if p, ok := b.account.Perfs[challengePerf(c)]; ok && p.Rating > 0 && (r-p.Rating > d || p.Rating-r > d) {
				return "generic"
			}
		}
	}
	if c.IsFromBot() && cc.MaxRecentBotChallenges > 0 {
		key := strings.ToLower(name)
		cutoff := time.Now().Add(-time.Duration(cc.RecentBotChallengeAge) * time.Second)
		var kept []time.Time
		for _, t := range b.recentBotCh[key] {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		b.recentBotCh[key] = kept
		if len(kept) >= cc.MaxRecentBotChallenges {
			return "later"
		}
	}
	if cc.MaxSimultaneousGamesPerUser > 0 {
		n := 0
		for _, g := range b.games {
			if strings.EqualFold(g.opponentID(), name) {
				n++
			}
		}
		if n >= cc.MaxSimultaneousGamesPerUser {
			return "later"
		}
	}
	return ""
}

func (b *Bot) removeFromQueue(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, q := range b.queue {
		if q.c.ID == id {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			return
		}
	}
}

func (b *Bot) declineQueue(reason string) {
	b.mu.Lock()
	q := b.queue
	b.queue = nil
	client := b.client
	b.mu.Unlock()
	for _, c := range q {
		_ = client.DeclineChallenge(context.Background(), c.c.ID, reason)
	}
	b.publishState()
}

func (b *Bot) cancelOutgoing() {
	b.mu.Lock()
	var ids []string
	for id := range b.outgoing {
		ids = append(ids, id)
	}
	client := b.client
	b.mu.Unlock()
	for _, id := range ids {
		_ = client.CancelChallenge(context.Background(), id)
	}
}

// AcceptChallenge / DeclineChallenge let the UI act on queued challenges.
func (b *Bot) AcceptChallenge(ctx context.Context, id string) error {
	b.removeFromQueue(id)
	client := b.runningClient()
	if client == nil {
		return errors.New("bot is not running")
	}
	b.mu.Lock()
	b.accepting[id] = true
	b.mu.Unlock()
	b.publishState()
	err := client.AcceptChallenge(ctx, id)
	b.acceptDone(id, err)
	return err
}

// acceptDone releases the slot an accepted challenge holds until its game
// starts (startGame takes it over): now if accepting failed, or after a
// while if the game never starts (the challenger cancelled in between).
func (b *Bot) acceptDone(id string, err error) {
	if err != nil {
		b.mu.Lock()
		delete(b.accepting, id)
		delete(b.acceptingFast, id)
		b.mu.Unlock()
		b.publishState()
		return
	}
	time.AfterFunc(30*time.Second, func() {
		b.mu.Lock()
		_, held := b.accepting[id]
		delete(b.accepting, id)
		delete(b.acceptingFast, id)
		b.mu.Unlock()
		if held {
			b.publishState()
		}
	})
}

func (b *Bot) DeclineChallenge(ctx context.Context, id, reason string) error {
	b.removeFromQueue(id)
	b.publishState()
	client := b.runningClient()
	if client == nil {
		return errors.New("bot is not running")
	}
	if reason == "" {
		reason = "generic"
	}
	return client.DeclineChallenge(ctx, id, reason)
}

func (b *Bot) runningClient() *lichess.Client {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.status != StatusRunning && b.status != StatusStopping {
		return nil
	}
	return b.client
}

// Client returns a client for one-off API calls (works while stopped too).
func (b *Bot) Client() *lichess.Client {
	if c := b.runningClient(); c != nil {
		return c
	}
	cfg := b.cfgSnapshot()
	c := lichess.New(cfg.URL, cfg.Token)
	c.SetLabel(b.id)
	return c
}

// SendChallenge issues a challenge from the UI.
func (b *Bot) SendChallenge(ctx context.Context, r lichess.ChallengeRequest) (*lichess.Challenge, error) {
	client := b.runningClient()
	if client == nil {
		return nil, errors.New("bot is not running")
	}
	c, err := client.CreateChallenge(ctx, r)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.outgoing[c.ID] = &outgoingChallenge{c: c, sentAt: time.Now(), manual: true}
	b.countSent(c.ID, true)
	b.mu.Unlock()
	b.logf("info", "Challenged %s (%s)", r.Username, c.ID)
	b.publishState()
	return c, nil
}

func (b *Bot) CancelChallenge(ctx context.Context, id string) error {
	client := b.runningClient()
	if client == nil {
		return errors.New("bot is not running")
	}
	b.mu.Lock()
	delete(b.outgoing, id)
	b.mu.Unlock()
	b.publishState()
	return client.CancelChallenge(ctx, id)
}

// LeaveArena withdraws from a joined arena; auto-join won't rejoin it.
func (b *Bot) LeaveArena(ctx context.Context, id string) error {
	client := b.runningClient()
	if client == nil || b.tourneys == nil {
		return errors.New("bot is not running")
	}
	if err := b.tourneys.leave(ctx, client, id); err != nil {
		return err
	}
	b.publishState()
	return nil
}

// JoinArena joins one of the bot's teams' arenas at the user's request,
// whatever the auto-join settings say; lichess still decides who may enter.
func (b *Bot) JoinArena(ctx context.Context, id string) error {
	client := b.runningClient()
	if client == nil || b.tourneys == nil {
		return errors.New("bot is not running")
	}
	if err := b.tourneys.join(ctx, client, id); err != nil {
		return err
	}
	b.publishState()
	return nil
}

// JoinTeam has the bot's account join a lichess team (id or URL), so that
// the team's arenas are listed and may be joined. It returns the team's id
// and a note for the user, if there is something to tell.
func (b *Bot) JoinTeam(ctx context.Context, team, message, password string) (id, note string, err error) {
	client := b.runningClient()
	if client == nil || b.tourneys == nil {
		return "", "", errors.New("bot is not running")
	}
	ids := config.TeamIDs([]string{team})
	if len(ids) == 0 {
		return "", "", errors.New("name the team: its id or its lichess.org/team/… link")
	}
	id = ids[0]
	if err := client.JoinTeam(ctx, id, strings.TrimSpace(message), password); err != nil {
		var he *lichess.HTTPError
		if errors.As(err, &he) && (he.Status == 401 || he.Status == 403) {
			return id, "", fmt.Errorf("lichess refused (HTTP %d): the API token needs the team:write scope to join teams", he.Status)
		}
		return id, "", err
	}
	b.logf("info", "Joined team %s (or asked to, if it reviews requests)", id)
	b.mu.Lock()
	only := b.cfg.Tournaments.Teams
	b.mu.Unlock()
	if len(only) > 0 && !contains(only, id) {
		note = "Its arenas will not be listed: “Only these teams” is set and does not name it."
	}
	b.tourneys.refresh()
	return id, note, nil
}

func (b *Bot) onChallengeDeclined(c *lichess.Challenge) {
	b.mu.Lock()
	og := b.outgoing[c.ID]
	delete(b.outgoing, c.ID)
	b.countOutcome(c.ID, false)
	b.mu.Unlock()
	opp := "?"
	if c.DestUser != nil {
		opp = c.DestUser.Name
	}
	b.logf("info", "%s declined challenge %s: %s", opp, c.ID, orStr(c.DeclineReason, c.DeclineReasonKey))
	if og != nil && !og.manual {
		b.mm.declined(c)
	}
	b.publishState()
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ---- control loop: accept queued challenges, matchmaking, check-ins ----

func (b *Bot) controlLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	defer b.flushChallengeStats()
	lastCheckin := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cfg := b.cfgSnapshot()
		b.flushChallengeStats()
		b.acceptFromQueue(ctx, cfg)
		b.expireOutgoing(ctx)

		b.mu.Lock()
		quitting, nGames := b.quitting, len(b.games)
		b.mu.Unlock()
		if quitting {
			if nGames == 0 {
				b.cancel()
				return
			}
			continue
		}
		if time.Since(lastCheckin) >= time.Duration(max(cfg.Correspondence.CheckinPeriod, 30))*time.Second {
			lastCheckin = time.Now()
			go b.checkinCorrespondence(ctx)
		}
		b.tourneys.tick(ctx, cfg)
		b.mm.tick(ctx, cfg)
	}
}

// activeCount is the number of game slots in use: games being played.
// Challenges take none; see starting for how they are kept within the
// limits. Must hold b.mu.
func (b *Bot) activeCount() int {
	return len(b.games)
}

// starting reports whether a challenge we accepted has not started its game
// yet. No other incoming challenge is accepted until it does (about a
// second), so accepted games start one at a time and cannot overshoot the
// limits. Sending challenges is not held back: bots challenge independently,
// and once a game takes the last slot the rest are withdrawn
// (withdrawWaiting). Must hold b.mu.
func (b *Bot) starting() bool {
	return len(b.accepting) > 0
}

func (b *Bot) acceptFromQueue(ctx context.Context, cfg *config.Config) {
	for {
		var q *queuedChallenge
		b.slots.take(func() bool {
			fastBusy := b.slots.fastBusyLocked()
			b.mu.Lock()
			defer b.mu.Unlock()
			// mmReserving: a challenge of our own is on its way to lichess and
			// has the slot.
			if len(b.queue) == 0 || b.activeCount() >= cfg.Challenge.Concurrency || b.starting() || b.mmReserving > 0 || b.quitting || b.paused != "" {
				return false
			}
			// With a fast game on, challenges to another wait in the queue.
			i := slices.IndexFunc(b.queue, func(q *queuedChallenge) bool { return !fastBusy || !isFastChallenge(q.c) })
			if i < 0 {
				return false
			}
			q = b.queue[i]
			b.queue = slices.Delete(b.queue, i, i+1)
			b.accepting[q.c.ID] = true
			if isFastChallenge(q.c) {
				if b.acceptingFast == nil {
					b.acceptingFast = map[string]bool{}
				}
				b.acceptingFast[q.c.ID] = true
			}
			return true
		})
		if q == nil {
			return
		}
		b.logf("info", "Accepting challenge %s from %s", q.c.ID, q.c.ChallengerName())
		err := b.client.AcceptChallenge(ctx, q.c.ID)
		if err != nil {
			b.logf("warn", "accept %s failed: %v", q.c.ID, err)
		}
		b.acceptDone(q.c.ID, err)
		b.publishState()
	}
}

// expireOutgoing cancels this bot's matchmaking challenges that have waited
// too long for an answer, all of them once the slots are full, and those for
// fast games once one is being played (see withdrawWaiting). Safe to call from any goroutine at any time: each
// challenge is claimed under b.mu before it is cancelled, so it is cancelled
// once.
func (b *Bot) expireOutgoing(ctx context.Context) {
	// A matchmaking challenge holds no slot while it waits for an answer, so
	// once the slots fill up it is withdrawn: accepted, it would start a game
	// over the limit.
	serverFull, fastBusy := b.slots.full(), b.slots.fastBusy()
	cfg := b.cfgSnapshot()
	b.mu.Lock()
	client := b.client
	full := serverFull || b.activeCount() >= cfg.Challenge.Concurrency
	var withdraw, stale []string
	for id, o := range b.outgoing {
		if _, started := b.games[id]; started || o.manual {
			continue
		}
		switch {
		case full || fastBusy && isFastChallenge(o.c):
			withdraw = append(withdraw, id)
		case time.Since(o.sentAt) > 90*time.Second:
			stale = append(stale, id)
		default:
			continue
		}
		delete(b.outgoing, id)
	}
	b.mu.Unlock()
	if client == nil || len(withdraw)+len(stale) == 0 {
		return
	}
	for _, id := range withdraw {
		b.logf("info", "Matchmaking challenge %s withdrawn: another game took its place", id)
		_ = client.CancelChallenge(ctx, id)
		b.mm.withdrawn(id)
	}
	for _, id := range stale {
		b.logf("info", "Matchmaking challenge %s not accepted; cancelling", id)
		_ = client.CancelChallenge(ctx, id)
		b.mm.timedOut(id)
	}
	b.publishState()
}

// withdrawWaiting runs when one of this bot's games starts. Bots challenge
// independently, so several challenges can be out at once: the first to be
// accepted takes the slot, and if that leaves no free slot every other
// challenge still waiting for an answer, on every bot, is cancelled at once.
// If it is a fast game, every other challenge to one is.
func (b *Bot) withdrawWaiting() {
	bots := []*Bot{b}
	if b.slots != nil && (b.slots.full() || b.slots.fastBusy()) {
		bots = b.slots.bots()
	}
	for _, o := range bots {
		o.mu.Lock()
		ctx := o.ctx
		o.mu.Unlock()
		if ctx != nil {
			go o.expireOutgoing(ctx)
		}
	}
}

func (b *Bot) resumeOngoing(ctx context.Context) {
	in, _, err := b.client.ListChallenges(ctx)
	if err == nil {
		for i := range in {
			b.onChallenge(ctx, &in[i])
		}
	}
	games, err := b.client.Playing(ctx)
	if err != nil {
		b.logf("warn", "listing ongoing games: %v", err)
		return
	}
	playing := map[string]bool{}
	for _, g := range games {
		playing[g.GameIDOrID()] = true
	}
	// Games lost while shinkansen was down still get a loss report.
	go b.sweepCheckpoints(ctx, playing)
	for _, g := range games {
		corr := g.Speed == "correspondence"
		if corr && !g.IsMyTurn {
			continue // check-ins will pick it up
		}
		b.logf("info", "Resuming game %s vs %s", g.GameIDOrID(), g.Opponent.Username)
		b.startGame(ctx, g.GameIDOrID(), false, g.Source == "arena")
	}
}

func (b *Bot) checkinCorrespondence(ctx context.Context) {
	games, err := b.client.Playing(lichess.Background(ctx))
	if err != nil {
		return
	}
	cfg := b.cfgSnapshot()
	for _, g := range games {
		if g.Speed != "correspondence" || !g.IsMyTurn {
			continue
		}
		id := g.GameIDOrID()
		b.slots.take(func() bool {
			b.mu.Lock()
			_, running := b.games[id]
			full := b.activeCount() >= cfg.Challenge.Concurrency
			b.mu.Unlock()
			if running || full {
				return false
			}
			b.startGame(ctx, id, false, false)
			return true
		})
	}
}

// ---- games ----

// arena marks a game lichess paired in an arena: matchmaking does not wait
// for it (see matchmaker.tick), though it counts toward the game limits.
//
// waiting marks a correspondence game where the opponent is to move. Lichess
// lists every game in progress each time the event stream connects; a bot
// with fifty correspondence games would start fifty runners and engines to
// wait in. Such a game gets no runner unless it has just begun (it came from
// a challenge this run knows): the check-ins start one when it is our turn.
func (b *Bot) startGame(ctx context.Context, id string, waiting, arena bool) {
	b.mu.Lock()
	// The challenge that led to this game no longer holds a slot of its own:
	// release it in the same step the game takes one, so the count never dips.
	o := b.outgoing[id]
	fast := b.acceptingFast[id] || o != nil && o.c != nil && isFastChallenge(o.c)
	if waiting && o == nil && !b.accepting[id] {
		b.mu.Unlock()
		return
	}
	delete(b.outgoing, id)
	delete(b.accepting, id)
	delete(b.acceptingFast, id)
	b.countOutcome(id, true)
	if _, ok := b.games[id]; ok {
		b.mu.Unlock()
		return
	}
	g := newGameRunner(b, id)
	g.arena = arena
	g.fast.Store(fast) // or once lichess has said (noteFast)
	b.games[id] = g
	b.mu.Unlock()
	b.publishState()
	// Not inline: a game can start while the slots lock is held
	// (checkinCorrespondence), and withdrawWaiting takes it.
	go b.withdrawWaiting()
	go func() {
		g.run(ctx)
		b.mu.Lock()
		delete(b.games, id)
		// Only a game that ended: a correspondence runner that just
		// disconnected to wait for the opponent must not put matchmaking off.
		if !arena && g.over {
			b.lastGameEnd = time.Now()
		}
		b.mu.Unlock()
		b.publishState()
	}()
}

func (b *Bot) recordFinished(r GameRecord) {
	b.mu.Lock()
	b.recent = append([]GameRecord{r}, b.recent...)
	if len(b.recent) > 50 {
		b.recent = b.recent[:50]
	}
	switch r.Result {
	case "win":
		b.stats.Wins++
	case "loss":
		b.stats.Losses++
	case "draw":
		b.stats.Draws++
	default:
		b.stats.Aborted++
	}
	fn := b.OnGameFinished
	client, ctx := b.client, b.ctx
	b.mu.Unlock()
	if fn != nil {
		fn(r)
	}
	// Tell the web UI to reload game history and stats. The result lets it
	// play an end-of-game sound; the later update (updateFinished) has none,
	// so the sound plays once.
	b.hub.Publish(Event{Bot: b.id, Kind: "history", Time: time.Now(), GameID: r.ID, Data: map[string]string{"result": r.Result}})
	b.publishState()
	if r.Rated && r.Result != "aborted" && client != nil && ctx != nil {
		go b.refreshRatings(ctx, client)
		go b.fetchRatingDiff(ctx, client, r)
	}
}

// ratingDiffWaits are the pauses before each look at a game's export.
var ratingDiffWaits = []time.Duration{3 * time.Second, 10 * time.Second, 30 * time.Second}

// fetchRatingDiff reads what a rated game changed our rating by from
// lichess's export, once lichess has settled it, and saves the record again
// with it (the stored history keeps the latest record of each game).
func (b *Bot) fetchRatingDiff(ctx context.Context, client *lichess.Client, r GameRecord) {
	waits := b.ratingDiffWaits
	if waits == nil {
		waits = ratingDiffWaits
	}
	for _, wait := range waits {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		raw, err := client.ExportGameJSON(ctx, r.ID)
		if err != nil {
			b.logf("debug", "rating change of %s: %v", r.ID, err)
			continue
		}
		var exp struct {
			Players map[string]struct {
				Rating     int  `json:"rating"`
				RatingDiff *int `json:"ratingDiff"`
			} `json:"players"`
		}
		if json.Unmarshal(raw, &exp) != nil {
			return
		}
		p, ok := exp.Players[r.Color]
		if !ok || p.RatingDiff == nil {
			continue // not settled yet
		}
		r.RatingDiff = p.RatingDiff
		if p.Rating > 0 {
			r.Rating = p.Rating
		}
		b.updateFinished(r)
		return
	}
}

// updateFinished replaces a finished game's record (stats are unchanged).
func (b *Bot) updateFinished(r GameRecord) {
	b.mu.Lock()
	for i := range b.recent {
		if b.recent[i].ID == r.ID {
			b.recent[i] = r
		}
	}
	fn := b.OnGameFinished
	b.mu.Unlock()
	if fn != nil {
		fn(r)
	}
	b.hub.Publish(Event{Bot: b.id, Kind: "history", Time: time.Now(), GameID: r.ID})
	b.publishState()
}

// refreshRatings re-reads the account after a rated game so the ratings
// shown in the panel follow lichess. Lichess updates them a moment after
// the game ends.
func (b *Bot) refreshRatings(ctx context.Context, client *lichess.Client) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(3 * time.Second):
	}
	acct, err := client.Account(lichess.Background(ctx))
	if err != nil {
		b.logf("debug", "refreshing ratings: %v", err)
		return
	}
	b.mu.Lock()
	if b.client == client {
		b.account = acct
	}
	b.mu.Unlock()
	b.publishState()
}

// LoadHistory seeds recent games and stats from persisted records (newest first).
func (b *Bot) LoadHistory(records []GameRecord) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stats = Stats{}
	for _, r := range records {
		switch r.Result {
		case "win":
			b.stats.Wins++
		case "loss":
			b.stats.Losses++
		case "draw":
			b.stats.Draws++
		default:
			b.stats.Aborted++
		}
	}
	n := len(records)
	if n > 50 {
		n = 50
	}
	b.recent = append([]GameRecord(nil), records[:n]...)
}

func (b *Bot) game(id string) *gameRunner {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.games[id]
}

func (b *Bot) GameAction(ctx context.Context, id, action, text string) error {
	client := b.runningClient()
	if client == nil {
		return errors.New("bot is not running")
	}
	switch action {
	case "abort":
		return client.Abort(ctx, id)
	case "resign":
		return client.Resign(ctx, id)
	case "reload-engine":
		g := b.game(id)
		if g == nil {
			return fmt.Errorf("game %s is not being played", id)
		}
		g.requestReload()
		return nil
	case "chat":
		room := "player"
		if strings.HasPrefix(text, "spectator:") {
			room, text = "spectator", strings.TrimPrefix(text, "spectator:")
		}
		if g := b.game(id); g != nil {
			return g.sendChat(ctx, room, text)
		}
		return client.Chat(ctx, id, room, text)
	}
	return fmt.Errorf("unknown action %q", action)
}

func (b *Bot) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Snapshot{
		ID: b.id, Name: b.cfg.Name, Status: b.status, Error: b.lastErr, Quitting: b.quitting, Paused: b.paused,
		Stats: b.stats, Challenges: b.chStats, AutoStart: b.cfg.AutoStart, URL: b.cfg.URL,
		Recent: append([]GameRecord{}, b.recent...),
		Games:  []GameView{}, Queue: []ChallengeView{}, Outgoing: []ChallengeView{},
		Engine: b.engineName,
	}
	if s.Engine == "" {
		s.Engine = b.cfg.Engine.Name
	}
	if b.status != StatusStopped && b.status != StatusError {
		t := b.startedAt
		s.StartedAt = &t
	}
	if b.account != nil {
		s.Username, s.Title = b.account.Username, b.account.Title
		s.Ratings = map[string]int{}
		for k, p := range b.account.Perfs {
			if p.Games > 0 {
				s.Ratings[k] = p.Rating
			}
		}
	}
	for _, g := range b.games {
		s.Games = append(s.Games, g.view())
	}
	sort.Slice(s.Games, func(i, j int) bool { return s.Games[i].StartedAt.Before(s.Games[j].StartedAt) })
	for _, q := range b.queue {
		v := challengeView(q.c)
		v.ReceivedAt = q.receivedAt
		s.Queue = append(s.Queue, v)
	}
	for _, o := range b.outgoing {
		v := challengeView(o.c)
		v.ReceivedAt = o.sentAt
		s.Outgoing = append(s.Outgoing, v)
	}
	if b.mm != nil {
		s.Matchmaking = b.mm.statusString()
	}
	s.Arenas, s.Upcoming, s.ArenaTeams = []TournamentView{}, []TournamentView{}, []string{}
	if b.tourneys != nil {
		b.tourneys.mu.Lock()
		s.Tournaments = b.tourneys.status
		b.tourneys.mu.Unlock()
		s.Arenas = b.tourneys.views(b)
		s.Upcoming, s.ArenaTeams = b.tourneys.upcomingViews(b, b.cfg.Tournaments.AutoJoin)
	}
	if b.client != nil {
		if t := b.client.RateLimitedUntil(); !t.IsZero() {
			s.RateLimitedUntil = &t
		}
	}
	return s
}

func itoa(i int) string { return strconv.Itoa(i) }
