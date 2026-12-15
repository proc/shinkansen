package bot

import (
	"strings"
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
