package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// A trimmed lichess-bot config.yml, including keys this port ignores.
const lichessBotYAML = `
token: "xxxxxxxxxxxxxxxx"
url: "https://lichess.org/"
engine:
  dir: "./engines/"
  name: "stockfish"
  working_dir: ""
  protocol: "uci"
  ponder: true
  polyglot:
    enabled: true
    book:
      standard:
        - engines/book1.bin
        - engines/book2.bin
    min_weight: 1
    selection: "weighted_random"
    max_depth: 8
  draw_or_resign:
    resign_enabled: true
    resign_score: -1000
    resign_moves: 3
    offer_draw_enabled: true
    offer_draw_score: 0
    offer_draw_moves: 10
    offer_draw_pieces: 10
  online_moves:
    max_out_of_book_moves: 10
    chessdb_book:
      enabled: false
      min_time: 20
      move_quality: "good"
    lichess_cloud_analysis:
      enabled: true
      move_quality: "best"
    online_egtb:
      enabled: true
      max_pieces: 7
      source: "lichess"
  lichess_bot_tbs:
    syzygy:
      enabled: false
  uci_options:
    Threads: 4
    Hash: 512
    SyzygyPath: "./syzygy/"
  silence_stderr: false
abort_time: 30
fake_think_time: false
move_overhead: 2000
correspondence:
  move_time: 60
  checkin_period: 300
challenge:
  concurrency: 2
  sort_by: "best"
  accept_bot: true
  only_bot: false
  max_increment: 20
  variants:
    - standard
    - chess960
  time_controls:
    - bullet
    - blitz
  modes:
    - casual
    - rated
  block_list:
    - someone
greeting:
  hello: "Hi! I'm {me}."
matchmaking:
  allow_matchmaking: true
  challenge_variant: "random"
  challenge_timeout: 30
  challenge_initial_time:
    - 60
    - 180
  challenge_increment:
    - 1
  overrides:
    easy:
      challenge_mode: casual
`

func TestParseLichessBotConfig(t *testing.T) {
	c, err := Parse([]byte(lichessBotYAML))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Engine.Ponder || c.Engine.Polyglot.MaxDepth != 8 || len(c.Engine.Polyglot.Book["standard"]) != 2 {
		t.Errorf("engine: %+v", c.Engine)
	}
	if c.Engine.UCIOptions["Threads"] != 4 || c.Engine.UCIOptions["SyzygyPath"] != "./syzygy/" {
		t.Errorf("uci options: %v", c.Engine.UCIOptions)
	}
	if _, ok := c.Engine.UCIOptions["Move Overhead"]; ok {
		t.Error("default uci options leaked into user config")
	}
	if c.Challenge.Concurrency != 2 || len(c.Challenge.Variants) != 2 || c.Challenge.BlockList[0] != "someone" {
		t.Errorf("challenge: %+v", c.Challenge)
	}
	// Keys absent from the file keep their defaults.
	if c.Challenge.MaxDays != 14 || c.Engine.OnlineMoves.LichessCloudAnalysis.MaxScoreDifference != 50 {
		t.Errorf("defaults not applied: %+v", c.Challenge)
	}
	if !c.Matchmaking.AllowMatchmaking || c.Matchmaking.ChallengeMode != "random" {
		t.Errorf("matchmaking: %+v", c.Matchmaking)
	}
	// Round trip.
	b, _ := c.Marshal()
	c2, err := Parse(b)
	if err != nil || c2.Engine.UCIOptions["Hash"] != 512 {
		t.Fatalf("round trip: %v %v", err, c2.Engine.UCIOptions)
	}
}

func TestPonderOnByDefault(t *testing.T) {
	if !Default().Engine.Ponder {
		t.Fatal("Default() should ponder")
	}
	c, err := Parse([]byte("engine:\n  name: stockfish\n"))
	if err != nil || !c.Engine.Ponder {
		t.Fatalf("config without a ponder key should ponder: %v", err)
	}
	c, _ = Parse([]byte("engine:\n  name: stockfish\n  ponder: false\n"))
	if c.Engine.Ponder {
		t.Fatal("explicit ponder: false must be kept")
	}
}

func TestGreetingMessages(t *testing.T) {
	// A string, as lichess-bot has it, or a list; unset ones keep the default.
	c, err := Parse([]byte(`
engine: {name: stockfish}
greeting:
  hello: "Hi {opponent}!"
  goodbye:
    - gg
    - "  Well played!  "
    - ""
  hello_spectators: ""
`))
	if err != nil {
		t.Fatal(err)
	}
	g := c.Greeting
	if len(g.Hello) != 1 || g.Hello[0] != "Hi {opponent}!" {
		t.Errorf("hello = %q", g.Hello)
	}
	if len(g.Goodbye) != 2 || g.Goodbye[1] != "Well played!" {
		t.Errorf("goodbye = %q", g.Goodbye)
	}
	if len(g.HelloSpectators) != 0 || g.HelloSpectators.Pick() != "" {
		t.Errorf("hello_spectators = %q, want none", g.HelloSpectators)
	}
	if len(g.GoodbyeSpectators) != 1 || g.GoodbyeSpectators[0] != "Thanks for watching!" {
		t.Errorf("goodbye_spectators = %q, want the default", g.GoodbyeSpectators)
	}
	seen := map[string]bool{}
	for range 200 {
		seen[g.Goodbye.Pick()] = true
	}
	if len(seen) != 2 || !seen["gg"] || !seen["Well played!"] {
		t.Errorf("picks: %v", seen)
	}

	// Saved and cloned, it comes back the same: one message as a string,
	// none as none (not the default again).
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "hello: Hi {opponent}!") {
		t.Errorf("a single message is not written as a string:\n%s", out)
	}
	n := c.Clone().Greeting
	if len(n.Hello) != 1 || len(n.Goodbye) != 2 || len(n.HelloSpectators) != 0 || len(n.GoodbyeSpectators) != 1 {
		t.Errorf("clone: %+v", n)
	}

	// The panel sends lists; an older one, strings.
	var j GreetingConfig
	if err := json.Unmarshal([]byte(`{"hello":["a"," b ",""],"goodbye":"bye","hello_spectators":[]}`), &j); err != nil {
		t.Fatal(err)
	}
	if len(j.Hello) != 2 || j.Hello[1] != "b" || len(j.Goodbye) != 1 || j.Goodbye[0] != "bye" || len(j.HelloSpectators) != 0 {
		t.Errorf("json: %+v", j)
	}
	if b, _ := json.Marshal(GreetingConfig{Hello: Messages{"a"}}); !strings.Contains(string(b), `"hello":["a"]`) || !strings.Contains(string(b), `"goodbye":[]`) {
		t.Errorf("json out: %s", b)
	}
}

func TestTournamentConfig(t *testing.T) {
	c, err := Parse([]byte(`
engine: {name: stockfish}
tournaments:
  auto_join: true
  teams:
    - https://lichess.org/team/Bot-Arena?x=1
    - bot-arena
    - "  other-team "
  check_period: 5
  join_empty_teams:
    - https://lichess.org/team/Active-Bot-Arena
`))
	if err != nil {
		t.Fatal(err)
	}
	tc := c.Tournaments
	if len(tc.Teams) != 2 || tc.Teams[0] != "bot-arena" || tc.Teams[1] != "other-team" {
		t.Errorf("teams = %q", tc.Teams)
	}
	if len(tc.JoinEmptyTeams) != 1 || tc.JoinEmptyTeams[0] != "active-bot-arena" {
		t.Errorf("join_empty_teams = %q", tc.JoinEmptyTeams)
	}
	if tc.CheckPeriod != 60 {
		t.Errorf("check_period = %d, want raised to 60", tc.CheckPeriod)
	}
	// Omitted keys keep their defaults.
	if !tc.JoinStarted || !tc.MatchChallengeSettings || !tc.WithdrawOnStop {
		t.Errorf("defaults lost: %+v", tc)
	}
	// No teams: the bot's own teams are looked up at run time.
	if _, err := Parse([]byte("engine: {name: stockfish}\ntournaments: {auto_join: true}\n")); err != nil {
		t.Errorf("auto_join with no teams refused: %v", err)
	}
	if d := Default(); d.Tournaments.AutoJoin {
		t.Error("auto_join should default to off")
	}
}
