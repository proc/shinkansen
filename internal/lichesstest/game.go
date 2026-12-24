package lichesstest

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/notnil/chess"
)

type ctxKey int

const ctxAccount ctxKey = 0

func withAccount(ctx context.Context, a *Account) context.Context {
	return context.WithValue(ctx, ctxAccount, a)
}

func account(r *http.Request) *Account {
	a, _ := r.Context().Value(ctxAccount).(*Account)
	return a
}

// GameOpts describes a game to start.
type GameOpts struct {
	ID           string // made up when empty
	White, Black *Account
	// Initial and Increment are the clock; with both zero the game has none.
	Initial, Increment time.Duration
	Rated              bool
	Source             string // "friend" (default), "arena", ...
	FEN                string // start position; empty for the usual one
	// MaxPlies ends the game once that many plies were played (0: no limit),
	// with EndStatus ("draw" by default) and EndWinner ("white", "black" or
	// none).
	MaxPlies  int
	EndStatus string
	EndWinner string
}

// Chat is one chat line posted to a game.
type Chat struct {
	At               time.Time
	User, Room, Text string
}

// Game is a game on the fake server.
type Game struct {
	ID   string
	opts GameOpts
	s    *Server

	board  *chess.Game
	moves  []string
	status string // created, started, then a final one
	winner string
	clock  [2]time.Duration // white, black: what was left when the turn began
	turnAt time.Time
	// offers by white, black.
	draw, takeback [2]bool
	gone           bool // opponentGone was sent

	subs       []*sub
	chats      []Chat
	rejected   []string
	late       []string       // moves sent after the game ended
	streamOpen map[string]int // by account id
	streamsNow map[string]int
	streamsMax map[string]int
	moveTimes  []time.Time

	flag, script *time.Timer
	done         chan struct{}
	createdAt    time.Time
}

func (g *Game) over() bool {
	return g.status != "created" && g.status != "started"
}

func (g *Game) colorOf(a *Account) string {
	switch a {
	case g.opts.White:
		return "white"
	case g.opts.Black:
		return "black"
	}
	return ""
}

// toMove is 0 for white, 1 for black.
func (g *Game) toMove() int {
	if g.board.Position().Turn() == chess.White {
		return 0
	}
	return 1
}

func (g *Game) player(i int) *Account {
	if i == 0 {
		return g.opts.White
	}
	return g.opts.Black
}

func (g *Game) hasClock() bool { return g.opts.Initial > 0 || g.opts.Increment > 0 }

// running reports whether clocks run: from the third ply on.
func (g *Game) running() bool { return g.hasClock() && len(g.moves) >= 2 && !g.over() }

// left is what side i has on its clock now.
func (g *Game) left(i int, now time.Time) time.Duration {
	d := g.clock[i]
	if g.running() && g.toMove() == i {
		d -= now.Sub(g.turnAt)
	}
	return max(d, 0)
}

func (g *Game) speed() string {
	if !g.hasClock() {
		return "correspondence"
	}
	est := g.opts.Initial + 40*g.opts.Increment
	switch {
	case est < 30*time.Second:
		return "ultraBullet"
	case est < 3*time.Minute:
		return "bullet"
	case est < 8*time.Minute:
		return "blitz"
	case est < 25*time.Minute:
		return "rapid"
	}
	return "classical"
}

func (g *Game) variant() map[string]any {
	if g.opts.FEN != "" {
		return map[string]any{"key": "fromPosition", "name": "From Position", "short": "FEN"}
	}
	return map[string]any{"key": "standard", "name": "Standard", "short": "Std"}
}

func (g *Game) stateJSON(now time.Time) map[string]any {
	m := map[string]any{
		"type": "gameState", "moves": strings.Join(g.moves, " "),
		"wtime": g.left(0, now).Milliseconds(), "btime": g.left(1, now).Milliseconds(),
		"winc": g.opts.Increment.Milliseconds(), "binc": g.opts.Increment.Milliseconds(),
		"status": g.status,
		"wdraw":  g.draw[0], "bdraw": g.draw[1], "wtakeback": g.takeback[0], "btakeback": g.takeback[1],
	}
	if !g.hasClock() {
		m["wtime"], m["btime"] = int64(86400000), int64(86400000)
	}
	if g.winner != "" {
		m["winner"] = g.winner
	}
	return m
}

func (g *Game) fullJSON(now time.Time) map[string]any {
	m := map[string]any{
		"type": "gameFull", "id": g.ID, "variant": g.variant(), "speed": g.speed(), "rated": g.opts.Rated,
		"createdAt": g.createdAt.UnixMilli(),
		"white":     g.opts.White.playerJSON(), "black": g.opts.Black.playerJSON(),
		"initialFen": "startpos", "perf": map[string]any{"name": g.speed()},
		"state": g.stateJSON(now),
	}
	if g.opts.FEN != "" {
		m["initialFen"] = g.opts.FEN
	}
	if g.hasClock() {
		m["clock"] = map[string]any{"initial": g.opts.Initial.Milliseconds(), "increment": g.opts.Increment.Milliseconds()}
	} else {
		m["daysPerTurn"] = 1
	}
	return m
}

// eventInfo is the game as the event stream and /api/account/playing give it.
func (g *Game) eventInfo(a *Account) map[string]any {
	color := g.colorOf(a)
	opp := g.opts.Black
	if color == "black" {
		opp = g.opts.White
	}
	source := g.opts.Source
	if source == "" {
		source = "friend"
	}
	return map[string]any{
		"gameId": g.ID, "id": g.ID, "fullId": g.ID + "xxxx", "color": color, "speed": g.speed(),
		"source": source, "rated": g.opts.Rated, "variant": g.variant(),
		"hasMoved": len(g.moves) >= 2, "isMyTurn": g.player(g.toMove()) == a,
		"opponent": map[string]any{"id": opp.ID, "username": opp.Name, "rating": opp.Rating},
		"status":   map[string]any{"name": g.status},
	}
}

// StartGame starts a game and tells both players' event streams.
func (s *Server) StartGame(o GameOpts) *Game {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startGame(o)
}

func (s *Server) startGame(o GameOpts) *Game {
	if o.ID == "" {
		o.ID = s.newID("gm")
	}
	if o.EndStatus == "" {
		o.EndStatus = "draw"
	}
	opts := []func(*chess.Game){chess.UseNotation(chess.UCINotation{})}
	if o.FEN != "" {
		f, err := chess.FEN(o.FEN)
		if err != nil {
			s.t.Fatalf("lichesstest: bad FEN %q: %v", o.FEN, err)
		}
		opts = append(opts, f)
	}
	g := &Game{
		ID: o.ID, opts: o, s: s, board: chess.NewGame(opts...), status: "started",
		clock:      [2]time.Duration{o.Initial, o.Initial},
		streamOpen: map[string]int{}, streamsNow: map[string]int{}, streamsMax: map[string]int{},
		done: make(chan struct{}), createdAt: time.Now(), turnAt: time.Now(),
	}
	s.games[g.ID] = g
	for _, a := range []*Account{o.White, o.Black} {
		a.event(map[string]any{"type": "gameStart", "game": g.eventInfo(a)})
	}
	g.afterChange()
	return g
}

// push sends a line to every stream of the game. Holds s.mu.
func (g *Game) push(v any) {
	line := mustJSON(v)
	for _, b := range g.subs {
		b.send(line)
	}
}

func (g *Game) stopTimers() {
	if g.flag != nil {
		g.flag.Stop()
	}
	if g.script != nil {
		g.script.Stop()
	}
}

// afterChange follows every change of position: it ends a decided game,
// arms the flag and has a scripted player move. Holds s.mu.
func (g *Game) afterChange() {
	g.stopTimers()
	if g.over() {
		return
	}
	switch g.board.Outcome() {
	case chess.NoOutcome:
	case chess.Draw:
		st := "draw"
		if g.board.Method() == chess.Stalemate {
			st = "stalemate"
		}
		g.end(st, "")
		return
	case chess.WhiteWon:
		g.end("mate", "white")
		return
	case chess.BlackWon:
		g.end("mate", "black")
		return
	}
	if g.opts.MaxPlies > 0 && len(g.moves) >= g.opts.MaxPlies {
		g.end(g.opts.EndStatus, g.opts.EndWinner)
		return
	}
	ply, side := len(g.moves), g.toMove()
	if g.running() {
		g.flag = time.AfterFunc(g.clock[side], func() {
			g.s.mu.Lock()
			defer g.s.mu.Unlock()
			if !g.over() && len(g.moves) == ply {
				g.clock[side] = 0
				g.end("outoftime", []string{"black", "white"}[side])
			}
		})
	}
	if sc := g.player(side).Script; sc != nil {
		g.script = time.AfterFunc(sc.Think, func() {
			g.s.mu.Lock()
			defer g.s.mu.Unlock()
			if g.over() || len(g.moves) != ply || g.toMove() != side {
				return
			}
			pick := sc.Pick
			if pick == nil {
				pick = DefaultPick
			}
			if m := pick(g.board.Position(), ply); m != nil {
				g.apply(side, chess.UCINotation{}.Encode(g.board.Position(), m))
			}
		})
	}
}

// apply plays a move for side, which must be to move. Holds s.mu.
func (g *Game) apply(side int, move string) error {
	now := time.Now()
	if err := g.board.MoveStr(move); err != nil {
		return err
	}
	if g.running() {
		g.clock[side] = max(g.clock[side]-now.Sub(g.turnAt), 0) + g.opts.Increment
	}
	g.moves = append(g.moves, move)
	g.moveTimes = append(g.moveTimes, now)
	g.turnAt = now
	// A move answers the offers on the table.
	g.draw[1-side], g.takeback = false, [2]bool{}
	g.afterChange()
	if !g.over() {
		g.push(g.stateJSON(now))
	}
	return nil
}

// end finishes the game: a last state for every stream, which then closes.
func (g *Game) end(status, winner string) {
	if g.over() {
		return
	}
	g.status, g.winner = status, winner
	g.stopTimers()
	g.push(g.stateJSON(time.Now()))
	for _, b := range g.subs {
		close(b.end)
	}
	g.subs = nil
	for _, a := range []*Account{g.opts.White, g.opts.Black} {
		a.event(map[string]any{"type": "gameFinish", "game": g.eventInfo(a)})
	}
	close(g.done)
}

// rebuild replays the move list, after a takeback.
func (g *Game) rebuild(moves []string) {
	opts := []func(*chess.Game){chess.UseNotation(chess.UCINotation{})}
	if g.opts.FEN != "" {
		f, _ := chess.FEN(g.opts.FEN)
		opts = append(opts, f)
	}
	g.board, g.moves = chess.NewGame(opts...), nil
	for _, m := range moves {
		_ = g.board.MoveStr(m)
		g.moves = append(g.moves, m)
	}
}

// ---- what tests do to a game ----

// Done is closed when the game is over.
func (g *Game) Done() <-chan struct{} { return g.done }

// Wait waits for the game to end and returns its status and winner. It
// fails the test when the game takes longer than timeout.
func (g *Game) Wait(timeout time.Duration) (status, winner string) {
	g.s.t.Helper()
	select {
	case <-g.done:
	case <-time.After(timeout):
		g.s.mu.Lock()
		n, st := len(g.moves), g.status
		g.s.mu.Unlock()
		g.s.t.Fatalf("lichesstest: game %s still %s after %s (%d plies)", g.ID, st, timeout, n)
	}
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return g.status, g.winner
}

// WaitPlies waits until at least n plies were played.
func (g *Game) WaitPlies(n int, timeout time.Duration) {
	g.s.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		g.s.mu.Lock()
		have, over := len(g.moves), g.over()
		g.s.mu.Unlock()
		if have >= n {
			return
		}
		if over || time.Now().After(deadline) {
			g.s.t.Fatalf("lichesstest: game %s reached %d of %d plies (over: %v)", g.ID, have, n, over)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (g *Game) Moves() []string {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return append([]string(nil), g.moves...)
}

// MoveTimes is when each ply was played.
func (g *Game) MoveTimes() []time.Time {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return append([]time.Time(nil), g.moveTimes...)
}

func (g *Game) Status() (status, winner string) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return g.status, g.winner
}

// Clock is what each side has left now.
func (g *Game) Clock() (white, black time.Duration) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	now := time.Now()
	return g.left(0, now), g.left(1, now)
}

func (g *Game) Chats() []Chat {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return append([]Chat(nil), g.chats...)
}

// Rejected lists the moves the server refused as illegal or out of turn
// while the game was being played.
func (g *Game) Rejected() []string {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return append([]string(nil), g.rejected...)
}

// StreamOpens is how many times a's game stream was opened, and
// MaxStreams the most it had open at once.
func (g *Game) StreamOpens(a *Account) int {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return g.streamOpen[a.ID]
}

func (g *Game) MaxStreams(a *Account) int {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	return g.streamsMax[a.ID]
}

// DropStreams cuts every open stream of the game, as a network fault would.
func (g *Game) DropStreams() {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	for _, b := range g.subs {
		b.drop()
	}
	g.subs = nil
}

// End finishes the game with a status and winner of the test's choosing.
func (g *Game) End(status, winner string) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	g.end(status, winner)
}

// Say posts a chat line as someone else.
func (g *Game) Say(room, user, text string) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	g.push(map[string]any{"type": "chatLine", "room": room, "username": user, "text": text})
}

// OfferDraw has a's side offer a draw; ProposeTakeback has it ask for one.
func (g *Game) OfferDraw(a *Account) { g.offer(a, &g.draw) }

func (g *Game) ProposeTakeback(a *Account) { g.offer(a, &g.takeback) }

func (g *Game) offer(a *Account, flags *[2]bool) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	if g.over() {
		return
	}
	i := 0
	if g.colorOf(a) == "black" {
		i = 1
	}
	flags[i] = true
	g.push(g.stateJSON(time.Now()))
}

// OpponentGone tells the streams the opponent left, and that victory can
// be claimed in the given number of seconds.
func (g *Game) OpponentGone(seconds int) {
	g.s.mu.Lock()
	defer g.s.mu.Unlock()
	g.gone = true
	g.push(map[string]any{"type": "opponentGone", "gone": true, "claimWinInSeconds": seconds})
}

// ---- endpoints ----

func (s *Server) gameRoutes(mux *http.ServeMux) {
	// find answers 404 itself when there is no such game for the account.
	find := func(w http.ResponseWriter, r *http.Request) (*Game, *Account, int) {
		a := account(r)
		g := s.games[r.PathValue("id")]
		if g == nil || g.colorOf(a) == "" {
			writeJSON(w, 404, map[string]any{"error": "No such game"})
			return nil, nil, 0
		}
		i := 0
		if g.colorOf(a) == "black" {
			i = 1
		}
		return g, a, i
	}
	mux.HandleFunc("GET /api/bot/game/stream/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		g, a, _ := find(w, r)
		if g == nil {
			s.mu.Unlock()
			return
		}
		b := newSub(a)
		b.send(mustJSON(g.fullJSON(time.Now())))
		g.streamOpen[a.ID]++
		g.streamsNow[a.ID]++
		g.streamsMax[a.ID] = max(g.streamsMax[a.ID], g.streamsNow[a.ID])
		if g.over() {
			close(b.end)
		} else {
			g.subs = append(g.subs, b)
		}
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			g.streamsNow[a.ID]--
			for i, o := range g.subs {
				if o == b {
					g.subs = append(g.subs[:i], g.subs[i+1:]...)
					break
				}
			}
			s.mu.Unlock()
		}()
		s.serve(w, r, b)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/move/{move}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, i := find(w, r)
		if g == nil {
			return
		}
		mv := r.PathValue("move")
		if g.over() {
			// Nothing wrong with the bot: the game ended under its move.
			g.late = append(g.late, mv)
			bad(w, "Not your turn, or game already over")
			return
		}
		if g.toMove() != i {
			g.rejected = append(g.rejected, mv+" (not your turn)")
			bad(w, "Not your turn, or game already over")
			return
		}
		if r.URL.Query().Get("offeringDraw") == "true" {
			g.draw[i] = true
		}
		if err := g.apply(i, mv); err != nil {
			g.rejected = append(g.rejected, mv+" (illegal)")
			bad(w, "Piece on "+mv+" cannot move there")
			return
		}
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/chat", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		s.mu.Lock()
		defer s.mu.Unlock()
		g, a, _ := find(w, r)
		if g == nil {
			return
		}
		c := Chat{At: time.Now(), User: a.Name, Room: r.Form.Get("room"), Text: r.Form.Get("text")}
		g.chats = append(g.chats, c)
		g.push(map[string]any{"type": "chatLine", "room": c.Room, "username": c.User, "text": c.Text})
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/abort", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, _ := find(w, r)
		if g == nil {
			return
		}
		if g.over() || len(g.moves) >= 2 {
			bad(w, "This game cannot be aborted")
			return
		}
		g.end("aborted", "")
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/resign", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, i := find(w, r)
		if g == nil {
			return
		}
		if g.over() {
			bad(w, "This game cannot be resigned")
			return
		}
		g.end("resign", []string{"black", "white"}[i])
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/claim-victory", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, i := find(w, r)
		if g == nil {
			return
		}
		if g.over() || !g.gone {
			bad(w, "The opponent has not left")
			return
		}
		g.end("timeout", []string{"white", "black"}[i])
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/draw/{answer}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, i := find(w, r)
		if g == nil {
			return
		}
		if g.over() {
			bad(w, "The game is over")
			return
		}
		switch yes := r.PathValue("answer") == "yes"; {
		case yes && g.draw[1-i]:
			g.end("draw", "")
		case yes:
			g.draw[i] = true
			g.push(g.stateJSON(time.Now()))
		default:
			g.draw[1-i] = false
			g.push(g.stateJSON(time.Now()))
		}
		ok(w)
	})
	mux.HandleFunc("POST /api/bot/game/{id}/takeback/{answer}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		g, _, i := find(w, r)
		if g == nil {
			return
		}
		if g.over() {
			bad(w, "The game is over")
			return
		}
		yes := r.PathValue("answer") == "yes"
		if yes && g.takeback[1-i] && len(g.moves) > 0 {
			// Back to the last position in which the one who asked was to move.
			n := len(g.moves) - 1
			if g.toMove() == 1-i && n > 0 {
				n--
			}
			g.rebuild(g.moves[:n])
			g.takeback, g.turnAt = [2]bool{}, time.Now()
			g.afterChange()
		} else {
			g.takeback[1-i] = false
		}
		g.push(g.stateJSON(time.Now()))
		ok(w)
	})
}
