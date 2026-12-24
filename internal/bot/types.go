package bot

import (
	"time"

	"shinkansen/internal/engine"
	"shinkansen/internal/lichess"
)

type Status string

const (
	StatusStopped  Status = "stopped"
	StatusStarting Status = "starting"
	StatusRunning  Status = "running"
	StatusStopping Status = "stopping"
	StatusError    Status = "error"
)

type ChatMessage struct {
	Time     time.Time `json:"time"`
	Room     string    `json:"room"`
	Username string    `json:"username"`
	Text     string    `json:"text"`
}

type GameView struct {
	ID             string   `json:"id"`
	URL            string   `json:"url"`
	Color          string   `json:"color"`
	Opponent       string   `json:"opponent"`
	OpponentTitle  string   `json:"opponent_title,omitempty"`
	OpponentRating int      `json:"opponent_rating,omitempty"`
	Rating         int      `json:"rating,omitempty"` // ours when the game started
	Variant        string   `json:"variant"`
	Speed          string   `json:"speed"`
	TimeControl    string   `json:"time_control,omitempty"` // e.g. 3+2, 2 days
	Opening        string   `json:"opening,omitempty"`      // ECO code and name
	Rated          bool     `json:"rated"`
	FEN            string   `json:"fen,omitempty"`
	Moves          []string `json:"moves"`
	// SAN are the moves as they are written (Nf3), one per move, and
	// InitialFEN the position they start from ("": the usual one). The panel
	// lists the moves and shows the position after any of them. Only for
	// games whose board is followed (standard chess).
	SAN        []string `json:"san,omitempty"`
	InitialFEN string   `json:"initial_fen,omitempty"`
	WTime      int64    `json:"wtime"`
	BTime      int64    `json:"btime"`
	// ClockAge is how long ago, in ms, lichess reported WTime and BTime:
	// the side to move has used that much of its time since.
	ClockAge       int64         `json:"clock_age"`
	clockAt        time.Time     // when WTime and BTime were reported
	MyTurn         bool          `json:"my_turn"`
	Thinking       bool          `json:"thinking"`
	Status         string        `json:"status"`
	Eval           string        `json:"eval,omitempty"`
	Depth          int           `json:"depth,omitempty"`
	NPS            int64         `json:"nps,omitempty"`
	PV             []string      `json:"pv,omitempty"`
	MoveSource     string        `json:"move_source,omitempty"`
	Engine         string        `json:"engine,omitempty"`
	StartedAt      time.Time     `json:"started_at"`
	Chat           []ChatMessage `json:"chat,omitempty"`
	Correspondence bool          `json:"correspondence"`
	Live           *EngineStats  `json:"live,omitempty"`
	H2H            *HeadToHead   `json:"h2h,omitempty"` // once lichess has answered; never modified after
}

type GameRecord struct {
	ID             string    `json:"id"`
	Opponent       string    `json:"opponent"`
	OpponentRating int       `json:"opponent_rating,omitempty"`
	Color          string    `json:"color"`
	Result         string    `json:"result"` // win|loss|draw|aborted
	Status         string    `json:"status"`
	Variant        string    `json:"variant"`
	Speed          string    `json:"speed"`
	TimeControl    string    `json:"time_control,omitempty"`
	Opening        string    `json:"opening,omitempty"`
	Rated          bool      `json:"rated"`
	Moves          int       `json:"moves"`
	EndedAt        time.Time `json:"ended_at"`
	// Rating is ours when the game started; RatingDiff, what the game
	// changed it by (rated games, from lichess's export once it has
	// settled; nil until then).
	Rating     int  `json:"rating,omitempty"`
	RatingDiff *int `json:"rating_diff,omitempty"`
	// Logged: the game has a full report in the game log (log_games).
	Logged bool `json:"logged,omitempty"`
}

type ChallengeView struct {
	ID          string    `json:"id"`
	Challenger  string    `json:"challenger"`
	Title       string    `json:"title,omitempty"`
	Rating      int       `json:"rating,omitempty"`
	Opponent    string    `json:"opponent,omitempty"` // for outgoing
	Variant     string    `json:"variant"`
	Speed       string    `json:"speed"`
	TimeControl string    `json:"time_control"`
	Rated       bool      `json:"rated"`
	ReceivedAt  time.Time `json:"received_at"`
}

type Stats struct {
	Wins    int `json:"wins"`
	Losses  int `json:"losses"`
	Draws   int `json:"draws"`
	Aborted int `json:"aborted"`
}

type Snapshot struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Status           Status          `json:"status"`
	Error            string          `json:"error,omitempty"`
	Username         string          `json:"username,omitempty"`
	Title            string          `json:"title,omitempty"`
	Ratings          map[string]int  `json:"ratings,omitempty"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	Quitting         bool            `json:"quitting"`
	Paused           string          `json:"paused,omitempty"`
	Games            []GameView      `json:"games"`
	Queue            []ChallengeView `json:"queue"`
	Outgoing         []ChallengeView `json:"outgoing"`
	Recent           []GameRecord    `json:"recent"`
	Stats            Stats           `json:"stats"`
	Challenges       ChallengeStats  `json:"challenges"` // challenges sent
	Matchmaking      string          `json:"matchmaking"`
	RateLimitedUntil *time.Time      `json:"rate_limited_until,omitempty"`
	Engine           string          `json:"engine"`
	AutoStart        bool            `json:"auto_start"`
	URL              string          `json:"url"`
	// Tournaments is what auto-joining arenas is doing; Arenas, the ones
	// joined.
	Tournaments string           `json:"tournaments"`
	Arenas      []TournamentView `json:"arenas"`
	// Upcoming lists every arena of the bot's teams that is not over,
	// joined or not; ArenaTeams, the teams they were looked up for.
	Upcoming   []TournamentView `json:"upcoming"`
	ArenaTeams []string         `json:"arena_teams"`
}

// TournamentView is an arena of one of the bot's teams, for the panel.
type TournamentView struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Team       string    `json:"team"`
	URL        string    `json:"url"`
	StartsAt   time.Time `json:"starts_at"`
	FinishesAt time.Time `json:"finishes_at"`
	Joined     bool      `json:"joined"`
	// Note says why auto-join has not joined it, if it has not.
	Note    string `json:"note,omitempty"`
	Clock   string `json:"clock,omitempty"` // "3+2"
	Variant string `json:"variant,omitempty"`
	Rated   bool   `json:"rated"`
	Players int    `json:"players"`
}

func challengeView(c *lichess.Challenge) ChallengeView {
	v := ChallengeView{
		ID: c.ID, Variant: c.Variant.Key, Speed: c.Speed, Rated: c.Rated, ReceivedAt: time.Now(),
		TimeControl: timeControlString(c.TimeControl),
	}
	if c.Challenger != nil {
		v.Challenger, v.Title, v.Rating = c.Challenger.Name, c.Challenger.Title, c.Challenger.Rating
	}
	if c.DestUser != nil {
		v.Opponent = c.DestUser.Name
	}
	return v
}

func timeControlString(tc lichess.TimeControl) string {
	switch tc.Type {
	case "clock":
		if tc.Show != "" {
			return tc.Show
		}
		return formatClock(tc.Limit, tc.Increment)
	case "correspondence":
		return itoa(tc.DaysPerTurn) + " days"
	}
	return "unlimited"
}

// gameTimeControl is a game's time control as lichess writes it: 3+2,
// ½+0, 2 days or unlimited.
func gameTimeControl(gf *lichess.GameFull) string {
	switch {
	case gf.Clock != nil:
		return formatClock(int(gf.Clock.Initial/1000), int(gf.Clock.Increment/1000))
	case gf.DaysPerTurn > 0:
		return itoa(gf.DaysPerTurn) + " day" + plural(gf.DaysPerTurn)
	}
	return "unlimited"
}

func formatClock(limit, inc int) string {
	switch {
	case limit%60 == 0:
		return itoa(limit/60) + "+" + itoa(inc)
	case limit == 15:
		return "¼+" + itoa(inc)
	case limit == 30:
		return "½+" + itoa(inc)
	case limit == 45:
		return "¾+" + itoa(inc)
	}
	return itoa(limit) + "s+" + itoa(inc)
}

// EngineStats is the engine's current search, updated while it thinks or
// ponders. Eval is from our side's point of view; PV is in SAN where the
// position is known.
type EngineStats struct {
	Mode       string   `json:"mode"`                  // thinking|pondering|idle
	PonderMove string   `json:"ponder_move,omitempty"` // expected reply, SAN
	Eval       string   `json:"eval,omitempty"`
	Depth      int      `json:"depth,omitempty"`
	SelDepth   int      `json:"seldepth,omitempty"`
	Nodes      int64    `json:"nodes,omitempty"`
	NPS        int64    `json:"nps,omitempty"`
	TimeMs     int64    `json:"time,omitempty"`
	HashFull   int      `json:"hashfull,omitempty"`
	TBHits     int64    `json:"tbhits,omitempty"`
	Threads    int      `json:"threads,omitempty"` // threads the engine searches with now
	PV         []string `json:"pv,omitempty"`
	// WDL is the engine's win/draw/loss estimate in per mille, from our
	// side's point of view like Eval; ShowWDL, that the engine sends one
	// (UCI_ShowWDL), so the card keeps a place for it.
	WDL     *[3]int `json:"wdl,omitempty"`
	ShowWDL bool    `json:"show_wdl,omitempty"`
	// Telemetry is what the engine reports beyond standard UCI info (nil:
	// nothing to show).
	Telemetry *TelemetryView `json:"telemetry,omitempty"`
}

// TelemetryView is engine telemetry for display: moves are in SAN where the
// position is known.
type TelemetryView struct {
	Enabled      bool               `json:"enabled,omitempty"` // the engine reports telemetry
	Book         *engine.BookMove   `json:"book,omitempty"`    // last move came from this book
	BookMoves    int                `json:"book_moves,omitempty"`
	SyzygyPieces int                `json:"syzygy_pieces,omitempty"`
	ThreadDepths []int              `json:"thread_depths,omitempty"`
	Root         []RootMoveView     `json:"root,omitempty"`
	Time         *engine.TimeBudget `json:"time,omitempty"`
}

// RootMoveView is a root move with its share of the search.
type RootMoveView struct {
	Move   string `json:"move"`
	Effort int    `json:"effort"` // percent of nodes
	Eval   string `json:"eval,omitempty"`
}
