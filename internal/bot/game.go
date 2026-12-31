package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
	"shinkansen/internal/engine"
	"shinkansen/internal/lichess"
)

type gameRunner struct {
	b    *Bot
	id   string
	done chan struct{}
	// arena: lichess paired this game in an arena. Set before the game is
	// added to Bot.games, never changed.
	arena bool

	mu    sync.Mutex
	full  *lichess.GameFull
	view_ GameView
	chat  []ChatMessage

	// For the live engine stats poller (guarded by mu).
	liveEng     engine.Engine
	livePos     *chess.Position // current position, nil for unsupported variants
	liveOurMove string          // our last move (UCI)
	livePonder  string          // the reply the engine expects (UCI)

	// Engine reload requests from the panel (reloadPending and
	// searchCancel are guarded by mu). The run goroutine owns the engine,
	// so a request only flags the reload, interrupts any search, and wakes
	// the game loop, which swaps engines between messages.
	reloadCh      chan struct{}
	reloadPending bool
	searchCancel  context.CancelFunc

	// owned by the run goroutine
	me             string // "white"|"black"
	state          lichess.GameState
	eng            engine.Engine
	board          *chess.Game // nil for unsupported variants
	boardMoves     []string    // the moves board holds, as lichess sent them
	scores         []int       // our-POV engine scores, most recent last
	takebacks      int
	outOfBook      int
	lastChange     time.Time
	abortDeadline  time.Time
	opponentGoneAt time.Time
	claimWinAt     time.Time
	greeted        bool
	// echoes are messages we post that the stream has yet to echo back.
	// Guarded by mu.
	echoes      []ChatMessage
	h2hAsked    bool
	lastEGTBWDL *int
	// movedAt is the ply count of the position we last sent a move in (-1:
	// none). Lichess repeats the game state when only draw or takeback
	// offers change; moving again there resent the old move into a newer
	// position, and its fallback then played random moves.
	movedAt int
	// unsent is a move chosen for the current position that lichess has not
	// taken (the request failed on the way): it is sent again as it is,
	// without another search.
	ended  bool     // the stream said the game is over (under mu); see endSearch
	san    []string // the moves in SAN so far (see sanMoves)
	unsent *unsentMove
	// gotFull: the current stream delivered the game, so it counts as a
	// connection that worked.
	gotFull bool

	// fast: a game short enough for lichess's 300 ms limit on requests to
	// decide it (isFastClock), of which the server plays one at a time;
	// fastEnd takes it off the request queue's count.
	fast    atomic.Bool
	fastEnd func()
	// throttled: lichess was holding this server's requests at our last move.
	throttled bool
	chatMu    sync.Mutex // keeps the messages of one post together

	// Move lag: what each of our moves costs our clock beyond the time from
	// receiving the opponent's move to sending ours (network both ways,
	// lichess, our own processing). Measured from the clock lichess shows
	// once our move is echoed back.
	stateAt    time.Time // when the current state arrived
	lagPending *lagProbe
	lag        lagMeter

	// trace records the game for a loss report (lossreport.go); over is set
	// once the game has ended.
	trace gameTrace
	over  bool
	// Checkpoint writes (checkpoint.go): ckMu orders them against the
	// delete once the game is over; ckBusy skips one while one is running.
	ckMu     sync.Mutex
	ckClosed bool
	ckBusy   atomic.Bool
}

func newGameRunner(b *Bot, id string) *gameRunner {
	return &gameRunner{b: b, id: id, done: make(chan struct{}), reloadCh: make(chan struct{}, 1), movedAt: -1, trace: gameTrace{fromPly: -1, runStart: time.Now()}, view_: GameView{ID: id, StartedAt: time.Now(), Status: "connecting"}}
}

func (g *gameRunner) logf(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	g.trace.addLog(level, msg)
	g.b.log(level, g.id, msg)
}

func (g *gameRunner) view() GameView {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.view_
	if !v.clockAt.IsZero() {
		v.ClockAge = time.Since(v.clockAt).Milliseconds()
	}
	v.Moves = append([]string{}, v.Moves...)
	v.Chat = append([]ChatMessage{}, g.chat...)
	return v
}

func (g *gameRunner) updateView(fn func(v *GameView)) {
	g.mu.Lock()
	fn(&g.view_)
	g.mu.Unlock()
	g.b.publishGame(g.id)
}

func (g *gameRunner) opponentID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.full == nil {
		return ""
	}
	if g.me == "white" {
		return g.full.Black.ID
	}
	return g.full.White.ID
}

func (g *gameRunner) opponent() lichess.Player {
	if g.me == "white" {
		return g.full.Black
	}
	return g.full.White
}

// sendChat posts a message and adds it to the game's chat. The stream echoes
// our own messages back, often before lichess has answered the post, so the
// echo is expected from before the post on, and takeEcho drops it.
func (g *gameRunner) sendChat(ctx context.Context, room, text string) error {
	g.expectEcho(room, text)
	err := g.b.client.Chat(ctx, g.id, room, text)
	if err != nil && g.takeEcho(room, text) {
		return err // never echoed: not posted, as far as we know
	}
	// Posted, or echoed although the request failed (an answer that got lost).
	g.addChat(room, g.b.username(), text)
	return err
}

// expectEcho notes a message about to be posted, for takeEcho.
func (g *gameRunner) expectEcho(room, text string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	keep := g.echoes[:0]
	for _, e := range g.echoes {
		// Longer than a post can wait for its turn (postLater).
		if now.Sub(e.Time) < 5*time.Minute {
			keep = append(keep, e)
		}
	}
	g.echoes = append(keep, ChatMessage{Time: now, Room: room, Text: text})
}

// takeEcho reports whether a message of ours was still waiting for its echo
// from the stream, and stops expecting it.
func (g *gameRunner) takeEcho(room, text string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, e := range g.echoes {
		if e.Room == room && e.Text == text {
			g.echoes = append(g.echoes[:i], g.echoes[i+1:]...)
			return true
		}
	}
	return false
}

func (g *gameRunner) addChat(room, user, text string) {
	g.mu.Lock()
	g.chat = append(g.chat, ChatMessage{Time: time.Now(), Room: room, Username: user, Text: text})
	if len(g.chat) > 100 {
		g.chat = g.chat[len(g.chat)-100:]
	}
	g.mu.Unlock()
	g.b.publishGame(g.id)
}

// unsentMove is a move whose request failed, and the position it is for.
type unsentMove struct {
	plies     int
	res       *engine.Result
	offerDraw bool
}

type streamMsg struct {
	kind string
	data any
	err  error
	at   time.Time // when the line arrived
}

func (g *gameRunner) run(ctx context.Context) {
	defer close(g.done)
	defer func() {
		if g.fastEnd != nil {
			g.fastEnd()
		}
	}()
	defer func() {
		if g.eng != nil {
			g.quitEngine()
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			g.logf("error", "game crashed: %v", r)
			if g.full != nil && !g.over {
				stack := fmt.Sprintf("%v\n%s", r, debug.Stack())
				g.endRun("the game runner crashed", stack)
				g.writeLossReport(nil, "the game runner crashed", stack)
			}
		}
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg := g.b.cfgSnapshot()
	go g.pollEngineStats(ctx)

	// attempt counts stream failures in a row: a stream that delivered the
	// game starts the count again, so that a long game on a poor connection
	// is not given up for its eleventh disconnection.
	for attempt := 0; ; attempt++ {
		g.gotFull = false
		over, err := g.playStream(ctx, cfg)
		if over {
			return
		}
		if g.gotFull {
			attempt = 0
		}
		if ctx.Err() != nil {
			if g.full != nil {
				g.endRun("the bot stopped while the game was being played", "")
				if !g.isCorrespondence() {
					g.writeLossReport(nil, "the bot stopped while the game was being played", "")
				}
			}
			return
		}
		if errors.Is(err, errDisconnectCorrespondence) {
			g.logf("info", "Waiting for opponent; disconnecting from correspondence game")
			g.endRun("correspondence: disconnected while waiting for the opponent", "")
			return
		}
		if attempt >= 10 {
			g.logf("error", "giving up on game after repeated stream failures: %v", err)
			g.endRun(fmt.Sprintf("gave up after repeated game stream failures: %v", err), "")
			g.writeLossReport(nil, fmt.Sprintf("gave up after repeated game stream failures: %v", err), "")
			return
		}
		g.trace.ctr.StreamReconnects++
		g.logf("warn", "game stream ended (%v); reconnecting", err)
		wait := time.Duration(attempt+1) * time.Second
		if errors.Is(err, lichess.ErrRateLimited) {
			// Lichess asked for a pause (a 429): asking again sooner cannot
			// work, and must not use up the attempts.
			attempt--
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done(): // the top of the loop writes the run's end
		case <-time.After(wait):
		}
	}
}

var errDisconnectCorrespondence = errors.New("correspondence disconnect")

// playStream follows the game stream once. It reports whether the game is over.
func (g *gameRunner) playStream(ctx context.Context, cfg *config.Config) (bool, error) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	msgs := make(chan streamMsg, 64)
	go func() {
		err := g.b.client.Stream(sctx, "api/bot/game/stream/"+g.id, 60*time.Second, func(line []byte) error {
			if line == nil {
				return nil
			}
			kind, data, err := lichess.ParseGameStreamLine(line)
			if err != nil {
				g.logf("warn", "unreadable game stream line (%v): %.200s", err, line)
				return nil
			}
			// The game ended while the engine is thinking (a resignation, an
			// abort, a flag): the runner reads this only after its search, so
			// end the search from here.
			switch d := data.(type) {
			case *lichess.GameState:
				if d.IsOver() {
					g.endSearch()
				}
			case *lichess.GameFull:
				if d.State.IsOver() {
					g.endSearch()
				}
			}
			select {
			case msgs <- streamMsg{kind: kind, data: data, at: time.Now()}:
			case <-sctx.Done():
				return sctx.Err()
			}
			return nil
		})
		if err == nil {
			err = io.EOF
		}
		select {
		case msgs <- streamMsg{err: err}:
		case <-sctx.Done():
		}
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case m := <-msgs:
			if m.err != nil {
				return false, m.err
			}
			var over bool
			switch m.kind {
			case "gameFull":
				gf := m.data.(*lichess.GameFull)
				if err := g.onGameFull(ctx, cfg, gf); err != nil {
					g.logf("error", "%v", err)
					_ = g.b.client.Abort(ctx, g.id)
					return true, err
				}
				g.gotFull = true
				g.stateAt = m.at
				over = g.onState(ctx, &gf.State)
			case "gameState":
				if g.full == nil {
					continue
				}
				g.stateAt = m.at
				over = g.onState(ctx, m.data.(*lichess.GameState))
			case "chatLine":
				g.onChat(ctx, m.data.(*lichess.ChatLine))
			case "opponentGone":
				o := m.data.(*struct {
					Gone              bool `json:"gone"`
					ClaimWinInSeconds int  `json:"claimWinInSeconds"`
				})
				if o.Gone {
					g.claimWinAt = time.Now().Add(time.Duration(o.ClaimWinInSeconds) * time.Second)
					g.logf("info", "Opponent left; can claim victory in %ds", o.ClaimWinInSeconds)
				} else {
					g.claimWinAt = time.Time{}
				}
			}
			if over {
				return true, nil
			}
		case <-tick.C:
			if g.full == nil {
				continue
			}
			if over, err := g.onTick(ctx, cfg); over || err != nil {
				return over, err
			}
		case <-g.reloadCh:
			g.reloadEngine()
			// A search the reload interrupted played nothing: move now.
			if g.full != nil && !g.state.IsOver() && g.isMyTurn() && len(g.state.MoveList()) != g.movedAt {
				g.playMove(ctx, g.b.cfgSnapshot())
			}
		}
	}
}

// isFast reports whether this is a game of a minute or less a side with no
// increment. Lichess counts chat messages and moves against one allowance, so
// saying hello there gets our first moves held on our own clock.
func (g *gameRunner) isFast() bool {
	c := g.full.Clock
	return c != nil && isFastClock(c.Initial, c.Increment)
}

// isFastClock is isFast for a clock in milliseconds.
func isFastClock(initial, increment int64) bool {
	return initial > 0 && initial <= 60_000 && increment == 0
}

// isFastChallenge is isFast for a challenge.
func isFastChallenge(c *lichess.Challenge) bool {
	tc := c.TimeControl
	return tc.Type == "clock" && isFastClock(int64(tc.Limit)*1000, int64(tc.Increment)*1000)
}

// noteFast records whether this is a fast game once lichess has said so:
// other fast challenges are withdrawn, and chat gives way to its moves.
func (g *gameRunner) noteFast() {
	fast := g.isFast()
	if was := g.fast.Swap(fast); fast && !was {
		go g.b.withdrawWaiting()
	}
	if fast && g.fastEnd == nil {
		g.fastEnd = g.b.client.FastGame()
	}
}

func (g *gameRunner) isCorrespondence() bool {
	return g.full != nil && g.full.Speed == "correspondence"
}

func (g *gameRunner) onGameFull(ctx context.Context, cfg *config.Config, gf *lichess.GameFull) error {
	me := strings.ToLower(g.b.username())
	g.mu.Lock()
	g.full = gf
	if strings.ToLower(gf.White.ID) == me {
		g.me = "white"
	} else {
		g.me = "black"
	}
	g.mu.Unlock()
	us := gf.White
	if g.me == "black" {
		us = gf.Black
	}
	opp := g.opponent()
	tc := gameTimeControl(gf)
	g.updateView(func(v *GameView) {
		v.URL = strings.TrimSuffix(g.b.client.BaseURL(), "/") + "/" + g.id
		v.Color = g.me
		// The panel shows the title separately.
		v.Opponent = opp.PlainName()
		v.OpponentTitle = opp.Title
		v.OpponentRating = opp.Rating
		v.Rating = us.Rating
		v.Variant = gf.Variant.Key
		v.Speed = gf.Speed
		v.TimeControl = tc
		v.Rated = gf.Rated
		v.Correspondence = gf.Speed == "correspondence"
		if gf.CreatedAt > 0 {
			v.StartedAt = time.UnixMilli(gf.CreatedAt)
		}
	})
	if !g.h2hAsked && opp.ID != "" {
		g.h2hAsked = true
		go g.loadH2H(ctx, g.b.client, me, opp)
	}
	if g.eng == nil {
		g.logf("info", "+++ %s vs %s (%d) — %s %s %s, playing %s", g.gameURL(), opp.DisplayName(), opp.Rating,
			map[bool]string{true: "rated", false: "casual"}[gf.Rated], gf.Variant.Key, tc, g.me)
		if err := g.startEngine(cfg); err != nil {
			return err
		}
	}
	g.lastChange = time.Now()
	g.noteFast()
	if !g.greeted {
		g.greeted = true
		// A game is greeted once, not once per runner: a game that has not
		// reached its second move gets a new runner at every correspondence
		// check-in, after repeated stream failures and when shinkansen restarts.
		already := g.b.markGreeted(g.id)
		if !already {
			already = g.checkpointGreeted()
		}
		if len(gf.State.MoveList()) < 2 && !already && !g.isFast() {
			g.postLater(ctx, g.greetingLines(cfg.Greeting.Hello, cfg.Greeting.HelloSpectators))
		}
	}
	return nil
}

// startEngine starts the engine cfg describes for this game. Any engine
// already running must have been quit.
func (g *gameRunner) startEngine(cfg *config.Config) error {
	eng, err := engine.New(cfg.Engine, func(f string, a ...any) { g.logf("debug", f, a...) })
	if err != nil {
		return fmt.Errorf("starting engine: %w", err)
	}
	// From here the engine has its share of the machine's threads.
	g.b.threads.joinBot(g.b.id, eng)
	// Tell an engine that wants to know who it is playing, and the rating gap.
	if s, ok := eng.(engine.OpponentSetter); ok {
		opp, me := g.full.Black, g.full.White
		if g.me != "white" {
			opp, me = g.full.White, g.full.Black
		}
		s.SetOpponent(engine.Opponent{
			Name: opp.PlainName(), Title: opp.Title, Rating: opp.Rating,
			Bot: opp.Title == "BOT" || opp.AILevel > 0,
		}, me.Rating)
	}
	if err := eng.NewGame(g.full.Variant.Key); err != nil {
		g.b.threads.leave(eng)
		eng.Quit()
		return err
	}
	g.eng = eng
	g.setLiveEngine(eng)
	g.b.mu.Lock()
	g.b.engineName = eng.Name()
	g.b.mu.Unlock()
	g.updateView(func(v *GameView) { v.Engine = eng.Name() })
	return nil
}

// quitEngine quits the game's engine and hands its threads back to the
// other games.
func (g *gameRunner) quitEngine() {
	g.b.threads.leave(g.eng)
	g.eng.Quit()
	g.eng = nil
}

// requestReload asks the game loop to restart the engine with the bot's
// current engine settings. Safe from any goroutine.
func (g *gameRunner) requestReload() {
	g.mu.Lock()
	g.reloadPending = true
	if g.searchCancel != nil {
		g.searchCancel()
	}
	g.mu.Unlock()
	select {
	case g.reloadCh <- struct{}{}:
	default: // one already queued
	}
}

// reloadEngine quits the game's engine and starts a new one from the
// current config. The old engine goes first: two big-hash engines at once
// can exhaust memory. If the new one fails to start, the next move tries
// again.
func (g *gameRunner) reloadEngine() {
	g.mu.Lock()
	g.reloadPending = false
	g.mu.Unlock()
	if g.full == nil {
		return // the engine is started with the game
	}
	g.logf("info", "Reloading engine")
	g.trace.ctr.EngineReloads++
	if g.eng != nil {
		g.setLiveEngine(nil)
		g.quitEngine()
	}
	if err := g.startEngine(g.b.cfgSnapshot()); err != nil {
		g.logf("error", "reloading engine: %v", err)
		return
	}
	g.logf("info", "Engine reloaded: %s", g.eng.Name())
}

func (g *gameRunner) fmtGreeting(s string) string {
	r := strings.NewReplacer("{me}", g.b.username(), "{opponent}", g.opponent().Name)
	return r.Replace(s)
}

type chatPost struct{ room, text string }

// greetingLines is each room's messages, one after the other in order.
func (g *gameRunner) greetingLines(player, spectators config.Messages) []chatPost {
	var out []chatPost
	for _, msg := range player {
		out = append(out, chatPost{"player", g.fmtGreeting(msg)})
	}
	for _, msg := range spectators {
		out = append(out, chatPost{"spectator", g.fmtGreeting(msg)})
	}
	return out
}

// postLater posts messages in order without holding up the game: chat waits
// while moves need lichess's request allowance (lichess.Background). It goes
// on after the game's runner is done, for the goodbye.
func (g *gameRunner) postLater(ctx context.Context, msgs []chatPost) {
	if len(msgs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		g.post(ctx, msgs)
	}()
}

func (g *gameRunner) post(ctx context.Context, msgs []chatPost) {
	g.chatMu.Lock()
	defer g.chatMu.Unlock()
	for _, m := range msgs {
		if err := g.sendChat(ctx, m.room, m.text); err != nil {
			g.b.log("warn", g.id, "chat: "+err.Error())
			return
		}
	}
}

func (g *gameRunner) isMyTurn() bool {
	n := len(g.state.MoveList())
	whiteStarts := true
	if fen := g.full.InitialFEN; fen != "" && fen != "startpos" {
		f := strings.Fields(fen)
		whiteStarts = len(f) < 2 || f[1] == "w"
	}
	whiteToMove := (n%2 == 0) == whiteStarts
	return whiteToMove == (g.me == "white")
}

func (g *gameRunner) whiteToMove() bool {
	return g.isMyTurn() == (g.me == "white")
}

// rebuildBoard replays the moves for features that need a real position
// (books, online sources, piece counts, the live board). Returns nil when
// the variant is unsupported by the move generator.
//
// When the new move list extends the one the board holds (every update but a
// takeback or a new game), only the new moves are played. Replaying the whole
// game costs time that grows with the square of its length (notnil/chess
// checks every move against all earlier positions): 0.85 s at 243 plies on a
// busy 2-core VPS, paid twice a move (our move's echo and the reply), before
// the engine was told. That is clock no timer here saw, and it flagged a
// 30+2 game at move 122 with the engine moving instantly.
func (g *gameRunner) rebuildBoard() {
	moves := g.state.MoveList()
	if g.board != nil && len(moves) >= len(g.boardMoves) && slices.Equal(moves[:len(g.boardMoves)], g.boardMoves) {
		for _, m := range moves[len(g.boardMoves):] {
			if !playUCI(g.board, m) {
				g.board, g.boardMoves, g.san = nil, nil, nil
				return
			}
			g.boardMoves = append(g.boardMoves, m)
		}
		return
	}
	g.board, g.boardMoves, g.san = nil, nil, nil
	v := g.full.Variant.Key
	if v != "standard" && v != "fromPosition" && v != "" {
		return
	}
	opts := []func(*chess.Game){chess.UseNotation(chess.UCINotation{})}
	if fen := g.full.InitialFEN; fen != "" && fen != "startpos" {
		f, err := chess.FEN(fen)
		if err != nil {
			return
		}
		opts = append(opts, f)
	}
	b := chess.NewGame(opts...)
	for _, m := range moves {
		if !playUCI(b, m) {
			return
		}
	}
	g.board, g.boardMoves = b, slices.Clone(moves)
}

// sanMoves are the game's moves as they are written, for the panel's move
// list. Only the moves played since the last call are worked out.
func (g *gameRunner) sanMoves() []string {
	if g.board == nil {
		return nil
	}
	pos, mv := g.board.Positions(), g.board.Moves()
	for i := len(g.san); i < len(mv) && i < len(pos); i++ {
		g.san = append(g.san, chess.AlgebraicNotation{}.Encode(pos[i], mv[i]))
	}
	// Capped, so that a later append cannot write into what a view holds.
	return g.san[:len(g.san):len(g.san)]
}

// openingName names the opening on the board: standard games from the
// usual start only (the names follow move orders from there).
func (g *gameRunner) openingName() string {
	if g.board == nil || (g.full.InitialFEN != "" && g.full.InitialFEN != "startpos") {
		return ""
	}
	if v := g.full.Variant.Key; v != "standard" && v != "" {
		return ""
	}
	return openingOf(g.board.Moves())
}

// playUCI plays a move given in UCI as lichess sends it (castling may be
// king-takes-rook).
func playUCI(b *chess.Game, m string) bool {
	return b.MoveStr(m) == nil || b.MoveStr(fixCastling(m)) == nil
}

// fixCastling converts king-takes-rook castling to e1g1 style.
func fixCastling(m string) string {
	switch m {
	case "e1h1":
		return "e1g1"
	case "e1a1":
		return "e1c1"
	case "e8h8":
		return "e8g8"
	case "e8a8":
		return "e8c8"
	}
	return m
}

func (g *gameRunner) onState(ctx context.Context, s *lichess.GameState) bool {
	prevMoves := len(g.state.MoveList())
	g.state = *s
	moves := s.MoveList()
	var lagPly = -1
	var lagMs int64
	if p := g.lagPending; p != nil && len(moves) >= p.plies {
		g.lagPending = nil
		if len(moves) == p.plies {
			lag := p.expected - g.myTime()
			lagPly, lagMs = p.plies-1, lag
			g.lag.add(lag)
			g.b.addLagSample(LagSample{Time: time.Now(), Bot: g.b.id, Game: g.id, LagMs: max(lag, 0), SendMs: p.send.Milliseconds()})
			if msg := p.slowMoveReport(lag); msg != "" {
				g.logf("warn", "%s", msg)
			}
		}
	}
	if len(moves) != prevMoves {
		g.lastChange = time.Now()
	}
	if len(moves) < prevMoves {
		g.movedAt = -1 // takeback: we may have to move in that position again
	}
	g.rebuildBoard()
	g.traceState(prevMoves, s, g.stateAt)
	if lagPly >= 0 {
		if n := len(g.trace.plies); n > 0 && g.trace.plies[n-1].Ply == lagPly {
			v := lagMs
			g.trace.plies[n-1].LagMs = &v
		}
	}
	var live *chess.Position
	if g.board != nil {
		live = g.board.Position()
		// A Position caches its legal moves on the first ValidMoves call.
		// Make that call before sharing it with pollEngineStats: from then
		// on both goroutines only read it.
		live.ValidMoves()
	}
	g.mu.Lock()
	g.livePos = live
	g.mu.Unlock()
	// Log the opponent's move (our own moves are logged with engine stats).
	if n := len(moves); prevMoves > 0 && n == prevMoves+1 && g.plyIsWhite(n-1) != (g.me == "white") {
		g.logf("info", "%s %s played by %s", g.moveLabel(n-1), g.sanAt(n-1, moves[n-1]), g.opponent().DisplayName())
	}
	san := g.sanMoves()
	g.updateView(func(v *GameView) {
		v.Moves = moves
		v.SAN = san
		if fen := g.full.InitialFEN; fen != "startpos" {
			v.InitialFEN = fen
		}
		v.WTime, v.BTime = s.WTime, s.BTime
		v.clockAt = time.Now()
		v.Status = s.Status
		v.MyTurn = !s.IsOver() && g.isMyTurn()
		if g.board != nil {
			v.FEN = g.board.Position().String()
		} else if fen, ok := displayPosition(g.full.Variant.Key, g.full.InitialFEN, moves); ok {
			v.FEN = fen
		}
		if name := g.openingName(); name != "" || len(moves) == 0 {
			v.Opening = name
		}
	})

	if s.IsOver() {
		g.finish(ctx, s)
		return true
	}
	defer g.checkpoint(false, nil)
	cfg := g.b.cfgSnapshot()

	// A state from before our move, read after it (it waited while the
	// engine searched): the opponent's proposal or offer it carries was for
	// that position, and our move has answered it. Saying yes now would make
	// lichess take it for a proposal of our own.
	stale := g.isMyTurn() && len(moves) == g.movedAt

	// Opponent takeback requests.
	oppTakeback := (g.me == "white" && s.BTakeback) || (g.me == "black" && s.WTakeback)
	if oppTakeback && !stale {
		accept := g.takebacks < cfg.MaxTakebacksAccepted
		if accept {
			g.takebacks++
			g.trace.ctr.Takebacks++
			g.logf("info", "Accepting takeback (%d/%d)", g.takebacks, cfg.MaxTakebacksAccepted)
			if g.eng != nil {
				g.eng.StopPondering()
			}
		} else {
			g.logf("info", "Declining takeback")
		}
		if err := g.b.client.HandleTakeback(ctx, g.id, accept); err != nil {
			g.logf("warn", "takeback: %v", err)
		}
		return false
	}

	// Opponent draw offers: accept only if our own draw criteria hold. An
	// offer usually comes with the opponent's move, so it is our turn then:
	// accept, and move anyway. Should the draw not end the game (the offer
	// was withdrawn), nothing else would play our move; if it did, lichess
	// just refuses the move.
	oppDraw := (g.me == "white" && s.BDraw) || (g.me == "black" && s.WDraw)
	if oppDraw && !stale && g.shouldOfferDraw(cfg) {
		g.logf("info", "Accepting draw offer")
		if err := g.b.client.HandleDraw(ctx, g.id, true); err != nil {
			g.logf("warn", "accept draw: %v", err)
		}
	}

	if g.isMyTurn() {
		if len(moves) != g.movedAt {
			g.playMove(ctx, cfg)
		}
	} else if len(moves) < 2 {
		g.abortDeadline = time.Now().Add(time.Duration(cfg.AbortTime) * time.Second)
	}
	return false
}

func (g *gameRunner) onTick(ctx context.Context, cfg *config.Config) (bool, error) {
	moves := g.state.MoveList()
	// Our turn, and no move of ours has reached lichess: the search or the
	// request failed. The position will not change until we move, so no
	// game state will come to make us try again.
	if !g.state.IsOver() && g.isMyTurn() && len(moves) != g.movedAt {
		g.playMove(ctx, g.b.cfgSnapshot())
		return false, nil
	}
	if !g.isMyTurn() && len(moves) < 2 && !g.abortDeadline.IsZero() && time.Now().After(g.abortDeadline) {
		g.logf("info", "Opponent did not move within %ds; aborting", cfg.AbortTime)
		if err := g.b.client.Abort(ctx, g.id); err != nil {
			g.logf("warn", "abort: %v", err)
		}
		g.abortDeadline = time.Time{}
	}
	if !g.claimWinAt.IsZero() && time.Now().After(g.claimWinAt) && !g.isMyTurn() {
		g.logf("info", "Claiming victory (opponent left)")
		if err := g.b.client.ClaimVictory(ctx, g.id); err != nil {
			g.logf("warn", "claim victory: %v", err)
		}
		g.claimWinAt = time.Time{}
	}
	if g.isCorrespondence() && !g.isMyTurn() &&
		time.Since(g.lastChange) > time.Duration(cfg.Correspondence.DisconnectTime)*time.Second {
		return false, errDisconnectCorrespondence
	}
	return false, nil
}

func (g *gameRunner) finish(ctx context.Context, s *lichess.GameState) {
	g.over = true
	g.abortDeadline = time.Time{}
	g.b.forgetGreeted(g.id)
	cfg := g.b.cfgSnapshot()
	result := "draw"
	switch {
	case s.Status == "aborted" || s.Status == "noStart":
		result = "aborted"
	case s.Winner == g.me:
		result = "win"
	case s.Winner != "":
		result = "loss"
	}
	opp := g.opponent()
	us := g.full.White
	if g.me == "black" {
		us = g.full.Black
	}
	g.logf("info", "--- Game over: %s (%s) %s", result, s.Status, g.gameURL())
	if n := g.lag.count(); n > 0 {
		g.logf("info", "Move lag over the last %d moves: %d ms a move", n, g.lag.estimate())
	}
	if result != "aborted" {
		g.postLater(ctx, g.greetingLines(cfg.Greeting.Goodbye, cfg.Greeting.GoodbyeSpectators))
	}
	g.mu.Lock()
	openingName := g.view_.Opening
	g.mu.Unlock()
	g.b.recordFinished(GameRecord{
		ID: g.id, Opponent: opp.DisplayName(), OpponentRating: opp.Rating, Color: g.me,
		Result: result, Status: s.Status, Variant: g.full.Variant.Key, Speed: g.full.Speed,
		TimeControl: gameTimeControl(g.full), Opening: openingName, Rated: g.full.Rated, Moves: len(s.MoveList()), EndedAt: time.Now(), Rating: us.Rating,
		Logged: result != "aborted" && cfg.LogGames && g.gameLogSaver() != nil,
	})
	if cfg.PGNDirectory != "" && result != "aborted" {
		go g.savePGN(cfg)
	}
	if result != "aborted" {
		// A report for a loss, and one in the game log for every game.
		g.writeReport(s, result, "", "")
	}
	g.dropCheckpoint()
}

// endRun saves the trace with how this runner stopped, for the runner that
// resumes the game or the report written once it is over.
func (g *gameRunner) endRun(why, panicMsg string) {
	if g.full == nil || g.over {
		return
	}
	r := g.currentRun()
	r.EndedAt, r.End, r.Panic = time.Now(), why, panicMsg
	g.checkpoint(true, &r)
}

// ---- move selection ----

func (g *gameRunner) playMove(ctx context.Context, cfg *config.Config) {
	g.abortDeadline = time.Time{}
	g.updateView(func(v *GameView) { v.Thinking = true })
	defer g.updateView(func(v *GameView) { v.Thinking = false })

	start := time.Now()
	clockAt, clock := g.clockStart(), g.myTime()
	plies := len(g.state.MoveList())
	tp := g.tracePending(plies, clock)
	tp.PrepMs = start.Sub(clockAt).Milliseconds()
	var res *engine.Result
	var err error
	resend := g.unsent != nil && g.unsent.plies == plies
	if resend {
		res = g.unsent.res
	} else {
		g.unsent = nil
		res, err = g.chooseMove(ctx, cfg)
	}
	searched := time.Since(start)
	tp.SearchMs = searched.Milliseconds()
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, errReloading) && !errors.Is(err, errGameOver) {
			g.trace.ctr.MoveErrors++
			tp.Error = "choosing move: " + err.Error()
			g.logf("error", "choosing move: %v", err)
		}
		return
	}
	traceResult(tp, res)
	if res.Info.Source == "" || res.Info.Source == "engine" {
		tp.TimeManager, tp.TelemetryLast = res.TimeManager, res.TelemetryLast
		if res.Telemetry != nil {
			tp.Telemetry = res.Telemetry
		} else if tr, ok := g.eng.(engine.TelemetryReporter); ok {
			if t := tr.Telemetry(); t.Enabled || t.Book != nil || t.Time != nil || len(t.Root) > 0 || t.BookMoves > 0 {
				tp.Telemetry = &t
			}
		}
		if tr, ok := g.eng.(engine.ThreadReporter); ok {
			tp.Threads = tr.Threads()
		}
	}
	if res.Resign {
		g.logf("info", "Resigning")
		_ = g.b.client.Resign(ctx, g.id)
		return
	}
	offerDraw := res.DrawOffer
	if src := res.Info.Source; !resend && src != "engine" && cfg.FakeThinkTime && len(g.state.MoveList()) > 1 {
		g.fakeThink(ctx, cfg, time.Since(start))
	}
	// Wait for our turn if lichess is holding requests (lichess.MoveTurn).
	queuedAt := time.Now()
	turn, err := g.b.client.MoveTurn(ctx, lichess.Turn{
		Clock:   time.Duration(clock)*time.Millisecond - time.Since(clockAt),
		Spacing: time.Duration(max(cfg.MovePacing, 0)) * time.Millisecond,
		Early:   plies < lagSkipPlies,
	})
	if err != nil {
		tp.Error = "waiting to send the move: " + err.Error()
		return
	}
	defer turn.Done() // if the request was never sent
	sentAt := time.Now()
	tp.QueueMs = sentAt.Sub(queuedAt).Milliseconds()
	// maybeSent: a request failed in a way that does not say whether
	// lichess took the move (a timeout, a 5xx).
	maybeSent := resend
	resent := 0
	for attempt := 0; attempt < 3; attempt++ {
		err = g.b.client.MakeMove(turn.With(ctx), g.id, res.Move, offerDraw)
		if n := turn.Resent - resent; n > 0 {
			resent = turn.Resent
			tp.Resent += n
			maybeSent = true
			g.logf("warn", "No answer to move %s in time: sent %d more on new connections", res.Move, n)
		}
		if err == nil {
			break
		}
		g.logf("warn", "move %s rejected: %v", res.Move, err)
		g.trace.ctr.RejectedMoves++
		tp.Rejected = append(tp.Rejected, res.Move+": "+err.Error())
		var he *lichess.HTTPError
		isHTTP := errors.As(err, &he)
		if !isHTTP || he.Status >= 500 {
			// The request failed on the way: the same move again, at once
			// while there are attempts left and then every second (onTick).
			if ctx.Err() != nil || errors.Is(err, lichess.ErrRateLimited) {
				break
			}
			maybeSent = true
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		// Refused after a request that may have arrived: lichess most likely
		// has the move, and the game state will say so. Not a reason to play
		// another one.
		if he.Status != 400 || g.board == nil || maybeSent {
			break
		}
		// Engine move illegal or stale: fall back to any legal move.
		vm := g.board.ValidMoves()
		if len(vm) == 0 {
			return
		}
		res.Move = chess.UCINotation{}.Encode(g.board.Position(), vm[rand.Intn(len(vm))])
		tp.Move, tp.Source = res.Move, "fallback"
	}
	tp.OtherMs = sentAt.Sub(start).Milliseconds() - tp.SearchMs
	tp.SendMs = time.Since(sentAt).Milliseconds()
	if err != nil {
		tp.Error = "sending move: " + err.Error()
		var he *lichess.HTTPError
		if !errors.As(err, &he) || he.Status >= 500 || he.Status == 429 {
			g.unsent = &unsentMove{plies: plies, res: res, offerDraw: offerDraw}
		}
		return
	}
	g.movedAt, g.unsent = plies, nil
	sent := time.Since(sentAt)
	if th := g.b.client.Throttled(); th != g.throttled {
		g.throttled = th
		if th {
			g.logf("info", "Lichess is holding this server's requests: queueing them, the bot with the least time first, until its allowance refills")
		}
	}
	// Clocks run only once both sides have moved, and the first moves of a
	// game are slow on lichess's end too: they say nothing about later ones.
	if plies >= lagSkipPlies && !g.isCorrespondence() {
		inc := g.state.WInc
		if g.me == "black" {
			inc = g.state.BInc
		}
		g.lagPending = &lagProbe{
			plies: plies + 1, expected: clock - sentAt.Sub(clockAt).Milliseconds() + inc,
			prep: start.Sub(clockAt), search: searched, other: sentAt.Sub(start) - searched, send: sent,
		}
	}
	g.mu.Lock()
	g.liveOurMove, g.livePonder = res.Move, res.PonderMove
	g.mu.Unlock()
	g.recordMoveInfo(res)
	if offerDraw {
		g.logf("info", "Offering draw")
	}
	if d := cfg.RateLimitingDelay; d > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(d) * time.Millisecond):
		}
	}
}

func (g *gameRunner) recordMoveInfo(res *engine.Result) {
	in := res.Info
	pos := g.currentPos()
	g.updateView(func(v *GameView) {
		v.MoveSource = in.Source
		if in.Score != nil {
			v.Eval = in.Score.String()
		}
		v.Depth, v.NPS = in.Depth, in.NPS
		v.PV = in.PV
		if in.Source == "" || in.Source == "engine" {
			st := statsFrom(in, "idle", pos, nil)
			// The move's info has only the search figures: keep what the
			// poller adds (pollEngineStats), or the card loses them until
			// its next change.
			st.keepEval(v.Live)
			if v.Live != nil {
				st.Threads, st.Telemetry, st.ShowWDL = v.Live.Threads, v.Live.Telemetry, v.Live.ShowWDL
			}
			v.Live = st
		}
	})
	// Search statistics go to the live engine panel, not the activity log.
	msg := fmt.Sprintf("%s %s", g.moveLabel(len(g.state.MoveList())), g.sanFor(res.Move))
	if src := in.Source; src != "" && src != "engine" {
		msg += " (" + src + ")"
	}
	g.logf("info", "%s", msg)
}

func (g *gameRunner) currentPos() *chess.Position {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.livePos
}

func (g *gameRunner) setLiveEngine(e engine.Engine) {
	g.mu.Lock()
	g.liveEng = e
	g.mu.Unlock()
}

// pollEngineStats copies the engine's current search info into the game
// view a few times a second while it thinks or ponders.
func (g *gameRunner) pollEngineStats(ctx context.Context) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		g.mu.Lock()
		eng, pos, our, ponder := g.liveEng, g.livePos, g.liveOurMove, g.livePonder
		thinking := g.view_.Thinking
		g.mu.Unlock()
		if eng == nil {
			continue
		}
		pondering := false
		if pr, ok := eng.(engine.PonderReporter); ok {
			pondering = pr.Pondering()
		}
		threads := 0
		if tr, ok := eng.(engine.ThreadReporter); ok {
			threads = tr.Threads()
		}
		showWDL := false
		if wr, ok := eng.(engine.WDLReporter); ok {
			showWDL = wr.ShowsWDL()
		}
		mode := "idle"
		var prefix []string
		switch {
		case thinking:
			mode = "thinking"
		case pondering:
			mode = "pondering"
			// The ponder search starts after our move and the expected reply.
			// Our move may not be on the board yet.
			prefix = []string{ponder}
			if pos != nil {
				if legalUCI(pos, ponder) == nil {
					prefix = []string{our, ponder}
				}
			}
		}
		var st *EngineStats
		in := eng.LastInfo()
		var tel *engine.Telemetry
		if tr, ok := eng.(engine.TelemetryReporter); ok {
			t := tr.Telemetry()
			tel = &t
		}
		// The search info and the board are read at different moments, so
		// they can belong to different positions: statsFrom copes, and a
		// display bug must never take running games down with it.
		safeStats := func(mode string, prefix []string) (st *EngineStats) {
			defer func() {
				if r := recover(); r != nil {
					g.logf("debug", "engine stats: %v", r)
					st = nil
				}
			}()
			st = statsFrom(in, mode, pos, prefix)
			// A search's first telemetry comes a moment after its first
			// info: until then the card keeps the last search's rows.
			st.Telemetry = telemetryView(tel, pos, prefix, g.liveTelemetry())
			return st
		}
		if mode == "idle" || (in.Depth == 0 && in.Nodes == 0) {
			// Nothing new: keep the last numbers, just update the mode and
			// the thread count.
			// Before the first search there is nothing to keep: start an
			// empty card, so it has its final layout from the start.
			g.mu.Lock()
			var cp EngineStats
			if g.view_.Live != nil {
				cp = *g.view_.Live
			}
			g.mu.Unlock()
			cp.Telemetry = telemetryView(tel, pos, prefix, cp.Telemetry)
			if cp.Mode == mode && cp.Threads == threads && cp.ShowWDL == showWDL && reflect.DeepEqual(cp.Telemetry, g.liveTelemetry()) {
				continue
			}
			cp.Mode = mode
			if mode != "pondering" {
				cp.PonderMove = ""
			}
			st = &cp
		} else if st = safeStats(mode, prefix); st == nil {
			continue
		}
		st.Threads, st.ShowWDL = threads, showWDL
		g.mu.Lock()
		st.keepEval(g.view_.Live)
		g.mu.Unlock()
		// Compare with what the card shows, not with what this loop sent
		// last: the view is also written after each move (recordMoveInfo).
		g.mu.Lock()
		same := reflect.DeepEqual(g.view_.Live, st)
		g.mu.Unlock()
		if same {
			continue
		}
		g.updateView(func(v *GameView) {
			v.Live = st
			if st.Eval != "" {
				v.Eval = st.Eval
			}
		})
	}
}

// statsFrom builds the panel view of a search. prefix are moves played
// from pos before the searched position (for pondering); the last of them
// is shown as the expected reply.
func statsFrom(in engine.Info, mode string, pos *chess.Position, prefix []string) *EngineStats {
	st := &EngineStats{
		Mode: mode, Depth: in.Depth, SelDepth: in.SelDepth, Nodes: in.Nodes, NPS: in.NPS,
		TimeMs: in.TimeMs, HashFull: in.HashFull, TBHits: in.TBHits,
	}
	if in.Score != nil {
		st.Eval = in.Score.String()
		st.WDL = in.WDL
	}
	moves := append(append([]string{}, prefix...), in.PV...)
	san := sanLine(pos, moves)
	if len(prefix) > 0 {
		st.PonderMove = san[len(prefix)-1]
		san = san[len(prefix):]
	}
	if len(san) > 12 {
		san = san[:12]
	}
	st.PV = san
	return st
}

// keepEval fills in the last known eval, with the depth and line it came
// from, when a search has not reported a score yet. Engines report depth and
// nodes before their first score, and without this the eval blinks out at the
// start of every search.
func (st *EngineStats) keepEval(prev *EngineStats) {
	if st.Eval != "" || prev == nil || prev.Eval == "" {
		return
	}
	st.Eval, st.Depth, st.SelDepth, st.WDL = prev.Eval, prev.Depth, prev.SelDepth, prev.WDL
	if len(st.PV) == 0 {
		st.PV = prev.PV
	}
}

// liveTelemetry is the telemetry the game view shows now.
func (g *gameRunner) liveTelemetry() *TelemetryView {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.view_.Live == nil {
		return nil
	}
	return g.view_.Live.Telemetry
}

// telemetryView turns engine telemetry into what the game card shows, with
// root moves in SAN from pos after prefix. Search figures missing from t
// (between searches) are kept from prev, as the rest of the card keeps the
// last search's numbers. nil when there is nothing to show.
func telemetryView(t *engine.Telemetry, pos *chess.Position, prefix []string, prev *TelemetryView) *TelemetryView {
	if t == nil {
		return nil
	}
	v := &TelemetryView{
		Enabled: t.Enabled,
		Book:    t.Book, BookMoves: t.BookMoves, SyzygyPieces: t.SyzygyPieces,
		ThreadDepths: t.ThreadDepths, Time: t.Time,
	}
	for i, r := range t.Root {
		// The few moves the search is really weighing; the rest get crumbs.
		if i == 5 || (i > 0 && r.Effort < 0.01) {
			break
		}
		san := sanLine(pos, append(append([]string{}, prefix...), r.Move))
		rv := RootMoveView{Move: san[len(san)-1], Effort: int(r.Effort*100 + 0.5)}
		if r.Score != nil {
			rv.Eval = r.Score.String()
		}
		v.Root = append(v.Root, rv)
	}
	if len(v.ThreadDepths) == 0 && len(v.Root) == 0 && v.Time == nil && prev != nil {
		v.ThreadDepths, v.Root, v.Time = prev.ThreadDepths, prev.Root, prev.Time
	}
	if !v.Enabled && v.Book == nil && v.BookMoves == 0 && v.SyzygyPieces == 0 && len(v.ThreadDepths) == 0 && len(v.Root) == 0 && v.Time == nil {
		return nil
	}
	return v
}

// sanLine converts a sequence of UCI moves from pos to SAN, falling back to
// UCI once a move is not legal there (or when pos is unknown).
func sanLine(pos *chess.Position, moves []string) []string {
	out := make([]string, len(moves))
	for i, u := range moves {
		if pos == nil {
			out[i] = u
			continue
		}
		m := legalUCI(pos, u)
		if m == nil {
			pos = nil
			out[i] = u
			continue
		}
		out[i] = chess.AlgebraicNotation{}.Encode(pos, m)
		pos = pos.Update(m)
	}
	return out
}

// legalUCI returns the legal move from pos written u in UCI (king-takes-rook
// castling too), or nil. notnil/chess's UCI decoder does not check legality,
// and Position.Update panics on a move from an empty square: engine info
// read while the board moves on can hold such moves, and that panic crashed
// the whole bot mid-game (lichess SU0CA6b3, lost on time after two restarts).
func legalUCI(pos *chess.Position, u string) *chess.Move {
	if pos == nil {
		return nil
	}
	alt := fixCastling(u)
	for _, m := range pos.ValidMoves() {
		if s := (chess.UCINotation{}).Encode(pos, m); s == u || s == alt {
			return m
		}
	}
	return nil
}

// gameURL links to the game on lichess from our side of the board.
func (g *gameRunner) gameURL() string {
	base := "https://lichess.org"
	if g.b.client != nil {
		if u := strings.TrimRight(g.b.client.BaseURL(), "/"); u != "" {
			base = u
		}
	}
	return fmt.Sprintf("%s/%s/%s", base, g.id, g.me)
}

// plyIsWhite reports whether the move at index ply (0-based) is White's.
func (g *gameRunner) plyIsWhite(ply int) bool {
	whiteFirst := true
	if fen := g.full.InitialFEN; fen != "" && fen != "startpos" {
		if f := strings.Fields(fen); len(f) > 1 && f[1] == "b" {
			whiteFirst = false
		}
	}
	return (ply%2 == 0) == whiteFirst
}

// moveLabel is "12." for White's move and "12..." for Black's.
func (g *gameRunner) moveLabel(ply int) string {
	first := 1
	offset := 0
	if fen := g.full.InitialFEN; fen != "" && fen != "startpos" {
		f := strings.Fields(fen)
		if len(f) > 5 {
			fmt.Sscan(f[5], &first)
		}
		if len(f) > 1 && f[1] == "b" {
			offset = 1
		}
	}
	n := first + (ply+offset)/2
	if g.plyIsWhite(ply) {
		return fmt.Sprintf("%d.", n)
	}
	return fmt.Sprintf("%d...", n)
}

// sanAt converts move ply of the current board's history to SAN.
func (g *gameRunner) sanAt(ply int, uci string) string {
	if g.board == nil {
		return uci
	}
	pos, mv := g.board.Positions(), g.board.Moves()
	if ply >= len(mv) || ply >= len(pos) {
		return uci
	}
	return chess.AlgebraicNotation{}.Encode(pos[ply], mv[ply])
}

// sanFor converts a move from the current position to SAN.
func (g *gameRunner) sanFor(uci string) string {
	if g.board == nil {
		return uci
	}
	pos := g.board.Position()
	m := legalUCI(pos, uci)
	if m == nil {
		return uci
	}
	return chess.AlgebraicNotation{}.Encode(pos, m)
}

// clockStart is when our clock began to run, as near as we know: when the
// opponent's move reached us.
func (g *gameRunner) clockStart() time.Time {
	if g.stateAt.IsZero() {
		return time.Now()
	}
	return g.stateAt
}

func (g *gameRunner) myTime() int64 {
	if g.me == "white" {
		return g.state.WTime
	}
	return g.state.BTime
}

// fakeThink sleeps like lichess-bot's fake_think_time so instant book moves
// don't look robotic.
func (g *gameRunner) fakeThink(ctx context.Context, cfg *config.Config, spent time.Duration) {
	remaining := g.myTime() - int64(cfg.MoveOverhead)
	if remaining <= 0 {
		return
	}
	delay := float64(remaining) * 0.025
	if n := len(g.state.MoveList()); n > 20 {
		delay *= math.Pow(0.99, float64(n-20))
	}
	d := time.Duration(delay)*time.Millisecond - spent
	if d > 20*time.Second {
		d = 20 * time.Second
	}
	if d <= 0 {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (g *gameRunner) searchRequest(cfg *config.Config) engine.SearchRequest {
	req := engine.SearchRequest{
		InitialFEN:  g.full.InitialFEN,
		Moves:       g.state.MoveList(),
		Variant:     g.full.Variant.Key,
		WhiteToMove: g.whiteToMove(),
		ClockStart:  g.clockStart(),
		Lag:         g.lag.estimate(),
	}
	gc := cfg.Engine.UCIGoCommands
	if cfg.Engine.Protocol == "xboard" {
		gc = cfg.Engine.XBoardGoCommands
	}
	l := engine.Limits{Depth: gc.Depth, Nodes: int64(gc.Nodes)}
	switch {
	case g.isCorrespondence():
		l.MoveTime = int64(cfg.Correspondence.MoveTime) * 1000
		req.Ponder = cfg.Correspondence.Ponder
	case gc.MoveTime > 0:
		l.MoveTime = int64(gc.MoveTime)
		req.Ponder = cfg.Engine.Ponder
	case len(req.Moves) < 2:
		// Clocks don't run before both sides have moved; lichess-bot
		// spends a fixed short time on the first move.
		l.MoveTime = 10000
		if g.full.Clock != nil {
			l.MoveTime = min64(l.MoveTime, max64(g.full.Clock.Initial/30, 1000))
		}
	default:
		over := int64(cfg.MoveOverhead)
		l.WTime, l.BTime = g.state.WTime, g.state.BTime
		if g.me == "white" {
			l.WTime = max64(l.WTime-over, 10)
		} else {
			l.BTime = max64(l.BTime-over, 10)
		}
		l.WInc, l.BInc = g.state.WInc, g.state.BInc
		req.Ponder = cfg.Engine.Ponder
	}
	if g.full.Clock != nil {
		l.InitialMs, l.IncrementMs = g.full.Clock.Initial, g.full.Clock.Increment
	}
	req.Limits = l
	return req
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (g *gameRunner) chooseMove(ctx context.Context, cfg *config.Config) (*engine.Result, error) {
	req := g.searchRequest(cfg)
	moveNumber := len(req.Moves)/2 + 1

	// 1. Polyglot book.
	if res := g.bookMove(cfg, moveNumber); res != nil {
		return res, nil
	}
	// 2. Online sources (EGTB first, then opening databases).
	g.lastEGTBWDL = nil
	if res := g.onlineMove(ctx, cfg, &req, moveNumber); res != nil {
		return g.applyEGTBDrawResign(cfg, res), nil
	}
	// 3. Engine.
	if p := g.trace.pending; p != nil {
		l := req.Limits
		p.Limits, p.Ponder = &l, req.Ponder
	}
	if g.eng == nil {
		// A reload whose engine failed to start: try once more.
		if err := g.startEngine(g.b.cfgSnapshot()); err != nil {
			return nil, err
		}
	}
	res, err := g.search(ctx, req)
	if err != nil {
		if errors.Is(err, errEngineHung) {
			// The next move (or the next try at this one) starts a new engine.
			g.logf("error", "%v; quitting it", err)
			g.trace.ctr.EngineRestarts++
			g.setLiveEngine(nil)
			g.quitEngine()
			return nil, err
		}
		if errors.Is(err, engine.ErrEngineDied) {
			g.logf("error", "engine died; restarting")
			g.trace.ctr.EngineRestarts++
			g.quitEngine()
			if err := g.startEngine(g.b.cfgSnapshot()); err != nil {
				return nil, err
			}
			return g.search(ctx, req)
		}
		return nil, err
	}
	if res.Info.Score != nil && res.Info.Score.Bound == "" {
		g.scores = append(g.scores, res.Info.Score.Value())
	}
	if g.shouldResign(cfg) {
		res.Resign = true
	} else if g.shouldOfferDraw(cfg) {
		res.DrawOffer = true
	}
	return g.applyEGTBDrawResign(cfg, res), nil
}

var errReloading = errors.New("engine reload requested")

// errGameOver means the game ended while its move was being searched.
var errGameOver = errors.New("the game is over")

// endSearch stops the search in progress, and any later one: the game is
// over. Called from the stream's goroutine.
func (g *gameRunner) endSearch() {
	g.mu.Lock()
	g.ended = true
	if g.searchCancel != nil {
		g.searchCancel()
	}
	g.mu.Unlock()
}

// search runs the engine search so that an engine reload can interrupt it.
// An interrupted search's move is dropped: the reloaded engine searches
// again.
func (g *gameRunner) search(ctx context.Context, req engine.SearchRequest) (*engine.Result, error) {
	sctx, cancel := context.WithCancel(ctx)
	if d := searchDeadline(req); d > 0 {
		sctx, cancel = context.WithTimeout(ctx, d)
	}
	defer cancel()
	g.mu.Lock()
	if g.ended {
		g.mu.Unlock()
		return nil, errGameOver
	}
	if g.reloadPending {
		g.mu.Unlock()
		return nil, errReloading
	}
	g.searchCancel = cancel
	g.mu.Unlock()
	res, err := g.eng.Search(sctx, req)
	g.mu.Lock()
	g.searchCancel = nil
	reloading, ended := g.reloadPending, g.ended
	g.mu.Unlock()
	if ended {
		return nil, errGameOver
	}
	if reloading && ctx.Err() == nil {
		return nil, errReloading
	}
	if err != nil && ctx.Err() == nil && errors.Is(sctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w (%v)", errEngineHung, err)
	}
	return res, err
}

// errEngineHung means the engine was given far longer than its search could
// take and did not answer, not even when told to stop.
var errEngineHung = errors.New("engine stopped answering")

// searchHangMargin is how long past the end of its time an engine is waited
// for before it counts as hung.
const searchHangMargin = 5 * time.Second

// searchDeadline is how long a search may take before the engine counts as
// hung: all the time the search could use, and a margin. Without it a hung
// engine would hold the game's runner, its slot and its threads for good,
// long after the game was lost on time. 0: no limit (a search limited by
// depth or nodes alone).
func searchDeadline(req engine.SearchRequest) time.Duration {
	l := req.Limits
	ms := l.MoveTime
	if ms <= 0 {
		ms = l.BTime + l.BInc
		if req.WhiteToMove {
			ms = l.WTime + l.WInc
		}
	}
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms)*time.Millisecond + searchHangMargin
}

func (g *gameRunner) applyEGTBDrawResign(cfg *config.Config, res *engine.Result) *engine.Result {
	if g.lastEGTBWDL == nil {
		return res
	}
	dr := cfg.Engine.DrawOrResign
	switch *g.lastEGTBWDL {
	case -2:
		if dr.ResignEnabled && dr.ResignForEGTBMinusTwo {
			res.Resign = true
		}
	case 0:
		if dr.OfferDrawEnabled && dr.OfferDrawForEGTBZero {
			res.DrawOffer = true
		}
	}
	return res
}

func (g *gameRunner) shouldResign(cfg *config.Config) bool {
	dr := cfg.Engine.DrawOrResign
	n := dr.ResignMoves
	if !dr.ResignEnabled || n <= 0 || len(g.scores) < n {
		return false
	}
	for _, s := range g.scores[len(g.scores)-n:] {
		if s > dr.ResignScore {
			return false
		}
	}
	return true
}

func (g *gameRunner) shouldOfferDraw(cfg *config.Config) bool {
	dr := cfg.Engine.DrawOrResign
	n := dr.OfferDrawMoves
	if !dr.OfferDrawEnabled || n <= 0 || len(g.scores) < n {
		return false
	}
	if g.board == nil || pieceCount(g.board.Position()) > dr.OfferDrawPieces {
		return false
	}
	for _, s := range g.scores[len(g.scores)-n:] {
		if s > dr.OfferDrawScore || s < -dr.OfferDrawScore {
			return false
		}
	}
	return true
}

func pieceCount(p *chess.Position) int {
	return len(p.Board().SquareMap())
}
