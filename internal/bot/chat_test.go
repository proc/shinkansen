package bot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

func chatTestRunner(t *testing.T) *gameRunner {
	t.Helper()
	b := New("t", config.Default(), NewHub())
	b.startedAt = time.Now().Add(-90 * time.Minute)
	b.stats = Stats{Wins: 3, Losses: 1, Draws: 2}
	b.recent = []GameRecord{
		{ID: "a", Opponent: "Rival", Result: "win"},
		{ID: "b", Opponent: "rival", Result: "draw"},
		{ID: "c", Opponent: "someone", Result: "loss"},
	}
	g := &gameRunner{b: b, id: "g1", me: "white", full: &lichess.GameFull{
		Speed: "blitz",
		White: lichess.Player{ID: "t", Name: "t", Rating: 2400},
		Black: lichess.Player{ID: "rival", Name: "Rival", Title: "GM", Rating: 2500},
	}}
	g.view_ = GameView{Moves: []string{"e2e4", "e7e5", "g1f3"}, Opening: "C40 King's Knight Opening", WTime: 180000, BTime: 65000, Status: "started"}
	return g
}

func TestChatReplies(t *testing.T) {
	g := chatTestRunner(t)
	cases := []struct{ room, text, want string }{
		{"player", "hello", ""},
		{"player", "!nosuch", ""},
		{"player", "!eval", "I don't tell that"},
		{"player", "!PV", "I don't tell that"},
		{"player", "!opening", "King's Knight Opening"},
		{"player", "!clock", "White 3:00, Black 1:05."},
		{"player", "!move", "Move 2, Black to play (your turn)."},
		{"player", "!ratings", "White: t (2400), Black: GM Rival (2500)."},
		{"player", "!record", "3 wins, 1 loss, 2 draws (67%)"},
		{"player", "!h2h", "Recently vs Rival: 1 win, 0 losses, 1 draw"},
		{"player", "!uptime", "Up for 1h 30m, 6 games played."},
		{"player", "!lag", "Pong!"},
		{"player", "!gg", "gg!"},
		{"player", "!help clock", "!clock: both clocks (also !time)"},
		{"player", "!help !wait", "!wait: wait a minute"},
		{"player", "!help bogus", "I don't know !bogus"},
	}
	for _, c := range cases {
		got := g.chatReply(c.room, c.text)
		if c.want == "" {
			if got != "" {
				t.Errorf("%q: got %q, want no reply", c.text, got)
			}
		} else if !strings.Contains(got, c.want) {
			t.Errorf("%q: got %q, want it to contain %q", c.text, got, c.want)
		}
	}
	if got := g.chatReply("spectator", "!fortune"); got == "" {
		t.Error("!fortune: no reply")
	}
}

func TestChatHelpFitsChat(t *testing.T) {
	h := chatTestRunner(t).chatReply("player", "!help")
	for _, c := range chatCommands {
		if !strings.Contains(h, "!"+c.names[0]) {
			t.Errorf("!help misses !%s", c.names[0])
		}
	}
	chunks := chatChunks(h)
	if len(chunks) < 2 {
		t.Errorf("expected !help to need several messages, got %d", len(chunks))
	}
	for _, m := range chunks {
		if len(m) > chatLimit {
			t.Errorf("chunk over %d bytes: %q", chatLimit, m)
		}
	}
	if strings.Join(chunks, " ") != h {
		t.Error("chunks lose text")
	}
	for _, f := range chatFortunes {
		if len(f) > chatLimit {
			t.Errorf("fortune too long: %q", f)
		}
	}
}

// A greeting of several messages is sent whole, in the order written.
func TestGreetingSendsEveryMessageInOrder(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		sent = append(sent, r.Form.Get("room")+": "+r.Form.Get("text"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	b := New("t", config.Default(), NewHub())
	b.client = lichess.New(srv.URL, "tok")
	b.account = &lichess.User{ID: "mybot", Username: "MyBot"}
	g := &gameRunner{b: b, id: "game1", me: "white", full: &lichess.GameFull{}}
	g.post(context.Background(), g.greetingLines(
		config.Messages{"Hi, I'm {me}.", "Good luck!", "Type !help for commands."},
		config.Messages{"Welcome.", "Enjoy the game."}))
	g.post(context.Background(), g.greetingLines(nil, config.Messages{})) // none: says nothing
	mu.Lock()
	defer mu.Unlock()
	want := "player: Hi, I'm MyBot. | player: Good luck! | player: Type !help for commands. | spectator: Welcome. | spectator: Enjoy the game."
	if got := strings.Join(sent, " | "); got != want {
		t.Errorf("sent %q\nwant %q", got, want)
	}
}

// The hello is left out where it would cost clock: lichess holds moves that
// come right after a run of chat messages.
func TestFastGamesSkipHello(t *testing.T) {
	for _, c := range []struct {
		clock string
		fast  bool
	}{
		{`{"clock":{"initial":30000,"increment":0}}`, true},
		{`{"clock":{"initial":60000,"increment":0}}`, true},
		{`{"clock":{"initial":60000,"increment":1000}}`, false},
		{`{"clock":{"initial":120000,"increment":0}}`, false},
		{`{}`, false}, // correspondence
	} {
		g := &gameRunner{full: &lichess.GameFull{}}
		if err := json.Unmarshal([]byte(c.clock), g.full); err != nil {
			t.Fatal(err)
		}
		if got := g.isFast(); got != c.fast {
			t.Errorf("%s: fast %v, want %v", c.clock, got, c.fast)
		}
	}
}

// A game is greeted once however many runners follow it: later runners in
// this process know from the bot, and one after a restart from the
// checkpoint.
func TestGreetingOncePerGame(t *testing.T) {
	st := newMemLossStore()
	b := New("test", config.Default(), NewHub())
	b.lossSaver = st
	if b.markGreeted("g1") {
		t.Error("a new game counted as greeted")
	}
	if !b.markGreeted("g1") {
		t.Error("the game's second runner would greet again")
	}
	if b.markGreeted("g2") {
		t.Error("another game counted as greeted")
	}
	b.forgetGreeted("g1")
	if b.markGreeted("g1") {
		t.Error("a finished game was not forgotten")
	}

	// After a restart the bot remembers nothing: the checkpoint does.
	g := newGameRunner(b, "g3")
	g.full, g.me, g.greeted = &lichess.GameFull{}, "white", true
	g.checkpoint(true, nil)
	b2 := New("test", config.Default(), NewHub())
	b2.lossSaver = st
	if !newGameRunner(b2, "g3").checkpointGreeted() {
		t.Error("the greeting was forgotten across a restart")
	}
	if newGameRunner(b2, "g4").checkpointGreeted() {
		t.Error("a game without a checkpoint counted as greeted")
	}
}

// The stream echoes our own chat messages back, before or after lichess has
// answered the post. Each is shown once either way, and a message we really
// said twice is shown twice.
func TestOwnChatEchoShownOnce(t *testing.T) {
	for _, echoFirst := range []bool{true, false} {
		ctx := context.Background()
		b := New("t", config.Default(), NewHub())
		b.account = &lichess.User{ID: "testbot", Username: "TestBot"}
		g := newGameRunner(b, "g1")
		var late []*lichess.ChatLine
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			line := &lichess.ChatLine{Room: r.Form.Get("room"), Username: "testbot", Text: r.Form.Get("text")}
			switch {
			case line.Text == "refused":
				w.WriteHeader(http.StatusBadRequest)
				return
			case line.Text == "answer lost":
				g.onChat(ctx, line)
				w.WriteHeader(http.StatusBadGateway)
				return
			case echoFirst:
				g.onChat(ctx, line)
			default:
				late = append(late, line)
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()
		b.client = lichess.New(srv.URL, "tok")

		var want []string
		for _, room := range []string{"player", "spectator"} {
			for _, text := range []string{"Hi!", "Join this team", "gg", "gg"} {
				if err := g.sendChat(ctx, room, text); err != nil {
					t.Fatal(err)
				}
				want = append(want, room+":"+text)
			}
		}
		for _, line := range late {
			g.onChat(ctx, line)
		}
		// Refused: not shown. Echoed although the request failed: shown.
		for _, text := range []string{"refused", "answer lost"} {
			if err := g.sendChat(ctx, "player", text); err == nil {
				t.Errorf("%q: want an error", text)
			}
		}
		want = append(want, "player:answer lost")
		// Said from lichess's site, not by us: shown, and not taken for an echo.
		for _, text := range []string{"Hi!", "refused"} {
			g.onChat(ctx, &lichess.ChatLine{Room: "player", Username: "TestBot", Text: text})
			want = append(want, "player:"+text)
		}
		var got []string
		for _, c := range g.chat {
			got = append(got, c.Room+":"+c.Text)
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("echo first %v: shown %q, want %q", echoFirst, got, want)
		}
	}
}
