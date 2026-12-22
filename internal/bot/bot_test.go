package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// fakeLichess simulates the Bot API closely enough to play a whole game.
type fakeLichess struct {
	t        *testing.T
	mu       sync.Mutex
	accepted chan string
	declined map[string]string
	botMoves chan string
	chats    []string
	board    *chess.Game
	plies    int // end the game after this many plies
	// drawOffers makes the opponent offer a draw with every move: lichess
	// then sends a second gameState for the same moves when the offer
	// flags change, which must not make the bot move again.
	drawOffers bool
	// lose ends the game with the bot flagged instead of the opponent
	// resigning.
	lose bool
}

func challengeJSON(id, variant string, rated bool) string {
	return fmt.Sprintf(`{"type":"challenge","challenge":{"id":%q,"status":"created",
		"challenger":{"id":"human1","name":"Human1","rating":1600},
		"destUser":{"id":"testbot","name":"TestBot","title":"BOT"},
		"variant":{"key":%q,"name":%q},"rated":%v,"speed":"blitz",
		"timeControl":{"type":"clock","limit":180,"increment":2,"show":"3+2"},"color":"random"}}`, id, variant, variant, rated)
}

func (f *fakeLichess) handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, s string) {
		if s != "" {
			var buf bytes.Buffer
			if err := json.Compact(&buf, []byte(s)); err != nil {
				f.t.Fatalf("bad test JSON: %v", err)
			}
			s = buf.String()
		}
		_, _ = w.Write([]byte(s + "\n"))
		w.(http.Flusher).Flush()
	}
	mux.HandleFunc("GET /api/account", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"id":"testbot","username":"TestBot","title":"BOT","perfs":{"blitz":{"rating":1500,"games":3}}}`))
	})
	mux.HandleFunc("GET /api/challenge", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"in":[],"out":[]}`))
	})
	mux.HandleFunc("GET /api/account/playing", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nowPlaying":[]}`))
	})
	mux.HandleFunc("GET /api/stream/event", func(w http.ResponseWriter, r *http.Request) {
		write(w, challengeJSON("cbad", "atomic", false))
		write(w, challengeJSON("c1", "standard", true))
		select {
		case id := <-f.accepted:
			write(w, fmt.Sprintf(`{"type":"gameStart","game":{"gameId":"g1","id":"g1","color":"white","speed":"blitz","source":"friend"}}`))
			_ = id
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Second):
			f.t.Error("challenge was never accepted")
			return
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
				write(w, "")
			}
		}
	})
	mux.HandleFunc("POST /api/challenge/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		f.accepted <- r.PathValue("id")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /api/challenge/{id}/decline", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.declined[r.PathValue("id")] = r.Form.Get("reason")
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /api/bot/game/{id}/chat", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.chats = append(f.chats, r.Form.Get("room")+":"+r.Form.Get("text"))
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("POST /api/bot/game/{id}/move/{move}", func(w http.ResponseWriter, r *http.Request) {
		mv := r.PathValue("move")
		f.mu.Lock()
		err := f.board.MoveStr(mv)
		f.mu.Unlock()
		if err != nil {
			f.t.Errorf("bot played illegal move %s: %v", mv, err)
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"illegal"}`))
			return
		}
		f.botMoves <- mv
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("GET /api/bot/game/stream/g1", func(w http.ResponseWriter, r *http.Request) {
		write(w, `{"type":"gameFull","id":"g1","variant":{"key":"standard","name":"Standard"},"speed":"blitz","rated":true,
			"white":{"id":"testbot","name":"TestBot","title":"BOT","rating":1500},
			"black":{"id":"human1","name":"Human1","rating":1600},
			"initialFen":"startpos","clock":{"initial":180000,"increment":2000},
			"state":{"type":"gameState","moves":"","wtime":180000,"btime":180000,"winc":2000,"binc":2000,"status":"started"}}`)
		write(w, `{"type":"chatLine","room":"player","username":"Human1","text":"!name"}`)
		write(w, `{"type":"chatLine","room":"spectator","username":"Watcher","text":"!eval"}`)
		state := func(status, winner string, flags ...string) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			var ms []string
			for _, m := range f.board.Moves() {
				ms = append(ms, m.String())
			}
			s := fmt.Sprintf(`{"type":"gameState","moves":%q,"wtime":170000,"btime":170000,"winc":2000,"binc":2000,"status":%q`, strings.Join(ms, " "), status)
			if winner != "" {
				s += fmt.Sprintf(`,"winner":%q`, winner)
			}
			for _, fl := range flags {
				s += fmt.Sprintf(`,%q:true`, fl)
			}
			return s + "}"
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case <-f.botMoves:
			case <-time.After(fakeGameTimeout / 4):
				f.t.Error("bot did not move")
				return
			}
			write(w, state("started", ""))
			f.mu.Lock()
			done := len(f.board.Moves()) >= f.plies || f.board.Outcome() != chess.NoOutcome
			if !done {
				// Opponent replies with its first legal move.
				_ = f.board.Move(f.board.ValidMoves()[0])
				done = f.board.Outcome() != chess.NoOutcome
			}
			f.mu.Unlock()
			if done && f.lose {
				write(w, state("outoftime", "black"))
				return
			}
			if done {
				write(w, state("resign", "white"))
				return
			}
			write(w, state("started", ""))
			if f.drawOffers {
				write(w, state("started", "", "bdraw"))
			}
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.t.Logf("unhandled %s %s", r.Method, r.URL.Path)
		w.WriteHeader(404)
	})
	return mux
}

// fakeGameTimeout is how long a fake game may take.
var fakeGameTimeout = 60 * time.Second

func runFakeGame(t *testing.T, engineCfg config.EngineConfig) {
	runFakeGameWith(t, engineCfg, false)
}

func runFakeGameWith(t *testing.T, engineCfg config.EngineConfig, drawOffers bool) {
	runFakeGameOpts(t, engineCfg, drawOffers, false, nil)
}

func runFakeGameOpts(t *testing.T, engineCfg config.EngineConfig, drawOffers, lose bool, saver LossSaver) {
	f := &fakeLichess{
		drawOffers: drawOffers, lose: lose,
		t: t, accepted: make(chan string, 1), declined: map[string]string{}, botMoves: make(chan string, 1),
		board: chess.NewGame(chess.UseNotation(chess.UCINotation{})), plies: 16,
	}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	cfg := config.Default()
	cfg.Name = "test"
	cfg.Token = "test-token"
	cfg.URL = srv.URL + "/"
	cfg.Engine = engineCfg
	cfg.MoveOverhead = 100

	b := New("test", cfg, NewHub())
	if saver != nil {
		b.lossSaver = saver
	}
	finished := make(chan GameRecord, 1)
	b.OnGameFinished = func(r GameRecord) { finished <- r }
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { b.Stop(false); b.Wait() }()

	select {
	case r := <-finished:
		want := "win"
		if lose {
			want = "loss"
		}
		if r.Result != want || r.Color != "white" || r.Opponent != "Human1" {
			t.Errorf("unexpected record %+v", r)
		}
		// The fake opponent plays its first legal move, so a lucky engine can
		// mate it early; just make sure a real game was played.
		if r.Moves < 8 {
			t.Errorf("game too short: %d plies", r.Moves)
		}
	case <-time.After(fakeGameTimeout):
		for _, e := range b.Logs() {
			t.Log(e.Message)
		}
		t.Fatal("game did not finish")
	}

	// The goodbye is sent in the background: it does not hold up the next game.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		f.mu.Lock()
		done := strings.Contains(strings.Join(f.chats, "\n"), "player:Good game!")
		f.mu.Unlock()
		if done {
			break
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.declined["cbad"] != "variant" {
		t.Errorf("atomic challenge: want decline reason variant, got %q", f.declined["cbad"])
	}
	joined := strings.Join(f.chats, "\n")
	for _, want := range []string{"player:Hi! I'm TestBot", "running", "spectator:Eval", "player:Good game!"} {
		if !strings.Contains(joined, want) {
			t.Errorf("chat missing %q; got:\n%s", want, joined)
		}
	}
	if s := b.Snapshot(); s.Stats.Wins+s.Stats.Losses != 1 {
		t.Errorf("stats: %+v", s.Stats)
	}
}

func TestPlaysGameWithHomemadeEngine(t *testing.T) {
	runFakeGame(t, config.EngineConfig{Protocol: "homemade", Name: "MaterialSearch", HomemadeOptions: map[string]any{"depth": 2}})
}

// Lichess repeats the game state when draw offer flags change; the bot
// moved once in that position already and must not move again (it used to
// resend its move for the old position and then random moves).
func TestDoesNotMoveTwiceOnRepeatedState(t *testing.T) {
	runFakeGameWith(t, config.EngineConfig{Protocol: "homemade", Name: "MaterialSearch", HomemadeOptions: map[string]any{"depth": 2}}, true)
}

func TestPlaysGameWithStockfish(t *testing.T) {
	path, err := exec.LookPath("stockfish")
	if err != nil {
		t.Skip("stockfish not installed")
	}
	runFakeGame(t, config.EngineConfig{
		Protocol: "uci", Name: path, Ponder: true,
		UCIOptions:    map[string]any{"Threads": 1, "Hash": 16},
		UCIGoCommands: config.GoCommands{MoveTime: 100},
	})
}

func TestDeclineReasons(t *testing.T) {
	cfg := config.Default()
	b := New("t", cfg, NewHub())
	b.games = map[string]*gameRunner{}
	b.recentBotCh = map[string][]time.Time{}
	var c struct {
		Challenge json.RawMessage `json:"challenge"`
	}
	_ = json.Unmarshal([]byte(challengeJSON("x", "standard", true)), &c)
	parse := func(mod func(m map[string]any)) string {
		var m map[string]any
		_ = json.Unmarshal(c.Challenge, &m)
		mod(m)
		raw, _ := json.Marshal(m)
		var lc lichess.Challenge
		if err := json.Unmarshal(raw, &lc); err != nil {
			t.Fatal(err)
		}
		return b.declineReason(cfg, &lc)
	}
	cases := []struct {
		name string
		mod  func(m map[string]any)
		want string
	}{
		{"ok", func(m map[string]any) {}, ""},
		{"variant", func(m map[string]any) { m["variant"] = map[string]any{"key": "horde"} }, "variant"},
		{"too slow", func(m map[string]any) {
			m["timeControl"] = map[string]any{"type": "clock", "limit": 7200, "increment": 0}
			m["speed"] = "classical"
		}, "tooSlow"},
		{"bot", func(m map[string]any) { m["challenger"].(map[string]any)["title"] = "BOT" }, ""},
		{"unlimited", func(m map[string]any) { m["timeControl"] = map[string]any{"type": "unlimited"} }, "timeControl"},
	}
	for _, tc := range cases {
		if got := parse(tc.mod); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	cfg.Challenge.MinRating = 1700
	if got := parse(func(m map[string]any) {}); got != "generic" {
		t.Errorf("min_rating: got %q", got)
	}
	cfg.Challenge.MinRating, cfg.Challenge.MaxRating = 1000, 1500
	if got := parse(func(m map[string]any) {}); got != "generic" {
		t.Errorf("max_rating: got %q", got)
	}
	cfg.Challenge.MaxRating = 2000
	if got := parse(func(m map[string]any) {}); got != "" {
		t.Errorf("in range: got %q", got)
	}
	cfg.Challenge.MinRating, cfg.Challenge.MaxRating = 0, 0
	b.account = &lichess.User{Perfs: map[string]lichess.Perf{"blitz": {Rating: 2000}, "atomic": {Rating: 1650}}}
	cfg.Challenge.RatingDifference = 200
	if got := parse(func(m map[string]any) {}); got != "generic" {
		t.Errorf("rating_difference blitz: got %q", got)
	}
	cfg.Challenge.Variants = append(cfg.Challenge.Variants, "atomic")
	if got := parse(func(m map[string]any) { m["variant"] = map[string]any{"key": "atomic"} }); got != "" {
		t.Errorf("rating_difference atomic: got %q", got)
	}
	cfg.Challenge.RatingDifference = 0
	cfg.Challenge.AcceptBot = false
	if got := parse(func(m map[string]any) { m["challenger"].(map[string]any)["title"] = "BOT" }); got != "noBot" {
		t.Errorf("noBot: got %q", got)
	}
	cfg.Challenge.Modes = []string{"casual"}
	if got := parse(func(m map[string]any) {}); got != "casual" {
		t.Errorf("rated-only-casual: got %q", got)
	}
}

// Only games take a slot: a pending matchmaking challenge or a challenge
// being accepted does not. But while a game may be about to start, no other
// challenge is accepted, so games start one at a time.
func TestOnlyGamesTakeSlots(t *testing.T) {
	cfg := config.Default()
	cfg.Challenge.Concurrency = 1
	b := New("t", cfg, NewHub())
	b.games = map[string]*gameRunner{}
	b.accepting = map[string]bool{}
	b.outgoing = map[string]*outgoingChallenge{
		"mm1": {c: &lichess.Challenge{ID: "mm1"}, sentAt: time.Now()},
		"man": {c: &lichess.Challenge{ID: "man"}, manual: true},
	}
	b.accepting["in0"] = true
	b.mmReserving = 1
	if n := b.activeCount(); n != 0 {
		t.Fatalf("activeCount = %d, want 0: challenges take no slot", n)
	}

	// A game about to start (an accept in flight) holds back the queue.
	b.queue = []*queuedChallenge{{c: &lichess.Challenge{ID: "in1"}, receivedAt: time.Now()}}
	b.acceptFromQueue(context.Background(), cfg)
	if len(b.queue) != 1 {
		t.Fatal("accepted a challenge while another game was about to start")
	}

	// A game takes the one slot.
	b.accepting, b.mmReserving = map[string]bool{}, 0
	b.games["g1"] = &gameRunner{}
	if n := b.activeCount(); n != 1 {
		t.Fatalf("activeCount = %d, want 1", n)
	}
	b.acceptFromQueue(context.Background(), cfg)
	if len(b.queue) != 1 || len(b.accepting) != 0 {
		t.Fatal("accepted a challenge with no free slot")
	}
}

func TestRandomVariantsPool(t *testing.T) {
	cfg := config.Default()
	cfg.Challenge.Variants = []string{"standard", "chess960", "atomic", "horde"}
	cfg.Matchmaking.RandomVariants = []string{"standard", "chess960"}
	m := &matchmaker{}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		seen[m.chooseGameType(cfg).variant] = true
	}
	if len(seen) != 2 || !seen["standard"] || !seen["chess960"] {
		t.Fatalf("picked %v, want only standard and chess960", seen)
	}
}
