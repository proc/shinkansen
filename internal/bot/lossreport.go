package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
	"shinkansen/internal/engine"
	"shinkansen/internal/lichess"
)

// Loss reports: every game keeps a trace of each ply (clocks, how our moves
// were chosen and what they cost) and its own log. When the game is lost, or
// its runner dies before the game is over, the trace is written out with the
// settings that shaped play and a first diagnosis, so the loss can be
// explained afterwards without having watched it.

const lossReportSchema = 1

// LossReport is everything recorded about a lost game.
type LossReport struct {
	// About explains the report to whoever reads it.
	About      string    `json:"about"`
	Schema     int       `json:"schema"`
	Shinkansen string    `json:"shinkansen"`
	Bot        string    `json:"bot"`
	Account    string    `json:"account"`
	GameID     string    `json:"game_id"`
	URL        string    `json:"url"`
	CreatedAt  time.Time `json:"created_at"`

	// Result is loss, or incomplete when the runner stopped before the game
	// ended (crash, stream failures): such games are usually lost on time.
	// In the game log (every game, not only losses) it is also win or draw.
	Result string `json:"result"`
	Status string `json:"status"` // lichess status: mate, resign, outoftime, timeout...
	Winner string `json:"winner,omitempty"`
	// Why the runner stopped early (Result incomplete).
	Incomplete string `json:"incomplete,omitempty"`
	Panic      string `json:"panic,omitempty"` // with stack trace

	Color       string         `json:"color"`
	Us          lichess.Player `json:"us"`
	Opponent    lichess.Player `json:"opponent"`
	Variant     string         `json:"variant"`
	Speed       string         `json:"speed"`
	Rated       bool           `json:"rated"`
	InitialMs   int64          `json:"clock_initial_ms,omitempty"`
	IncrementMs int64          `json:"clock_increment_ms,omitempty"`
	InitialFEN  string         `json:"initial_fen,omitempty"`
	FinalFEN    string         `json:"final_fen,omitempty"`
	StartedAt   time.Time      `json:"started_at"`
	EndedAt     time.Time      `json:"ended_at"`
	Moves       []string       `json:"moves"`         // UCI, as lichess sent them
	SAN         string         `json:"san,omitempty"` // numbered movetext (standard/fromPosition)
	// PGN is the game with headers, for analysis tools.
	PGN string `json:"pgn,omitempty"`

	// Setup is how the game was played at a glance: time control, engine,
	// threads, hash, ponder, overhead, and what else ran on the machine.
	Setup GameSetup `json:"setup"`

	// Diagnosis is a first reading of the trace: what most likely lost the
	// game and the plies to look at.
	Diagnosis Diagnosis `json:"diagnosis"`

	// Plies is the per-ply trace. Plies before TracedFromPly were played
	// before this runner joined the game (a restart), so have no trace.
	TracedFromPly int        `json:"traced_from_ply"`
	Plies         []PlyTrace `json:"plies"`
	// UnsentMove is a move we chose that never reached the board: the game
	// ended (often on time) while it was being searched or sent.
	UnsentMove *PlyTrace `json:"unsent_move,omitempty"`
	// TakenBack are traced plies a takeback removed, latest first.
	TakenBack []PlyTrace `json:"taken_back,omitempty"`

	// Notes are remarks on how complete the trace is.
	Notes []string `json:"notes,omitempty"`
	// Runs are the stretches of the game each game runner followed (more
	// than one when shinkansen restarted mid-game), with how each ended.
	Runs []RunInfo `json:"runs,omitempty"`
	// LichessExport is lichess's own record of the game (game/export JSON
	// with clocks, opening and server analysis when there is one): its
	// clocks are lichess's view of our time use, ply by ply, in centiseconds.
	LichessExport      json.RawMessage `json:"lichess_export,omitempty"`
	LichessExportError string          `json:"lichess_export_error,omitempty"`

	// APIRequests is every HTTP request shinkansen sent, from every bot in
	// the process, from the game's start to its end: what may have taken
	// lichess move slots from our move POSTs.
	APIRequests []lichess.APIRequest `json:"api_requests,omitempty"`

	Counters GameCounters `json:"counters"`
	Engine   EngineReport `json:"engine"`
	Play     PlaySettings `json:"play_settings"`
	Server   ServerReport `json:"server"`
	// Log is this game's log lines (engine debug output included), oldest
	// first; when long, the start is cut.
	Log          []GameLogLine `json:"log"`
	LogTruncated int           `json:"log_truncated,omitempty"` // lines dropped
	Chat         []ChatMessage `json:"chat,omitempty"`
}

// PlyTrace is one ply of the game. Clock fields are ms.
type PlyTrace struct {
	Ply  int    `json:"ply"`  // 0-based index into Moves
	Move string `json:"move"` // UCI
	SAN  string `json:"san,omitempty"`
	// FEN is the position the move was played in (standard/fromPosition).
	FEN  string `json:"fen,omitempty"`
	Side string `json:"side"` // us|them
	// At is when the move reached us (theirs) or was echoed back (ours).
	At    time.Time `json:"at"`
	WTime int64     `json:"wtime"` // clocks lichess reported with this move
	BTime int64     `json:"btime"`

	// Our moves only.
	ClockBefore int64    `json:"clock_before,omitempty"` // our clock when the position arrived
	ClockAfter  int64    `json:"clock_after,omitempty"`  // our clock once the move was in (increment included)
	Source      string   `json:"source,omitempty"`       // engine|book|egtb|chessdb|cloud|explorer|fallback
	Eval        string   `json:"eval,omitempty"`         // our point of view
	EvalCP      *int     `json:"eval_cp,omitempty"`      // mates as ±100000, tablebase results as ±50000
	Bound       string   `json:"bound,omitempty"`
	Depth       int      `json:"depth,omitempty"`
	SelDepth    int      `json:"seldepth,omitempty"`
	Nodes       int64    `json:"nodes,omitempty"`
	NPS         int64    `json:"nps,omitempty"`
	EngineMs    int64    `json:"engine_ms,omitempty"` // search time the engine reported
	HashFull    int      `json:"hashfull,omitempty"`
	TBHits      int64    `json:"tbhits,omitempty"`
	PV          []string `json:"pv,omitempty"` // SAN where known
	// Iterations is the search depth by depth (PVs in SAN where known): how
	// the eval and the chosen line moved as it deepened. After a ponder hit
	// they include the pondering.
	Iterations []engine.Iteration `json:"iterations,omitempty"`
	PonderHit  bool               `json:"ponderhit,omitempty"`
	PonderMove string             `json:"ponder_move,omitempty"`
	// Wall time: state arrival to search start, the search, after the
	// search (fake think, delays), and the move POST round trip.
	PrepMs   int64 `json:"prep_ms,omitempty"`
	SearchMs int64 `json:"search_ms,omitempty"`
	OtherMs  int64 `json:"other_ms,omitempty"`
	QueueMs  int64 `json:"queue_ms,omitempty"` // part of OtherMs: waiting in the request queue
	SendMs   int64 `json:"send_ms,omitempty"`
	// LagMs is clock lost beyond what we timed (network, lichess).
	LagMs    *int64 `json:"lag_ms,omitempty"`
	LagEstMs int64  `json:"lag_estimate_ms,omitempty"` // estimate passed to the engine
	// Limits the engine was given.
	Limits    *engine.Limits    `json:"limits,omitempty"`
	Ponder    bool              `json:"ponder,omitempty"`
	Threads   int               `json:"threads,omitempty"`
	Telemetry *engine.Telemetry `json:"telemetry,omitempty"`
	// TimeManager is how the engine's time manager moved during the
	// search; TelemetryLast, its last raw telemetry line (Esper).
	TimeManager   []engine.TMSample `json:"time_manager,omitempty"`
	TelemetryLast json.RawMessage   `json:"telemetry_last,omitempty"`
	Resign        bool              `json:"resign,omitempty"`
	DrawOffer     bool              `json:"draw_offer,omitempty"`
	// Rejected are moves lichess refused before this one was accepted.
	Rejected []string `json:"rejected,omitempty"`
	// Resent counts extra copies of the move, sent on new connections because
	// lichess had not answered.
	Resent int    `json:"resent,omitempty"`
	Error  string `json:"error,omitempty"`

	// Their moves only: whether we expected it (it was our ponder move).
	Expected *bool `json:"expected,omitempty"`
}

type GameCounters struct {
	EngineRestarts   int `json:"engine_restarts,omitempty"`
	EngineReloads    int `json:"engine_reloads,omitempty"`
	StreamReconnects int `json:"stream_reconnects,omitempty"`
	MoveErrors       int `json:"move_errors,omitempty"`
	RejectedMoves    int `json:"rejected_moves,omitempty"`
	Takebacks        int `json:"takebacks_accepted,omitempty"`
	Warnings         int `json:"warnings,omitempty"`
	Errors           int `json:"errors,omitempty"`
}

type EngineReport struct {
	Name     string              `json:"name,omitempty"`
	Protocol string              `json:"protocol,omitempty"`
	Config   config.EngineConfig `json:"config"`
	// OptionValues is the value of every engine option when the game ended:
	// the one set (config, thread sharing, solo) or the engine's default.
	OptionValues map[string]string `json:"option_values,omitempty"`
	Options      []engine.Option   `json:"options,omitempty"`
}

// GameSetup is the settings that shaped play, gathered in one place.
type GameSetup struct {
	// TimeControl is minutes+seconds of increment ("3+2", "0.25+0"), "N
	// days" for correspondence, or "unlimited".
	TimeControl string `json:"time_control"`
	InitialMs   int64  `json:"initial_ms,omitempty"`
	IncrementMs int64  `json:"increment_ms,omitempty"`
	DaysPerTurn int    `json:"days_per_turn,omitempty"`
	Engine      string `json:"engine,omitempty"`
	// Threads the engine searched with on our moves (from the trace; with
	// thread sharing it changes as other games start and end), and when the
	// game ended.
	Threads    int `json:"threads,omitempty"`
	ThreadsMin int `json:"threads_min,omitempty"`
	ThreadsMax int `json:"threads_max,omitempty"`
	// HashMB is the engine's Hash option (MB).
	HashMB         int    `json:"hash_mb,omitempty"`
	Ponder         bool   `json:"ponder"`
	MultiPV        int    `json:"multipv,omitempty"`
	SyzygyPath     string `json:"syzygy_path,omitempty"`
	MoveOverheadMs int    `json:"move_overhead_ms"`
	FakeThinkTime  bool   `json:"fake_think_time,omitempty"`
	// GoCommands are fixed nodes/depth/movetime limits replacing the clock.
	GoCommands  *config.GoCommands `json:"go_commands,omitempty"`
	OwnBook     bool               `json:"polyglot_book,omitempty"`
	OnlineMoves bool               `json:"online_moves,omitempty"`
	// The machine: thread sharing, solo mode, CPUs and the bot's games
	// being played when this one ended (this one included).
	ShareThreads bool `json:"share_threads,omitempty"`
	Solo         bool `json:"solo,omitempty"`
	CPUs         int  `json:"cpus"`
	GamesPlaying int  `json:"games_playing"`
}

type PlaySettings struct {
	MoveOverhead           int  `json:"move_overhead"`
	FakeThinkTime          bool `json:"fake_think_time"`
	RateLimitingDelay      int  `json:"rate_limiting_delay"`
	MovePacing             int  `json:"move_pacing"`
	AbortTime              int  `json:"abort_time"`
	Concurrency            int  `json:"concurrency"`
	CorrespondenceMoveTime int  `json:"correspondence_move_time,omitempty"`
}

type ServerReport struct {
	Settings     Settings `json:"settings"`
	Solo         bool     `json:"solo,omitempty"`
	CPUs         int      `json:"cpus"`
	GOOS         string   `json:"goos"`
	GOARCH       string   `json:"goarch"`
	GoVersion    string   `json:"go_version"`
	Hostname     string   `json:"hostname,omitempty"`
	LoadAvg      string   `json:"loadavg,omitempty"`
	GamesPlaying int      `json:"games_playing"` // this bot's games when it ended
	GamesStarted []string `json:"concurrent_games,omitempty"`
	Goroutines   int      `json:"goroutines"`
	HeapMB       uint64   `json:"heap_mb"`
}

type GameLogLine struct {
	Time    time.Time `json:"t"`
	Level   string    `json:"level"`
	Message string    `json:"msg"`
}

// Diagnosis is computed from the trace when the report is written.
type Diagnosis struct {
	Summary []string `json:"summary"`
	// Termination in plain words: checkmated, resigned (by us), flagged...
	Termination string `json:"termination"`
	WeResigned  bool   `json:"we_resigned,omitempty"`
	// Our clock.
	MinClockMs   *int64   `json:"min_clock_ms,omitempty"`
	TotalThinkMs int64    `json:"total_think_ms,omitempty"`
	TotalLagMs   int64    `json:"total_lag_ms,omitempty"`
	MaxLagMs     int64    `json:"max_lag_ms,omitempty"`
	SlowestMoves []PlyRef `json:"slowest_moves,omitempty"`
	// Evaluation.
	BestEval      string         `json:"best_eval,omitempty"`
	BestEvalPly   *int           `json:"best_eval_ply,omitempty"`
	LosingFromPly *int           `json:"losing_from_ply,omitempty"` // first of our evals ≤ -1.50 that stayed losing
	EvalDrops     []EvalDrop     `json:"eval_drops,omitempty"`
	MoveSources   map[string]int `json:"move_sources,omitempty"`
	ShallowMoves  []PlyRef       `json:"shallow_moves,omitempty"` // engine moves with unusually low depth
	// From engine telemetry (Esper): moves the engine played from its own
	// book, and the last of them; searches that ran past the engine's hard
	// time limit; hard limits above the clock we had; and searches where
	// our wall time exceeded the engine's own reported time by >300 ms.
	EngineBookMoves   int      `json:"engine_book_moves,omitempty"`
	EngineBooks       []string `json:"engine_books,omitempty"` // source:book
	LastEngineBookPly *int     `json:"last_engine_book_ply,omitempty"`
	// BookExit: our first searched eval after the last book move (the
	// engine's own book or shinkansen's), and that book move. A bad eval
	// here means the book line, not the search, put us behind.
	BookExit        *BookExit `json:"book_exit,omitempty"`
	BudgetOverruns  []PlyRef  `json:"budget_overruns,omitempty"`
	BudgetOverClock []PlyRef  `json:"budget_over_clock,omitempty"`
	SearchOverhead  []PlyRef  `json:"search_overhead,omitempty"`
}

type BookExit struct {
	LastBookPly   int    `json:"last_book_ply"`
	LastBookLabel string `json:"last_book_label"`
	Ply           int    `json:"ply"` // the first searched move after the book
	Eval          string `json:"eval"`
	EvalCP        int    `json:"eval_cp"`
}

// bookExitBadCP: a first eval after the book at or below this is reported.
const bookExitBadCP = -80

type PlyRef struct {
	Ply   int    `json:"ply"`
	Label string `json:"label"` // e.g. "23... Qd5"
	Ms    int64  `json:"ms,omitempty"`
	Depth int    `json:"depth,omitempty"`
	// BudgetMs is the engine's hard time limit for the move (telemetry).
	BudgetMs int64 `json:"budget_ms,omitempty"`
	ClockMs  int64 `json:"clock_ms,omitempty"` // our clock when the position arrived
}

// EvalDrop is a fall in our eval between two of our searches: the move at
// Ply (ours) and the reply after it. Expected says whether we had predicted
// the reply.
type EvalDrop struct {
	Ply    int    `json:"ply"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
	DropCP int    `json:"drop_cp"`
	// ExpectedLoss is the fall in our expected score, in points of 100
	// (lichess's winning-chances curve): what drops are ranked by, so that a
	// slide inside a lost or won position does not outrank a real turn.
	ExpectedLoss int    `json:"expected_loss"`
	Reply        string `json:"reply,omitempty"`
	Expected     *bool  `json:"expected,omitempty"`
}

// LossSummary is a short line per report, for listings.
type LossSummary struct {
	GameID         string    `json:"game_id"`
	Result         string    `json:"result"`
	Status         string    `json:"status"`
	Termination    string    `json:"termination"`
	Opponent       string    `json:"opponent"`
	OpponentRating int       `json:"opponent_rating,omitempty"`
	Color          string    `json:"color"`
	Variant        string    `json:"variant"`
	Speed          string    `json:"speed"`
	TimeControl    string    `json:"time_control,omitempty"`
	Plies          int       `json:"plies"`
	EndedAt        time.Time `json:"ended_at"`
	Summary        []string  `json:"summary"`
	// Set by the store when listing: the bot, the report's file name and
	// absolute path, and its size in bytes.
	Bot   string `json:"bot,omitempty"`
	File  string `json:"file,omitempty"`
	Path  string `json:"path,omitempty"`
	Bytes int64  `json:"bytes,omitempty"`
}

func (r *LossReport) Summarize() LossSummary {
	return LossSummary{
		GameID: r.GameID, Result: r.Result, Status: r.Status, Termination: r.Diagnosis.Termination,
		Opponent: r.Opponent.DisplayName(), OpponentRating: r.Opponent.Rating, Color: r.Color,
		Variant: r.Variant, Speed: r.Speed, TimeControl: r.Setup.TimeControl, Plies: len(r.Moves), EndedAt: r.EndedAt, Summary: r.Diagnosis.Summary,
	}
}

// Compact drops the bulkiest, least telling parts of the report, so it
// fits an agent's context when pasted: raw telemetry lines, the engine's
// option list, chat, engine debug output in the log, and most of each
// search's iterations and time-manager history (the last few are kept).
func (r *LossReport) Compact() {
	const keep = 6
	tail := func(n int) int { return max(n-keep, 0) }
	for i := range r.Plies {
		p := &r.Plies[i]
		p.TelemetryLast = nil
		p.Iterations = p.Iterations[tail(len(p.Iterations)):]
		p.TimeManager = p.TimeManager[tail(len(p.TimeManager)):]
	}
	if u := r.UnsentMove; u != nil {
		u.TelemetryLast = nil
	}
	r.Engine.Options = nil
	r.Chat = nil
	r.APIRequests = nil
	var log []GameLogLine
	dropped := 0
	for _, l := range r.Log {
		if l.Level == "debug" {
			dropped++
			continue
		}
		log = append(log, l)
	}
	r.Log, r.LogTruncated = log, r.LogTruncated+dropped
	r.Notes = append(r.Notes, "compact copy: raw telemetry lines, engine options, chat, api_requests and debug log lines dropped; iterations and time_manager cut to the last 6 per move (the full report is on the server)")
}

// gameLogCopy is the report as the game log keeps it: compact, so that
// logging every game does not fill the disk. r is left as it is.
func (r *LossReport) gameLogCopy() *LossReport {
	c := *r
	c.Plies = append([]PlyTrace(nil), r.Plies...)
	if r.UnsentMove != nil {
		u := *r.UnsentMove
		c.UnsentMove = &u
	}
	c.Notes = append([]string(nil), r.Notes...)
	c.Compact()
	c.Notes[len(c.Notes)-1] = "the game log keeps reports compact: raw telemetry lines, engine options, chat, api_requests and debug log lines dropped; iterations and time_manager cut to the last 6 per move (a lost game's loss report has them in full)"
	return &c
}

// LossSaver is implemented by stores that keep loss reports.
type LossSaver interface {
	SaveLossReport(botID string, r *LossReport) (string, error)
}

// GameLogSaver is implemented by stores that keep the game log: the same
// report for every finished game, whatever its result (config log_games),
// in its compact form (LossReport.gameLogCopy).
type GameLogSaver interface {
	SaveGameReport(botID string, r *LossReport) (string, error)
}

// reportAbout is the report's own explanation, for a loss or any result.
func reportAbout(result string) string {
	if result == "loss" || result == "incomplete" {
		return lossReportAbout
	}
	return gameReportAbout + lossReportAbout[strings.Index(lossReportAbout, "\n"):]
}

const gameReportAbout = `Shinkansen game report: one game of a Lichess bot (result: win, draw or loss, from the bot's side), written by the bot itself so how it played can be examined afterwards. It holds what a loss report holds, compact (see notes for what is left out); diagnosis reads the trace the same way whatever the result.`

const lossReportAbout = `Shinkansen loss report: one lost game of a Lichess bot, written by the bot itself so the loss can be explained afterwards.
setup: the settings that shaped play in one place: time_control (minutes+increment seconds, or days), engine, threads (when the game ended; threads_min/max over our moves, which change with thread sharing), hash_mb, ponder, multipv, syzygy_path, move_overhead_ms, go_commands (fixed limits replacing the clock), share_threads/solo, cpus and games_playing (this bot's games when it ended, this one included). engine.option_values has every engine option's value.
Read diagnosis first (an automatic first reading: summary lines, termination, clock, eval drops ranked by expected_loss = points of 100 of expected score lost, slowest moves, engine book use, time-budget problems; a drop shows where our engine noticed trouble, often a move or more after the mistake), then notes and runs (whether the trace is complete), then plies.
plies: one entry per ply from traced_from_ply on; side us/them; fen is the position the move was played in (re-analyse it with an engine); san/move the move.
Times are milliseconds unless noted. wtime/btime: clocks lichess reported after that ply. Our moves: clock_before = our clock when the position reached us; clock_after = our clock once lichess had our move (increment included); prep_ms (position in -> search start), search_ms (our wall time for the search), other_ms (fake think, delays, and queue_ms: waiting for our turn while lichess holds this server's requests, shared by all its bots), send_ms (move POST round trip); engine_ms = search time the engine itself reported; lag_ms = clock lost beyond what we timed (network/lichess); lag_estimate_ms = what the engine was told to allow for; limits = what the engine was given (wtime/btime already reduced by move_overhead; movetime for fixed-time moves).
eval/eval_cp: from our side's point of view (mate = +-100000 in eval_cp; a tablebase or other proven win/loss, which engines send as about +-20000 cp, = +-50000 and eval "TB win"/"TB loss" with the engine's score); bound set = not an exact score. depth/seldepth/nodes/nps/hashfull/tbhits: the final search info. pv and ponder_move in SAN. iterations: the search depth by depth (score, nodes, time, pv in SAN) to see how the eval and the chosen line moved as it deepened. ponderhit: the move came from a ponder search the opponent's reply confirmed (iterations then include the pondering).
source: engine, book (shinkansen's polyglot book), egtb, chessdb, cloud, explorer, fallback (random legal move after lichess rejected ours).
telemetry (engines such as Esper that report it), as it stood when the engine sent bestmove: book = the engine played this move from its own book (source prep|hand|book, and which book); book_moves = engine book moves so far; time = the engine's time manager for this search (soft/hard limits and target, fixed = fixed time); root = root moves by share of the search effort with scores; thread_depths = depth per search thread; syzygy_pieces = tablebases loaded. time_manager: each change of the engine's time manager during the search, raw (Esper: soft/hard/target ms and the factors falling, reduction, instability, effort, bmc), with t = ms into the search, depth and best move then. telemetry_last: the search's last raw telemetry line (act = lines being searched, root, threads, nodes).
Their moves: expected says whether it was the reply our engine predicted (ponder move).
unsent_move: a move we were choosing or sending when the game ended (typical of losses on time); resign=true there means we resigned.
result incomplete: the runner stopped before the game ended (see panic for crashes, runs for each runner's stretch). A later report for the same game, if lost, covers the whole game.
lichess_export: lichess's own record of the game: clocks (centiseconds, one per ply, lichess's view of the clock after each move), opening, and analysis/accuracy if lichess analysed it.
api_requests: every HTTP request shinkansen sent during the game, from all its bots (bot = which one; scheduler/web for the others): method, url, start, ms to the response headers (for streams only the opening), status or error. Lichess holds a bot's move POSTs to a 300 ms grid once moves come fast; a move held 600 ms or more lost its slot, and the requests sent from the account or the machine just before it show what may have taken the slot. new_conn: a copy of an unanswered move, sent on a connection of its own (the ply's resent counts them; a dead connection to lichess is then the likely cause).
log: this game's log lines including engine output; counters: restarts, reconnects, rejected moves, errors. engine (config and options), play_settings and server (thread sharing, concurrent games, CPU, load) describe the setup at the time.`

// ---- recording during the game ----

// gameTrace is the game's recording. plies and pending are owned by the run
// goroutine; the log is written from any goroutine.
type gameTrace struct {
	fromPly  int // -1 until the first state
	plies    []PlyTrace
	pending  *PlyTrace // our move being chosen or sent
	ctr      GameCounters
	reported bool

	// Runners that followed the game before this one (from checkpoints),
	// and when this one started.
	runs     []RunInfo
	runStart time.Time
	runFrom  int       // plies on the board when this runner joined
	ckLast   time.Time // last checkpoint
	// notes are remarks for the report; earlierPanic, a crash of an
	// earlier run; lichess, lichess's export of the game when already
	// fetched; skipCurrentRun, no runner is following the game now.
	notes          []string
	takenBack      []PlyTrace
	earlierPanic   string
	lichess        json.RawMessage
	skipCurrentRun bool

	logMu      sync.Mutex
	log        []GameLogLine
	logDropped int
}

const gameLogMax = 4000

func (t *gameTrace) addLog(level, msg string) {
	t.logMu.Lock()
	defer t.logMu.Unlock()
	switch level {
	case "warn":
		t.ctr.Warnings++
	case "error":
		t.ctr.Errors++
	}
	if len(t.log) >= gameLogMax {
		n := gameLogMax / 4
		t.log = append(t.log[:0], t.log[n:]...)
		t.logDropped += n
	}
	t.log = append(t.log, GameLogLine{Time: time.Now(), Level: level, Message: msg})
}

// traceState records the plies a new state adds. Called from onState after
// the board is rebuilt, before anything else reacts to the state.
func (g *gameRunner) traceState(prevMoves int, s *lichess.GameState, at time.Time) {
	t := &g.trace
	moves := s.MoveList()
	if t.fromPly < 0 {
		t.fromPly, t.runFrom = len(moves), len(moves)
		g.resumeCheckpoint(len(moves))
		if len(moves) > 0 {
			return // resumed: the moves so far were played before us
		}
	}
	if len(moves) < prevMoves {
		// Takeback: plies no longer on the board move to takenBack.
		for len(t.plies) > 0 && t.plies[len(t.plies)-1].Ply >= len(moves) {
			if len(t.takenBack) < 100 {
				t.takenBack = append(t.takenBack, t.plies[len(t.plies)-1])
			}
			t.plies = t.plies[:len(t.plies)-1]
		}
		return
	}
	for ply := max(prevMoves, t.fromPly); ply < len(moves); ply++ {
		if n := len(t.plies); n > 0 && t.plies[n-1].Ply >= ply {
			continue
		}
		// SAN is added when the report is written: the board's positions
		// are shared with the live stats poller, and notnil/chess fills a
		// cache inside a position when asked for its moves.
		p := PlyTrace{Ply: ply, Move: moves[ply], At: at}
		if ply == len(moves)-1 {
			p.WTime, p.BTime = s.WTime, s.BTime
		}
		ours := g.plyIsWhite(ply) == (g.me == "white")
		if ours {
			p.Side = "us"
			if pd := t.pending; pd != nil && pd.Ply == ply {
				merged := *pd
				merged.At, merged.WTime, merged.BTime = p.At, p.WTime, p.BTime
				if merged.Move != p.Move {
					merged.Error = strings.TrimPrefix(merged.Error+"; ", "; ") + "board shows " + p.Move + ", we sent " + merged.Move
					merged.Move = p.Move
				}
				p = merged
				t.pending = nil
			}
			if ply == len(moves)-1 {
				p.ClockAfter = g.myTimeIn(s)
			}
		} else {
			p.Side = "them"
			// Did we expect it? Our previous move's ponder move.
			if n := len(t.plies); n > 0 && t.plies[n-1].Side == "us" && t.plies[n-1].Ply == ply-1 && t.plies[n-1].PonderMove != "" {
				pm := t.plies[n-1].PonderMove // UCI until the report is written
				exp := pm == p.Move || fixCastling(pm) == fixCastling(p.Move)
				p.Expected = &exp
			}
		}
		t.plies = append(t.plies, p)
	}
}

func (g *gameRunner) myTimeIn(s *lichess.GameState) int64 {
	if g.me == "white" {
		return s.WTime
	}
	return s.BTime
}

// tracePending starts the record of the move we are about to choose.
func (g *gameRunner) tracePending(plies int, clock int64) *PlyTrace {
	p := &PlyTrace{Ply: plies, Side: "us", ClockBefore: clock, LagEstMs: g.lag.estimate()}
	g.trace.pending = p
	return p
}

// traceResult fills the pending move with how it was chosen.
func traceResult(p *PlyTrace, res *engine.Result) {
	in := res.Info
	p.Move, p.PonderMove = res.Move, res.PonderMove
	p.Source = in.Source
	if p.Source == "" {
		p.Source = "engine"
	}
	if in.Score != nil {
		p.Bound = in.Score.Bound
		v, e := reportEval(*in.Score)
		p.Eval, p.EvalCP = e, &v
	}
	p.Depth, p.SelDepth, p.Nodes, p.NPS = in.Depth, in.SelDepth, in.Nodes, in.NPS
	p.EngineMs, p.HashFull, p.TBHits = in.TimeMs, in.HashFull, in.TBHits
	p.PV = append([]string(nil), in.PV...)
	p.Iterations, p.PonderHit = res.Iterations, res.PonderHit
	p.Resign, p.DrawOffer = res.Resign, res.DrawOffer
	if p.Source != "engine" {
		p.Limits, p.Ponder = nil, false
	}
}

// ---- writing the report ----

// writeLossReport builds and saves the report of a lost game. s is the final
// state (nil when the runner stopped before the game ended).
func (g *gameRunner) writeLossReport(s *lichess.GameState, incomplete, panicMsg string) {
	g.writeReport(s, "loss", incomplete, panicMsg)
}

// gameLogSaver is where the game log goes, nil when the bot does not keep
// one (config log_games off, or no store).
func (g *gameRunner) gameLogSaver() GameLogSaver {
	if !g.b.cfgSnapshot().LogGames {
		return nil
	}
	gs, _ := g.b.lossSaver.(GameLogSaver)
	return gs
}

// writeReport builds the game's report once and saves it where it belongs:
// with the loss reports when the game was lost (or its runner stopped
// early: incomplete), and in the game log when the game is over and the bot
// logs its games. result is win, draw or loss.
func (g *gameRunner) writeReport(s *lichess.GameState, result, incomplete, panicMsg string) {
	if g.trace.reported || g.full == nil {
		return
	}
	g.trace.reported = true
	type target struct {
		what string
		save func(string, *LossReport) (string, error)
	}
	var targets []target
	if ls, _ := g.b.lossSaver.(LossSaver); ls != nil && result == "loss" {
		targets = append(targets, target{"loss report", ls.SaveLossReport})
	}
	if gs := g.gameLogSaver(); gs != nil && incomplete == "" {
		targets = append(targets, target{"game report", func(id string, r *LossReport) (string, error) {
			return gs.SaveGameReport(id, r.gameLogCopy())
		}})
	}
	if len(targets) == 0 {
		return
	}
	defer func() {
		// A report is never worth a crash.
		if r := recover(); r != nil {
			g.logf("error", "writing game report: %v", r)
		}
	}()
	r := g.buildReport(s, result, incomplete, panicMsg)
	saved := targets[:0]
	for _, t := range targets {
		path, err := t.save(g.b.id, r)
		if err != nil {
			g.logf("warn", "saving %s: %v", t.what, err)
			continue
		}
		saved = append(saved, t)
		if t.what == "loss report" {
			g.logf("info", "Loss report saved: %s — %s", path, strings.Join(r.Diagnosis.Summary, "; "))
		} else {
			g.logf("info", "Game logged: %s", path)
		}
	}
	// Add lichess's record of the game once lichess has finalised it. The
	// report is saved first so that a shutdown cannot lose it.
	client := g.b.client
	if len(saved) == 0 || r.LichessExport != nil || incomplete != "" || client == nil {
		return
	}
	go func() {
		time.Sleep(3 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exp, err := client.ExportGameJSON(ctx, r.GameID)
		if err != nil {
			r.LichessExportError = err.Error()
		} else {
			r.LichessExport = exp
		}
		for _, t := range saved {
			if _, err := t.save(g.b.id, r); err != nil {
				g.b.logf("warn", "saving %s %s: %v", t.what, r.GameID, err)
			}
		}
	}()
}

func (g *gameRunner) buildLossReport(s *lichess.GameState, incomplete, panicMsg string) *LossReport {
	return g.buildReport(s, "loss", incomplete, panicMsg)
}

// buildReport is the game's report; result is win, draw or loss (from our
// side), and becomes incomplete when the runner stopped early.
func (g *gameRunner) buildReport(s *lichess.GameState, result, incomplete, panicMsg string) *LossReport {
	cfg := g.b.cfgSnapshot()
	st := g.state
	if s != nil {
		st = *s
	}
	us, opp := g.full.White, g.full.Black
	if g.me == "black" {
		us, opp = opp, us
	}
	r := &LossReport{
		About: reportAbout(result), Schema: lossReportSchema, Shinkansen: Version, Bot: g.b.id, Account: g.b.username(),
		GameID: g.id, URL: g.gameURL(), CreatedAt: time.Now(),
		Result: result, Status: st.Status, Winner: st.Winner, Incomplete: incomplete, Panic: panicMsg,
		Color: g.me, Us: us, Opponent: opp,
		Variant: g.full.Variant.Key, Speed: g.full.Speed, Rated: g.full.Rated,
		InitialFEN: g.full.InitialFEN, Moves: st.MoveList(), EndedAt: time.Now(),
		Counters: g.trace.ctr, TracedFromPly: max(g.trace.fromPly, 0),
	}
	if incomplete != "" {
		r.Result = "incomplete"
	}
	if r.Moves == nil {
		r.Moves = []string{}
	}
	if g.full.Clock != nil {
		r.InitialMs, r.IncrementMs = g.full.Clock.Initial, g.full.Clock.Increment
	}
	g.mu.Lock()
	r.StartedAt = g.view_.StartedAt
	if g.livePos != nil { // else the view's FEN is for display, without castling rights
		r.FinalFEN = g.view_.FEN
	}
	r.Chat = append([]ChatMessage(nil), g.chat...)
	g.mu.Unlock()
	r.SAN = g.sanMovetext()

	// Plies, with PVs converted to SAN from the position they were searched in.
	r.Plies = make([]PlyTrace, len(g.trace.plies))
	copy(r.Plies, g.trace.plies)
	g.checkBoard()
	for i := range r.Plies {
		g.sanTrace(&r.Plies[i])
	}
	r.TakenBack = append([]PlyTrace(nil), g.trace.takenBack...)
	if p := g.trace.pending; p != nil {
		cp := *p
		g.sanTrace(&cp)
		r.UnsentMove = &cp
	}

	// Log.
	g.trace.logMu.Lock()
	r.Log = append([]GameLogLine(nil), g.trace.log...)
	r.LogTruncated = g.trace.logDropped
	r.Counters.Warnings, r.Counters.Errors = g.trace.ctr.Warnings, g.trace.ctr.Errors
	g.trace.logMu.Unlock()

	// Engine and settings.
	r.Engine.Config = cfg.Engine
	if g.eng != nil {
		r.Engine.Name, r.Engine.Protocol = g.eng.Name(), g.eng.Protocol()
		r.Engine.Options = g.eng.Options()
	}
	r.Play = PlaySettings{
		MoveOverhead: cfg.MoveOverhead, FakeThinkTime: cfg.FakeThinkTime, RateLimitingDelay: cfg.RateLimitingDelay, MovePacing: cfg.MovePacing,
		AbortTime: cfg.AbortTime, Concurrency: cfg.Challenge.Concurrency, CorrespondenceMoveTime: cfg.Correspondence.MoveTime,
	}
	if or, ok := g.eng.(engine.OptionReporter); ok {
		r.Engine.OptionValues = or.OptionValues()
	}
	r.Server = g.serverReport()
	r.Setup = buildSetup(r, cfg, g.full.DaysPerTurn, g.eng)
	r.Notes = append([]string(nil), g.trace.notes...)
	r.LichessExport = g.trace.lichess
	if r.Panic == "" {
		r.Panic = g.trace.earlierPanic
	}
	r.Runs = append([]RunInfo(nil), g.trace.runs...)
	if !g.trace.skipCurrentRun {
		cur := g.currentRun()
		cur.ToPly, cur.EndedAt, cur.End, cur.Panic = len(r.Moves), time.Now(), "game over", panicMsg
		if incomplete != "" {
			cur.End = incomplete
		}
		r.Runs = append(r.Runs, cur)
	}
	if len(r.Runs) > 1 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d runners followed this game (shinkansen restarted or reconnected mid-game): see runs", len(r.Runs)))
	}
	if r.TracedFromPly > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("plies before %d were played before any runner traced the game", r.TracedFromPly))
	}
	if !r.StartedAt.IsZero() {
		r.APIRequests = lichess.RequestsBetween(r.StartedAt.Add(-time.Second), r.EndedAt, 4000)
	}
	r.Diagnosis = diagnose(r, g)
	r.PGN = g.lossPGN(r, st)
	return r
}

// buildSetup gathers the settings that shaped play. eng may be nil.
func buildSetup(r *LossReport, cfg *config.Config, days int, eng engine.Engine) GameSetup {
	su := GameSetup{
		TimeControl: timeControl(r.InitialMs, r.IncrementMs, days),
		InitialMs:   r.InitialMs, IncrementMs: r.IncrementMs, DaysPerTurn: days,
		Engine: r.Engine.Name, Ponder: cfg.Engine.Ponder,
		MoveOverheadMs: cfg.MoveOverhead, FakeThinkTime: cfg.FakeThinkTime,
		OwnBook: cfg.Engine.Polyglot.Enabled, OnlineMoves: onlineMovesOn(cfg.Engine.OnlineMoves),
		ShareThreads: r.Server.Settings.ShareThreads, Solo: r.Server.Solo,
		CPUs: r.Server.CPUs, GamesPlaying: r.Server.GamesPlaying,
	}
	if su.Engine == "" {
		su.Engine = cfg.Engine.Name
	}
	gc := cfg.Engine.UCIGoCommands
	if r.Engine.Protocol == "xboard" || cfg.Engine.Protocol == "xboard" {
		gc = cfg.Engine.XBoardGoCommands
	}
	if gc != (config.GoCommands{}) {
		su.GoCommands = &gc
	}
	// Options: what the engine reports, else the config.
	opt := func(name string) (string, bool) {
		for k, v := range r.Engine.OptionValues {
			if strings.EqualFold(k, name) {
				return v, true
			}
		}
		for k, v := range cfg.Engine.UCIOptions {
			if strings.EqualFold(k, name) {
				return fmt.Sprint(v), true
			}
		}
		return "", false
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	if v, ok := opt("Hash"); ok {
		su.HashMB = atoi(v)
	}
	if v, ok := opt("MultiPV"); ok {
		su.MultiPV = atoi(v)
	}
	if v, ok := opt("SyzygyPath"); ok && v != "<empty>" {
		su.SyzygyPath = v
	}
	if v, ok := opt("Threads"); ok {
		su.Threads = atoi(v)
	}
	if tr, ok := eng.(engine.ThreadReporter); ok {
		if n := tr.Threads(); n > 0 {
			su.Threads = n
		}
	}
	for _, p := range append(append([]PlyTrace(nil), r.Plies...), r.TakenBack...) {
		if p.Side != "us" || p.Threads <= 0 {
			continue
		}
		if su.ThreadsMin == 0 || p.Threads < su.ThreadsMin {
			su.ThreadsMin = p.Threads
		}
		su.ThreadsMax = max(su.ThreadsMax, p.Threads)
	}
	if su.ThreadsMin == su.ThreadsMax && su.ThreadsMin > 0 && su.Threads == 0 {
		su.Threads = su.ThreadsMin
	}
	return su
}

func onlineMovesOn(o config.OnlineMovesConfig) bool {
	return o.ChessDB.Enabled || o.LichessCloudAnalysis.Enabled || o.LichessOpeningExplorer.Enabled || o.OnlineEGTB.Enabled
}

// timeControl is lichess's notation: minutes+seconds.
func timeControl(initialMs, incrementMs int64, days int) string {
	switch {
	case days > 0:
		if days == 1 {
			return "1 day"
		}
		return fmt.Sprintf("%d days", days)
	case initialMs == 0 && incrementMs == 0:
		return "unlimited"
	}
	min := strconv.FormatFloat(float64(initialMs)/60000, 'f', -1, 64)
	inc := strconv.FormatFloat(float64(incrementMs)/1000, 'f', -1, 64)
	return min + "+" + inc
}

// String is the setup in one line, for the diagnosis summary.
func (su GameSetup) String() string {
	plural := func(n int, what string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s", what)
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	parts := []string{su.TimeControl}
	if su.Engine != "" {
		parts = append(parts, su.Engine)
	}
	switch {
	case su.ThreadsMin > 0 && su.ThreadsMin != su.ThreadsMax:
		parts = append(parts, fmt.Sprintf("%d-%d threads", su.ThreadsMin, su.ThreadsMax))
	case su.ThreadsMax > 0:
		parts = append(parts, plural(su.ThreadsMax, "thread"))
	case su.Threads > 0:
		parts = append(parts, plural(su.Threads, "thread"))
	}
	if su.HashMB > 0 {
		parts = append(parts, fmt.Sprintf("hash %d MB", su.HashMB))
	}
	parts = append(parts, map[bool]string{true: "ponder on", false: "ponder off"}[su.Ponder])
	if su.MultiPV > 1 {
		parts = append(parts, fmt.Sprintf("multipv %d", su.MultiPV))
	}
	parts = append(parts, fmt.Sprintf("move overhead %d ms", su.MoveOverheadMs))
	if gc := su.GoCommands; gc != nil {
		var fixed []string
		if gc.MoveTime > 0 {
			fixed = append(fixed, fmt.Sprintf("movetime %d ms", gc.MoveTime))
		}
		if gc.Depth > 0 {
			fixed = append(fixed, fmt.Sprintf("depth %d", gc.Depth))
		}
		if gc.Nodes > 0 {
			fixed = append(fixed, fmt.Sprintf("nodes %d", gc.Nodes))
		}
		parts = append(parts, "fixed "+strings.Join(fixed, " "))
	}
	if su.ShareThreads {
		parts = append(parts, "threads shared between games")
	}
	if su.Solo {
		parts = append(parts, "solo")
	}
	parts = append(parts, plural(su.GamesPlaying, "game")+" playing", plural(su.CPUs, "CPU"))
	return strings.Join(parts, ", ")
}

// sanTrace converts a traced move's PV and ponder move to SAN, from the
// position before the move.
func (g *gameRunner) sanTrace(p *PlyTrace) {
	if g.board == nil {
		return
	}
	// Positions()[i] is the position before move i; the last one is the
	// current position (where an unsent move was searched).
	pos := g.board.Positions()
	if p.Ply >= len(pos) {
		return
	}
	p.FEN = pos[p.Ply].String()
	at := privatePos(p.FEN)
	if at == nil {
		return
	}
	if mv := g.board.Moves(); p.SAN == "" && p.Ply < len(mv) {
		if m := legalUCI(at, p.Move); m != nil {
			p.SAN = chess.AlgebraicNotation{}.Encode(at, m)
		}
	}
	if p.Side != "us" {
		return
	}
	if p.PonderMove != "" && p.Move != "" {
		if line := sanLine(at, []string{p.Move, p.PonderMove}); len(line) == 2 {
			p.PonderMove = line[1]
		}
	}
	if len(p.PV) > 0 {
		p.PV = sanLine(at, p.PV)
	}
	if len(p.Iterations) > 0 {
		its := make([]engine.Iteration, len(p.Iterations))
		copy(its, p.Iterations)
		for i := range its {
			its[i].PV = sanLine(at, its[i].PV)
		}
		p.Iterations = its
	}
}

// checkBoard replays the game's moves on a fresh board and, where the live
// board's positions differ (seen in game LC0uBHqU: three positions held the
// board after our move with the counters from before it), logs the first
// difference and uses the replay for the report.
func (g *gameRunner) checkBoard() {
	if g.board == nil {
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
	fresh := chess.NewGame(opts...)
	for _, m := range g.boardMoves {
		if !playUCI(fresh, m) {
			return
		}
	}
	live, want := g.board.Positions(), fresh.Positions()
	bad := 0
	for i := range min(len(live), len(want)) {
		if live[i].String() != want[i].String() {
			if bad == 0 {
				g.logf("warn", "live board corrupted at ply %d: %s, replay %s", i, live[i], want[i])
			}
			bad++
		}
	}
	if bad > 0 {
		g.logf("warn", "live board: %d corrupted positions; the report uses a replay", bad)
		g.board = fresh
	}
}

// privatePos is a fresh position from fen, shared with no one (nil if the
// FEN does not parse).
func privatePos(fen string) *chess.Position {
	f, err := chess.FEN(fen)
	if err != nil {
		return nil
	}
	return chess.NewGame(f).Position()
}

func (g *gameRunner) serverReport() ServerReport {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	sr := ServerReport{
		CPUs: runtime.NumCPU(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, GoVersion: runtime.Version(),
		Goroutines: runtime.NumGoroutine(), HeapMB: ms.HeapAlloc >> 20,
	}
	sr.Hostname, _ = os.Hostname()
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		sr.LoadAvg = strings.TrimSpace(string(b))
	}
	if g.b.settings != nil {
		sr.Settings = g.b.settings()
	}
	if g.b.soloBot != nil {
		sr.Solo = g.b.soloBot() == g.b.id
	}
	g.b.mu.Lock()
	for id := range g.b.games {
		if id != g.id {
			sr.GamesStarted = append(sr.GamesStarted, id)
		}
	}
	sr.GamesPlaying = len(g.b.games)
	g.b.mu.Unlock()
	sort.Strings(sr.GamesStarted)
	return sr
}

// ---- diagnosis ----

func termination(status string, weResigned bool) string {
	switch status {
	case "mate":
		return "checkmated"
	case "resign":
		if weResigned {
			return "we resigned (draw_or_resign settings)"
		}
		return "resigned"
	case "outoftime":
		return "lost on time"
	case "timeout":
		return "left the game: lichess declared the opponent the winner after we stopped responding"
	case "stalemate", "draw":
		return status
	case "variantEnd":
		return "lost by variant rule"
	case "cheat":
		return "cheat detected"
	case "noStart":
		return "did not start"
	}
	return status
}

// resultTermination is termination for any result: how a game we won or
// drew ended.
func resultTermination(result, status string, weResigned bool) string {
	switch result {
	case "win":
		switch status {
		case "mate":
			return "won by checkmate"
		case "resign":
			return "opponent resigned"
		case "outoftime":
			return "won on time"
		case "timeout":
			return "opponent left the game"
		case "variantEnd":
			return "won by variant rule"
		}
		return "won (" + status + ")"
	case "draw":
		switch status {
		case "stalemate":
			return "draw by stalemate"
		case "outoftime":
			return "draw: time ran out with insufficient material to win"
		case "draw":
			return "draw"
		}
		return "draw (" + status + ")"
	}
	return termination(status, weResigned)
}

func diagnose(r *LossReport, g *gameRunner) Diagnosis {
	d := Diagnosis{MoveSources: map[string]int{}}
	label := func(p PlyTrace) string {
		mv := p.SAN
		if mv == "" {
			mv = p.Move
		}
		return g.moveLabel(p.Ply) + " " + mv
	}
	for _, p := range r.Plies {
		if p.Side == "us" && p.Resign {
			d.WeResigned = true
		}
	}
	if r.UnsentMove != nil && r.UnsentMove.Resign {
		d.WeResigned = true
	}
	d.Termination = resultTermination(r.Result, r.Status, d.WeResigned)
	if r.Result == "incomplete" {
		d.Termination = "runner stopped mid-game: " + r.Incomplete
	}

	var ours []PlyTrace
	for _, p := range r.Plies {
		if p.Side == "us" {
			ours = append(ours, p)
		}
	}
	// Clock and time use.
	var slow []PlyRef
	var depths []int
	for _, p := range ours {
		d.MoveSources[p.Source]++
		think := p.PrepMs + p.SearchMs + p.OtherMs + p.SendMs
		d.TotalThinkMs += think
		slow = append(slow, PlyRef{Ply: p.Ply, Label: label(p), Ms: think})
		if p.LagMs != nil && *p.LagMs > 0 {
			d.TotalLagMs += *p.LagMs
			d.MaxLagMs = max(d.MaxLagMs, *p.LagMs)
		}
		for _, c := range []int64{p.ClockBefore, p.ClockAfter} {
			if c > 0 && (d.MinClockMs == nil || c < *d.MinClockMs) {
				v := c
				d.MinClockMs = &v
			}
		}
		if p.Source == "engine" && p.Depth > 0 {
			depths = append(depths, p.Depth)
		}
	}
	books := map[string]bool{}
	for _, p := range ours {
		t := p.Telemetry
		if t != nil && t.Book != nil && p.Source == "engine" {
			d.EngineBookMoves++
			ply := p.Ply
			d.LastEngineBookPly = &ply
			if k := t.Book.Source + ":" + t.Book.Book; !books[k] {
				books[k] = true
				d.EngineBooks = append(d.EngineBooks, k)
			}
			continue
		}
		if p.Source != "engine" {
			continue
		}
		if t != nil && t.Time != nil && t.Time.Hard > 0 {
			ref := PlyRef{Ply: p.Ply, Label: label(p), Ms: p.SearchMs, BudgetMs: t.Time.Hard, ClockMs: p.ClockBefore}
			if p.SearchMs > t.Time.Hard+100 {
				d.BudgetOverruns = append(d.BudgetOverruns, ref)
			}
			if p.ClockBefore > 0 && t.Time.Hard >= p.ClockBefore {
				d.BudgetOverClock = append(d.BudgetOverClock, ref)
			}
		}
		if p.EngineMs > 0 && p.SearchMs-p.EngineMs > 300 && !p.PonderHit {
			d.SearchOverhead = append(d.SearchOverhead, PlyRef{Ply: p.Ply, Label: label(p), Ms: p.SearchMs - p.EngineMs, ClockMs: p.ClockBefore})
		}
	}
	sort.Slice(slow, func(i, j int) bool { return slow[i].Ms > slow[j].Ms })
	if len(slow) > 5 {
		slow = slow[:5]
	}
	d.SlowestMoves = slow

	// Shallow searches: engine moves at less than half the median depth.
	if len(depths) >= 5 {
		sorted := append([]int(nil), depths...)
		sort.Ints(sorted)
		med := sorted[len(sorted)/2]
		for _, p := range ours {
			// A decided position (mate or tablebase result) or a tablebase
			// root probe is answered at depth 1 on purpose.
			decided := p.EvalCP != nil && abs(*p.EvalCP) >= tbEvalCP
			if p.Source == "engine" && p.Depth > 0 && p.Depth*2 < med && !decided && !(p.TBHits > 0 && p.Depth <= 2) {
				d.ShallowMoves = append(d.ShallowMoves, PlyRef{Ply: p.Ply, Label: label(p), Depth: p.Depth, Ms: p.SearchMs})
			}
		}
		if len(d.ShallowMoves) > 10 {
			d.ShallowMoves = d.ShallowMoves[:10]
		}
	}

	// Evaluation: best point, where it turned losing, biggest drops.
	var evals []PlyTrace
	for _, p := range ours {
		if p.EvalCP != nil && p.Bound == "" {
			evals = append(evals, p)
		}
	}
	best := -1
	for i, p := range evals {
		if best < 0 || *p.EvalCP > *evals[best].EvalCP {
			best = i
		}
	}
	if best >= 0 {
		ply := evals[best].Ply
		d.BestEvalPly, d.BestEval = &ply, evals[best].Eval
	}
	for i := len(evals) - 1; i >= 0 && *evals[i].EvalCP <= -150; i-- {
		ply := evals[i].Ply
		d.LosingFromPly = &ply
	}
	// Book exit: the last move from any book, then our first exact eval.
	var lastBook *PlyTrace
	for i, p := range ours {
		if p.Source == "book" || (p.Source == "engine" && p.Telemetry != nil && p.Telemetry.Book != nil) {
			lastBook = &ours[i]
		}
	}
	if lastBook != nil {
		for _, p := range evals {
			if p.Ply > lastBook.Ply {
				d.BookExit = &BookExit{LastBookPly: lastBook.Ply, LastBookLabel: label(*lastBook), Ply: p.Ply, Eval: p.Eval, EvalCP: *p.EvalCP}
				break
			}
		}
	}
	var drops []EvalDrop
	for i := 1; i < len(evals); i++ {
		a, b := evals[i-1], evals[i]
		drop := clampEval(*a.EvalCP) - clampEval(*b.EvalCP)
		loss := expectedLoss(*a.EvalCP, *b.EvalCP)
		if drop < 100 || loss < 5 {
			continue
		}
		ed := EvalDrop{Ply: a.Ply, Label: label(a), Before: a.Eval, After: b.Eval, DropCP: drop, ExpectedLoss: loss}
		for _, q := range r.Plies {
			if q.Ply == a.Ply+1 && q.Side == "them" {
				ed.Reply, ed.Expected = q.SAN, q.Expected
				if ed.Reply == "" {
					ed.Reply = q.Move
				}
			}
		}
		drops = append(drops, ed)
	}
	sort.SliceStable(drops, func(i, j int) bool {
		if drops[i].ExpectedLoss != drops[j].ExpectedLoss {
			return drops[i].ExpectedLoss > drops[j].ExpectedLoss
		}
		return drops[i].DropCP > drops[j].DropCP
	})
	if len(drops) > 5 {
		drops = drops[:5]
	}
	d.EvalDrops = drops

	// Summary lines, most telling first.
	add := func(f string, a ...any) { d.Summary = append(d.Summary, fmt.Sprintf(f, a...)) }
	add("%s after %d plies (%s %s, as %s vs %s %d)", d.Termination, len(r.Moves), r.Speed, r.Variant, r.Color, r.Opponent.DisplayName(), r.Opponent.Rating)
	add("setup: %s", r.Setup)
	if r.Panic != "" {
		add("the game runner panicked: %s", firstLine(r.Panic))
	}
	if r.UnsentMove != nil {
		u := r.UnsentMove
		what := "was being chosen"
		if u.Move != "" {
			what = "chose " + u.Move + " but it never reached the board"
		}
		add("at ply %d we %s (clock %d ms when the position arrived)%s", u.Ply, what, u.ClockBefore, errSuffix(u.Error))
	}
	if r.Status == "outoftime" || r.Status == "timeout" || r.Result == "incomplete" {
		if d.MinClockMs != nil {
			add("lowest clock seen %d ms; total think %d ms, total lag %d ms (max %d ms on one move)", *d.MinClockMs, d.TotalThinkMs, d.TotalLagMs, d.MaxLagMs)
		}
		if len(slow) > 0 {
			add("slowest move %s took %d ms", slow[0].Label, slow[0].Ms)
		}
		if g.trace.fromPly > 0 {
			add("the runner joined at ply %d (restart or reconnect): the moves before have no trace", g.trace.fromPly)
		}
	}
	if c := r.Counters; c.EngineRestarts+c.StreamReconnects+c.MoveErrors+c.RejectedMoves > 0 {
		add("trouble: %d engine restarts, %d stream reconnects, %d move errors, %d rejected moves", c.EngineRestarts, c.StreamReconnects, c.MoveErrors, c.RejectedMoves)
	}
	if x := d.BookExit; x != nil && x.EvalCP <= bookExitBadCP {
		add("left the book already behind: first search after the last book move %s (ply %d) said %s at ply %d; re-analyse that book move and the ones before it", x.LastBookLabel, x.LastBookPly, x.Eval, x.Ply)
	}
	if d.BestEvalPly != nil && d.LosingFromPly != nil {
		add("best eval %s at ply %d; losing (≤ -1.50) from ply %d on", d.BestEval, *d.BestEvalPly, *d.LosingFromPly)
	}
	if len(drops) > 0 {
		x := drops[0]
		exp := ""
		if x.Expected != nil && !*x.Expected {
			exp = ", a reply we did not expect"
		}
		add("biggest eval drop %s → %s after %s and %s%s (%d points of expected score lost); the mistake may be earlier: re-analyse the moves before it", x.Before, x.After, x.Label, x.Reply, exp, x.ExpectedLoss)
	}
	if d.EngineBookMoves > 0 {
		add("the engine played %d moves from its own book (%s), the last at ply %d", d.EngineBookMoves, strings.Join(d.EngineBooks, ", "), *d.LastEngineBookPly)
	}
	if n := len(d.BudgetOverruns); n > 0 {
		x := d.BudgetOverruns[0]
		add("%d searches ran past the engine's hard time limit (first: %s, %d ms against %d ms)", n, x.Label, x.Ms, x.BudgetMs)
	}
	if n := len(d.BudgetOverClock); n > 0 {
		x := d.BudgetOverClock[0]
		add("%d times the engine's hard limit was at or above our whole clock (first: %s, limit %d ms, clock %d ms)", n, x.Label, x.BudgetMs, x.ClockMs)
	}
	if n := len(d.SearchOverhead); n > 0 {
		add("%d searches took >300 ms longer by our clock than the engine reported (engine slow to answer go/stop, or a busy machine)", n)
	}
	for _, n := range r.Notes {
		add("note: %s", n)
	}
	if len(d.ShallowMoves) > 0 {
		add("%d engine moves searched under half the median depth (first: %s, depth %d)", len(d.ShallowMoves), d.ShallowMoves[0].Label, d.ShallowMoves[0].Depth)
	}
	if len(d.MoveSources) == 0 {
		d.MoveSources = nil
	}
	return d
}

// clampEval keeps mate scores from swamping eval drops.
func clampEval(cp int) int { return min(max(cp, -2000), 2000) }

// Engines report tablebase (and other proven) wins and losses as huge
// centipawn scores: Stockfish and Esper use about 20000 minus the distance.
// The report puts every such score at ±tbEvalCP, between real evals and
// mates (±100000), and says so in eval.
const (
	tbScoreCP = 10000
	tbEvalCP  = 50000
)

// reportEval gives eval_cp and eval for a score.
func reportEval(s engine.Score) (int, string) {
	v := s.Value()
	if s.IsMate || abs(v) < tbScoreCP {
		return v, s.String()
	}
	if v > 0 {
		return tbEvalCP, "TB win (" + s.String() + ")"
	}
	return -tbEvalCP, "TB loss (" + s.String() + ")"
}

// winningChances is lichess's curve from centipawns to -1..1.
func winningChances(cp int) float64 {
	return 2/(1+math.Exp(-0.00368208*float64(clampEval(cp)))) - 1
}

// expectedLoss is how many points of 100 our expected score fell from
// before to after.
func expectedLoss(before, after int) int {
	return int(math.Round(50 * (winningChances(before) - winningChances(after))))
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func errSuffix(e string) string {
	if e == "" {
		return ""
	}
	return ": " + e
}

// sanMovetext is the game so far as numbered SAN ("1. e4 e5 2. Nf3"), ""
// without a board.
func (g *gameRunner) sanMovetext() string { return g.movetext(nil) }

// movetext is sanMovetext with a PGN comment after each move comment has
// something to say about (its argument is the ply).
func (g *gameRunner) movetext(comment func(int) string) string {
	if g.board == nil {
		return ""
	}
	pos, mv := g.board.Positions(), g.board.Moves()
	var b strings.Builder
	commented := false
	for i, m := range mv {
		label := g.moveLabel(i)
		if g.plyIsWhite(i) || i == 0 || commented {
			// PGN restates the move number ("12... Nf6") after a comment.
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(label + " ")
		} else {
			b.WriteByte(' ')
		}
		san := chess.UCINotation{}.Encode(pos[i], m)
		if at := privatePos(pos[i].String()); at != nil {
			if lm := legalUCI(at, san); lm != nil {
				san = chess.AlgebraicNotation{}.Encode(at, lm)
			}
		}
		b.WriteString(san)
		commented = false
		if comment != nil {
			if c := comment(i); c != "" {
				b.WriteString(" { " + c + " }")
				commented = true
			}
		}
	}
	return b.String()
}

// pgnClock is a clock in ms as PGN's [%clk h:mm:ss].
func pgnClock(ms int64) string {
	s := max(ms, 0) / 1000
	return fmt.Sprintf("[%%clk %d:%02d:%02d]", s/3600, s/60%60, s%60)
}

// pgnComment is what the trace knows about a ply, the way lichess writes it:
// our eval from White's point of view and the mover's clock after the move.
func pgnComment(p PlyTrace, white, weAreWhite bool) string {
	var parts []string
	if p.Side == "us" && p.EvalCP != nil && abs(*p.EvalCP) < tbEvalCP {
		cp := *p.EvalCP
		if !weAreWhite {
			cp = -cp
		}
		parts = append(parts, fmt.Sprintf("[%%eval %.2f]", float64(cp)/100))
	}
	if clk := map[bool]int64{true: p.WTime, false: p.BTime}[white]; clk > 0 {
		parts = append(parts, pgnClock(clk))
	}
	if p.Side == "us" && p.Source != "" && p.Source != "engine" {
		parts = append(parts, p.Source)
	}
	return strings.Join(parts, " ")
}

// lossPGN is the game as PGN with headers and, on traced plies, our evals
// and the clocks as comments.
func (g *gameRunner) lossPGN(r *LossReport, st lichess.GameState) string {
	if r.SAN == "" {
		return ""
	}
	white, black := r.Us, r.Opponent
	if r.Color == "black" {
		white, black = black, white
	}
	result := "*" // incomplete
	switch r.Result {
	case "draw":
		result = "1/2-1/2"
	case "win", "loss":
		result = "0-1"
		if (r.Result == "win") == (r.Color == "white") {
			result = "1-0"
		}
	}
	var b strings.Builder
	h := func(k, v string) { fmt.Fprintf(&b, "[%s \"%s\"]\n", k, pgnEscaper.Replace(v)) }
	h("Event", fmt.Sprintf("%s %s %s", map[bool]string{true: "Rated", false: "Casual"}[r.Rated], r.Speed, r.Variant))
	h("Site", r.URL)
	h("Date", r.StartedAt.UTC().Format("2006.01.02"))
	h("White", white.Name)
	h("Black", black.Name)
	h("Result", result)
	h("UTCDate", r.StartedAt.UTC().Format("2006.01.02"))
	h("UTCTime", r.StartedAt.UTC().Format("15:04:05"))
	h("WhiteElo", fmt.Sprint(white.Rating))
	h("BlackElo", fmt.Sprint(black.Rating))
	if white.Title != "" {
		h("WhiteTitle", white.Title)
	}
	if black.Title != "" {
		h("BlackTitle", black.Title)
	}
	if r.InitialMs > 0 {
		h("TimeControl", fmt.Sprintf("%d+%d", r.InitialMs/1000, r.IncrementMs/1000))
	}
	if r.Variant != "" && r.Variant != "standard" {
		h("Variant", r.Variant)
	}
	if r.InitialFEN != "" && r.InitialFEN != "startpos" {
		h("SetUp", "1")
		h("FEN", r.InitialFEN)
	}
	h("Termination", r.Diagnosis.Termination)
	traced := map[int]PlyTrace{}
	for _, p := range r.Plies {
		traced[p.Ply] = p
	}
	moves := g.movetext(func(ply int) string {
		p, ok := traced[ply]
		if !ok {
			return ""
		}
		return pgnComment(p, g.plyIsWhite(ply), r.Color == "white")
	})
	if moves == "" {
		moves = r.SAN
	}
	b.WriteString("\n" + moves + " " + result + "\n")
	return b.String()
}

// pgnEscaper quotes a PGN tag value.
var pgnEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
