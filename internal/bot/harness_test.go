package bot

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
	"shinkansen/internal/lichesstest"
)

// The fake UCI engine these tests play with is this test binary.
func TestMain(m *testing.M) {
	lichesstest.RunFakeEngineIfAsked()
	os.Exit(m.Run())
}

// harnessBot starts a bot for acct on the fake lichess, stopped when the
// test ends, and returns it with the records of the games it finishes.
func harnessBot(t *testing.T, s *lichesstest.Server, acct *lichesstest.Account, eng config.EngineConfig, mod func(*config.Config)) (*Bot, chan GameRecord) {
	t.Helper()
	cfg := config.Default()
	cfg.Name, cfg.Token, cfg.URL = acct.Name, acct.Token, s.URL
	cfg.Engine = eng
	cfg.MoveOverhead = 50
	cfg.LogGames = false
	if mod != nil {
		mod(cfg)
	}
	b := New(acct.ID, cfg, NewHub())
	finished := make(chan GameRecord, 16)
	b.OnGameFinished = func(r GameRecord) {
		select {
		case finished <- r:
		default:
		}
	}
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopped := make(chan struct{})
		go func() { b.Stop(false); b.Wait(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(20 * time.Second):
			t.Error("the bot did not stop within 20 s")
		}
		if t.Failed() {
			for _, e := range b.Logs() {
				t.Logf("bot log: [%s] %s", e.Level, e.Message)
			}
		}
	})
	waitFor(t, 10*time.Second, "the bot to be running", func() bool { return b.Status() == StatusRunning })
	waitFor(t, 10*time.Second, "the event stream", func() bool { return acct.EventStreamOpens() > 0 })
	return b, finished
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(timeout); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func record(t *testing.T, ch chan GameRecord) GameRecord {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the bot recorded no finished game")
		return GameRecord{}
	}
}

// hellos counts the bot's greetings to the players.
func hellos(g *lichesstest.Game) int {
	n := 0
	for _, c := range g.Chats() {
		if c.Room == "player" && strings.HasPrefix(c.Text, "Hi! I'm") {
			n++
		}
	}
	return n
}

func noViolations(t *testing.T, logPath string) []string {
	t.Helper()
	log := lichesstest.EngineLog(t, logPath)
	for _, v := range lichesstest.Violations(log) {
		t.Errorf("UCI protocol violation: %s", v)
	}
	return log
}

// A whole game against a scripted opponent, with a pondering UCI engine.
func TestHarnessGameWithPonderingEngine(t *testing.T) {
	for _, color := range []string{"white", "black"} {
		t.Run(color, func(t *testing.T) {
			s := lichesstest.New(t)
			me := s.AddBot("TestBot", "tok")
			opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 5 * time.Millisecond})
			eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 5 * time.Millisecond, Ponder: true})
			_, finished := harnessBot(t, s, me, eng, nil)

			o := lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute, Increment: 2 * time.Second,
				Rated: true, MaxPlies: 40, EndStatus: "resign", EndWinner: color}
			if color == "black" {
				o.White, o.Black = opp, me
			}
			g := s.StartGame(o)
			if st, _ := g.Wait(30 * time.Second); st != "resign" {
				t.Fatalf("game ended with %s", st)
			}
			r := record(t, finished)
			if r.Result != "win" || r.Color != color || r.Opponent != "Human1" || r.Moves != 40 {
				t.Errorf("unexpected record %+v", r)
			}
			if rej := g.Rejected(); len(rej) > 0 {
				t.Errorf("lichess refused moves: %v", rej)
			}
			waitFor(t, 5*time.Second, "the goodbye", func() bool {
				for _, c := range g.Chats() {
					if c.Text == "Good game!" {
						return true
					}
				}
				return false
			})
			if n := hellos(g); n != 1 {
				t.Errorf("greeted %d times; chat: %+v", n, g.Chats())
			}
			log := noViolations(t, logPath)
			if hits := len(lichesstest.Sent(log, "ponderhit")); hits < 10 {
				t.Errorf("only %d ponder hits in a game where every ponder move is played", hits)
			}
			if u := s.Unhandled(); len(u) > 0 {
				t.Errorf("requests to endpoints the fake lacks: %v", u)
			}
		})
	}
}

// A ponder move the opponent never plays: every ponder search is stopped
// and its bestmove must not be taken for the next search's.
func TestHarnessPonderMisses(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 5 * time.Millisecond})
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 5 * time.Millisecond, PonderMiss: true})
	harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: opp, Black: me, Initial: 3 * time.Minute, MaxPlies: 40})
	g.Wait(30 * time.Second)
	if rej := g.Rejected(); len(rej) > 0 {
		t.Errorf("lichess refused moves: %v", rej)
	}
	log := noViolations(t, logPath)
	if n := len(lichesstest.Sent(log, "ponderhit")); n > 0 {
		t.Errorf("%d ponder hits, want none", n)
	}
}

// Streams break; the game goes on, with one stream at a time, one greeting
// and no move sent twice.
func TestHarnessStreamDrops(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 20 * time.Millisecond})
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 20 * time.Millisecond, Ponder: true})
	_, finished := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute, MaxPlies: 60})
	g.WaitPlies(6, 20*time.Second)
	g.DropStreams()
	g.WaitPlies(14, 20*time.Second)
	me.DropEventStream()
	g.WaitPlies(22, 20*time.Second)
	g.DropStreams()
	if st, _ := g.Wait(60 * time.Second); st != "draw" {
		t.Fatalf("game ended with %s", st)
	}
	if r := record(t, finished); r.Result != "draw" || r.Moves != 60 {
		t.Errorf("unexpected record %+v", r)
	}
	if rej := g.Rejected(); len(rej) > 0 {
		t.Errorf("lichess refused moves: %v", rej)
	}
	if n := g.StreamOpens(me); n != 3 {
		t.Errorf("game stream opened %d times, want 3", n)
	}
	if n := g.MaxStreams(me); n != 1 {
		t.Errorf("%d game streams open at once", n)
	}
	if n := hellos(g); n != 1 {
		t.Errorf("greeted %d times", n)
	}
	noViolations(t, logPath)
}

// A move request that fails on the way (a 5xx, a timeout) is sent again: the
// position has not changed, so nothing else would ever make the bot move.
func TestHarnessMoveRequestFails(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{})
	harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 5 * time.Second, MaxPlies: 20})
	g.WaitPlies(8, 20*time.Second)
	s.AddFault(lichesstest.Fault{Method: "POST", PathContains: "/move/", Status: 503, Times: 1})
	if st, winner := g.Wait(30 * time.Second); st != "draw" {
		t.Fatalf("game ended with %s (winner %q) after one failed move request", st, winner)
	}
	if rej := g.Rejected(); len(rej) > 0 {
		t.Errorf("lichess refused moves: %v", rej)
	}
}

// A move lichess never answers is sent again long before the request times
// out (game rwC3hJPM was lost on time with 30 s left while waiting for that).
// A late copy may still arrive after the game has gone on: it does no harm.
func TestHarnessMoveNeverAnswered(t *testing.T) {
	for name, f := range map[string]lichesstest.Fault{
		"lost": {Status: 503, Delay: 20 * time.Second},
		"late": {Delay: 1500 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			s := lichesstest.New(t)
			me := s.AddBot("TestBot", "tok")
			opp := s.AddPlayer("Human1", 1600, nil)
			eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{})
			b, _ := harnessBot(t, s, me, eng, nil)
			g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 8 * time.Second, MaxPlies: 60})
			g.WaitPlies(8, 20*time.Second)
			f.Method, f.PathContains, f.Times = "POST", "/move/", 1
			s.AddFault(f)
			if st, winner := g.Wait(30 * time.Second); st != "draw" {
				t.Fatalf("game ended with %s (winner %q)", st, winner)
			}
			resent := false
			for _, e := range b.Logs() {
				resent = resent || strings.HasPrefix(e.Message, "No answer to move")
			}
			if !resent {
				t.Error("the log does not mention the resent move")
			}
		})
	}
}

// Lichess answers a chat message with 429: moves must still go out.
func TestHarnessChatRateLimitDoesNotStopMoves(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 100 * time.Millisecond})
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 20 * time.Millisecond})
	s.AddFault(lichesstest.Fault{Method: "POST", PathContains: "/chat", Status: 429, RetryAfter: 60, Times: 1})
	harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 2 * time.Minute, MaxPlies: 40}) // not a fast game: those are not greeted
	if st, winner := g.Wait(30 * time.Second); st != "draw" {
		t.Fatalf("game ended with %s (winner %q) after a 429 on chat", st, winner)
	}
	limited := false
	for _, r := range s.Requests() {
		limited = limited || r.Status == 429
	}
	if !limited {
		t.Error("no chat message was answered with 429: the test did not exercise the limit")
	}
}

// The engine process dies mid-game: a new one takes over.
func TestHarnessEngineDies(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{DieAt: 4})
	harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 30 * time.Second, MaxPlies: 12})
	if st, winner := g.Wait(30 * time.Second); st != "draw" {
		// Every new engine dies at its fourth search too, so the game needs
		// two of them: enough to see the restart work.
		t.Fatalf("game ended with %s (winner %q)", st, winner)
	}
	if n := len(lichesstest.Sent(lichesstest.EngineLog(t, logPath), "ucinewgame")); n != 2 {
		t.Errorf("%d engines were started, want 2", n)
	}
}

// The engine stops answering. That game is lost on time, but its runner must
// not wait for the engine for ever: it would keep the game's slot and its
// share of the threads, and a graceful stop would never finish.
func TestHarnessEngineHangs(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{HangAt: 4})
	b, _ := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 2 * time.Second, MaxPlies: 12})
	if st, _ := g.Wait(30 * time.Second); st != "outoftime" {
		t.Errorf("game ended with %s, want outoftime: the engine is scripted to hang", st)
	}
	// The clock, the margin, and the 10 s an engine gets to answer stop.
	waitFor(t, 30*time.Second, "the game runner to end", func() bool { return len(b.Snapshot().Games) == 0 })
}

// An illegal engine move is replaced by a legal one.
func TestHarnessIllegalEngineMove(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{IllegalAt: 3})
	harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 30 * time.Second, MaxPlies: 12})
	g.Wait(30 * time.Second)
	if rej := g.Rejected(); len(rej) != 1 || !strings.HasPrefix(rej[0], "a1a1") {
		t.Errorf("refused moves: %v, want only a1a1", rej)
	}
	if n := len(g.Moves()); n != 12 {
		t.Errorf("%d plies played, want 12", n)
	}
}

// Stopping the bot mid-game ends the engine process and the streams.
func TestHarnessStopMidGame(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 30 * time.Millisecond})
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 30 * time.Millisecond, Ponder: true})
	b, _ := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: time.Minute})
	g.WaitPlies(8, 20*time.Second)
	stopped := make(chan struct{})
	go func() { b.Stop(false); b.Wait(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(15 * time.Second):
		t.Fatal("the bot did not stop")
	}
	log := noViolations(t, logPath)
	if last := log[len(log)-1]; last != "< quit" {
		t.Errorf("the engine's last line was %q, want quit", last)
	}
	n := len(g.Moves())
	time.Sleep(300 * time.Millisecond)
	if m := len(g.Moves()); m > n+1 {
		t.Errorf("the game went on after the bot stopped: %d then %d plies", n, m)
	}
}

// The opponent never makes a first move: the bot aborts.
func TestHarnessAbortsWhenOpponentDoesNotStart(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: time.Hour})
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{})
	_, finished := harnessBot(t, s, me, eng, func(c *config.Config) { c.AbortTime = 1 })
	g := s.StartGame(lichesstest.GameOpts{White: opp, Black: me, Initial: time.Minute * 3})
	if st, _ := g.Wait(15 * time.Second); st != "aborted" {
		t.Fatalf("game ended with %s", st)
	}
	if r := record(t, finished); r.Result != "aborted" {
		t.Errorf("unexpected record %+v", r)
	}
}

// The opponent leaves: the bot claims the win when lichess allows it.
func TestHarnessClaimsVictory(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	// The opponent plays its first moves and then thinks forever.
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{})
	_, finished := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute})
	g.WaitPlies(6, 20*time.Second)
	opp.SetThink(time.Hour)
	time.Sleep(200 * time.Millisecond)
	g.OpponentGone(1)
	st, winner := g.Wait(20 * time.Second)
	if st != "timeout" || winner != "white" {
		t.Fatalf("game ended with %s, winner %q", st, winner)
	}
	if r := record(t, finished); r.Result != "win" {
		t.Errorf("unexpected record %+v", r)
	}
}

// A takeback the bot accepts: it moves again in the earlier position.
func TestHarnessTakeback(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 150 * time.Millisecond})
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 10 * time.Millisecond, Ponder: true})
	harnessBot(t, s, me, eng, func(c *config.Config) { c.MaxTakebacksAccepted = 1 })
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute, MaxPlies: 30})
	g.WaitPlies(9, 20*time.Second) // the bot has just moved; the opponent is thinking
	g.ProposeTakeback(opp)
	if st, _ := g.Wait(60 * time.Second); st != "draw" {
		t.Fatalf("game ended with %s", st)
	}
	if rej := g.Rejected(); len(rej) > 0 {
		t.Errorf("lichess refused moves: %v", rej)
	}
	noViolations(t, logPath)
}

// Two bots in one process play each other after one challenges the other.
func TestHarnessTwoBotsPlayEachOther(t *testing.T) {
	s := lichesstest.New(t)
	a, b := s.AddBot("BotA", "tok-a"), s.AddBot("BotB", "tok-b")
	engA, logA := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 5 * time.Millisecond, Ponder: true})
	engB, logB := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 5 * time.Millisecond, Ponder: true})
	botA, finA := harnessBot(t, s, a, engA, nil)
	_, finB := harnessBot(t, s, b, engB, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := botA.SendChallenge(ctx, lichess.ChallengeRequest{Username: "BotB", Base: 180, Inc: 2, Color: "white"})
	if err != nil {
		t.Fatal(err)
	}
	var g *lichesstest.Game
	waitFor(t, 10*time.Second, "the challenge to be accepted", func() bool {
		for _, ch := range s.Challenges() {
			if ch.ID == c.ID {
				g = ch.Game()
			}
		}
		return g != nil
	})
	g.WaitPlies(40, 30*time.Second)
	g.End("resign", "white")
	ra, rb := record(t, finA), record(t, finB)
	if ra.Result != "win" || rb.Result != "loss" || ra.Opponent != "BOT BotB" || rb.Opponent != "BOT BotA" {
		t.Errorf("unexpected records %+v and %+v", ra, rb)
	}
	if rej := g.Rejected(); len(rej) > 0 {
		t.Errorf("lichess refused moves: %v", rej)
	}
	noViolations(t, logA)
	noViolations(t, logB)
}

// Lichess holds requests once its allowance is spent. Two bots playing fast
// games on one server must end up sharing one queue: after the first held
// moves, moves go out spaced so that lichess holds none, and nobody flags.
func TestHarnessThrottledFastGames(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 20 s")
	}
	s := lichesstest.New(t)
	s.SetThrottle(&lichesstest.Throttle{Burst: 8, Every: 300 * time.Millisecond})
	var games []*lichesstest.Game
	for _, name := range []string{"BotA", "BotB"} {
		me := s.AddBot(name, "tok-"+name)
		opp := s.AddPlayer("Human"+name, 1600, nil)
		eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{})
		harnessBot(t, s, me, eng, nil)
		games = append(games, s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: time.Minute, MaxPlies: 50}))
	}
	for _, g := range games {
		if st, winner := g.Wait(60 * time.Second); st != "draw" {
			t.Errorf("game %s ended with %s (winner %q)", g.ID, st, winner)
		}
	}
	var moves, held, lateHeld []time.Duration
	for _, r := range s.Requests() {
		if r.Method == "POST" && strings.Contains(r.Path, "/move/") {
			moves = append(moves, r.Held)
			if r.Held > 50*time.Millisecond {
				held = append(held, r.Held)
				if len(moves) > 25 {
					lateHeld = append(lateHeld, r.Held)
				}
			}
		}
	}
	t.Logf("%d moves, %d held: %v", len(moves), len(held), held)
	if len(held) == 0 {
		t.Error("lichess held no move: the test does not exercise the queue")
	}
	if len(lateHeld) > 2 {
		t.Errorf("%d moves were still held after the first 25: %v", len(lateHeld), lateHeld)
	}
}

// Lichess sends a waiting challenge again every time the event stream
// connects: it is queued once.
func TestHarnessChallengeReplayedOnReconnect(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 50 * time.Millisecond})
	other := s.AddPlayer("Human2", 1600, &lichesstest.Script{Challenge: "ignore"})
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 50 * time.Millisecond})
	b, _ := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute, MaxPlies: 60})
	g.WaitPlies(4, 20*time.Second)
	// The bot plays one game at a time: this one waits in the queue.
	c := s.Challenge(other, me, lichesstest.GameOpts{Initial: 3 * time.Minute, Increment: 2 * time.Second, MaxPlies: 4})
	waitFor(t, 10*time.Second, "the challenge to be queued", func() bool { return len(b.Snapshot().Queue) == 1 })
	for i := 2; i <= 3; i++ {
		me.DropEventStream()
		waitFor(t, 20*time.Second, "the event stream to reconnect", func() bool { return me.EventStreamOpens() == i })
		time.Sleep(200 * time.Millisecond)
	}
	if n := len(b.Snapshot().Queue); n != 1 {
		t.Errorf("the challenge is queued %d times", n)
	}
	g.Wait(60 * time.Second)
	if st, _ := c.WaitStatus(20 * time.Second); st != "accepted" {
		t.Errorf("the queued challenge was %s", st)
	}
	c.Game().Wait(30 * time.Second)
}

// The opponent resigns while the engine is deep in a long think. The search
// is stopped then, not left to run to its end with the game's slot and
// threads.
func TestHarnessGameEndsDuringSearch(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, nil)
	eng, logPath := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 25 * time.Second})
	b, fin := harnessBot(t, s, me, eng, nil)
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 10 * time.Minute})
	waitFor(t, 10*time.Second, "the engine to start searching", func() bool {
		b, _ := os.ReadFile(logPath)
		return strings.Contains(string(b), "< go")
	})
	g.End("resign", "white")
	start := time.Now()
	if r := record(t, fin); r.Result != "win" {
		t.Errorf("result %q, want win", r.Result)
	}
	waitFor(t, 8*time.Second, "the game runner to end", func() bool { return len(b.Snapshot().Games) == 0 })
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("the runner ended %v after the game: it waited for the search", d)
	}
	noViolations(t, logPath)
}

// The opponent asks for a takeback while the bot is thinking. The bot reads
// that only after its move, which answered it: a yes then would be a
// takeback proposal of its own.
func TestHarnessStaleTakebackIsNotAnswered(t *testing.T) {
	s := lichesstest.New(t)
	me := s.AddBot("TestBot", "tok")
	opp := s.AddPlayer("Human1", 1600, &lichesstest.Script{Think: 3 * time.Second})
	eng, _ := lichesstest.FakeEngine(t, lichesstest.EngineOpts{Delay: 1200 * time.Millisecond})
	harnessBot(t, s, me, eng, func(c *config.Config) { c.MaxTakebacksAccepted = 3 })
	g := s.StartGame(lichesstest.GameOpts{White: me, Black: opp, Initial: 3 * time.Minute, MaxPlies: 8})
	g.WaitPlies(2, 20*time.Second) // the bot is to move, and thinks for 1.2 s
	time.Sleep(300 * time.Millisecond)
	g.ProposeTakeback(opp)
	g.WaitPlies(3, 20*time.Second)
	time.Sleep(time.Second) // time to read the stale state
	for _, r := range s.Requests() {
		if strings.Contains(r.Path, "/takeback/") {
			t.Errorf("the bot answered a takeback its move had already answered: %s %s", r.Method, r.Path)
		}
	}
	if n := len(g.Moves()); n < 3 {
		t.Errorf("%d plies: the game went back", n)
	}
}
