// Package engine talks to chess engines over UCI or XBoard, or runs
// built-in ("homemade") Go engines, behind one interface.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"shinkansen/internal/config"
)

// Score is from the point of view of the side to move when the search started.
type Score struct {
	CP     int    `json:"cp"`
	Mate   int    `json:"mate"` // >0 we mate in N, <0 we get mated
	IsMate bool   `json:"is_mate"`
	Bound  string `json:"bound,omitempty"` // lowerbound|upperbound
}

// Value converts the score to centipawns, mapping mates to large values.
func (s Score) Value() int {
	if !s.IsMate {
		return s.CP
	}
	if s.Mate > 0 {
		return 100000 - s.Mate
	}
	return -100000 - s.Mate
}

func (s Score) String() string {
	if s.IsMate {
		return fmt.Sprintf("#%d", s.Mate)
	}
	return fmt.Sprintf("%+.2f", float64(s.CP)/100)
}

type Info struct {
	Depth    int    `json:"depth,omitempty"`
	SelDepth int    `json:"seldepth,omitempty"`
	Nodes    int64  `json:"nodes,omitempty"`
	NPS      int64  `json:"nps,omitempty"`
	TimeMs   int64  `json:"time,omitempty"`
	TBHits   int64  `json:"tbhits,omitempty"`
	HashFull int    `json:"hashfull,omitempty"`
	Score    *Score `json:"score,omitempty"`
	// WDL is the engine's win/draw/loss estimate in per mille, from the same
	// side as Score (UCI_ShowWDL); nil when the engine sends none.
	WDL    *[3]int  `json:"wdl,omitempty"`
	PV     []string `json:"pv,omitempty"`
	Source string   `json:"source,omitempty"` // engine|book|chessdb|cloud|explorer|egtb
}

type Limits struct {
	WTime    int64 `json:"wtime"` // ms
	BTime    int64 `json:"btime"`
	WInc     int64 `json:"winc"`
	BInc     int64 `json:"binc"`
	MoveTime int64 `json:"movetime,omitempty"` // ms
	Depth    int   `json:"depth,omitempty"`
	Nodes    int64 `json:"nodes,omitempty"`
	// Initial clock and increment for XBoard's level command.
	InitialMs   int64 `json:"initial_ms,omitempty"`
	IncrementMs int64 `json:"increment_ms,omitempty"`
}

type SearchRequest struct {
	InitialFEN  string // "" or "startpos" = standard start
	Moves       []string
	Variant     string // lichess variant key
	WhiteToMove bool
	Limits      Limits
	Ponder      bool     // keep pondering after returning a move
	SearchMoves []string // restrict search (online EGTB "suggest")
	// ClockStart is when our clock started running (zero: when Search is
	// called). Lag is what a move costs our clock beyond the time between
	// ClockStart and the move going out, in ms. Together they turn the clock
	// lichess last reported into the one the engine really has: see
	// liveLimits and ponderLimits.
	ClockStart time.Time
	Lag        int64
}

// liveLimits is the clock to search with once spent ms of it have gone since
// ClockStart. Our move will also cost Lag, so that comes off our time, and
// it comes off every later move too, so it comes off our increment: an
// engine shown the full increment plans to spend about that much a move,
// and with lag near the increment it loses the lag every move until it
// flags (a 30+2 game lost on time with ~1.7 s of lag a move).
func liveLimits(req SearchRequest, spent int64) Limits {
	l := req.Limits
	if l.WTime <= 0 && l.BTime <= 0 {
		return l // not a clock search (movetime, depth, nodes)
	}
	lag := max64(req.Lag, 0)
	spent = max64(spent, 0) + lag
	if req.WhiteToMove {
		l.WTime = max64(l.WTime-spent, 1)
		l.WInc = max64(l.WInc-lag, 0)
	} else {
		l.BTime = max64(l.BTime-spent, 1)
		l.BInc = max64(l.BInc-lag, 0)
	}
	l.IncrementMs = max64(l.IncrementMs-lag, 0)
	return l
}

type Result struct {
	Move       string `json:"move"`
	PonderMove string `json:"ponder,omitempty"`
	Info       Info   `json:"info"`
	// Iterations is how the search developed, one entry per depth (UCI
	// engines); PonderHit, that it came from a ponder search the opponent's
	// move confirmed (its iterations include the pondering).
	Iterations []Iteration `json:"iterations,omitempty"`
	PonderHit  bool        `json:"ponderhit,omitempty"`
	// Telemetry is the engine's telemetry as the search ended (book move,
	// time budget, root moves), before a ponder search replaces it.
	Telemetry *Telemetry `json:"telemetry,omitempty"`
	// TimeManager is the engine's time manager as it changed during the
	// search (telemetry lines carrying one, all its fields kept), and
	// TelemetryLast the search's last telemetry line, raw.
	TimeManager   []TMSample      `json:"time_manager,omitempty"`
	TelemetryLast json.RawMessage `json:"telemetry_last,omitempty"`
	Resign        bool            `json:"resign,omitempty"`
	DrawOffer     bool            `json:"draw_offer,omitempty"`
}

type Option struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"` // check|spin|combo|button|string
	Default string   `json:"default"`
	Min     string   `json:"min,omitempty"`
	Max     string   `json:"max,omitempty"`
	Vars    []string `json:"vars,omitempty"`
}

type Engine interface {
	Name() string
	Protocol() string
	Options() []Option
	// NewGame prepares for a fresh game of the given lichess variant.
	NewGame(variant string) error
	Search(ctx context.Context, req SearchRequest) (*Result, error)
	// StopPondering cancels any background ponder search.
	StopPondering()
	LastInfo() Info
	Quit()
}

// Opponent is the other player of a game, as told to the engine.
type Opponent struct {
	Name   string
	Title  string
	Rating int
	Bot    bool
}

// OpponentSetter is implemented by engines that can be told who they are
// playing. ownRating is the bot's rating in the game's speed (0: unknown).
type OpponentSetter interface {
	SetOpponent(opp Opponent, ownRating int)
}

// Logger receives engine diagnostics (stderr, info strings, protocol errors).
type Logger func(format string, args ...any)

// New starts the engine described by cfg.
func New(cfg config.EngineConfig, log Logger) (Engine, error) {
	if log == nil {
		log = func(string, ...any) {}
	}
	switch cfg.Protocol {
	case "homemade":
		return newHomemade(cfg)
	case "uci", "xboard":
	default:
		return nil, fmt.Errorf("unknown engine protocol %q", cfg.Protocol)
	}
	path := ResolvePath(cfg)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("engine binary: %w", err)
	}
	args := commandLineArgs(cfg.EngineOptions)
	wd := cfg.WorkingDir
	if wd == "" {
		wd = filepath.Dir(path)
	}
	p, err := startProcess(path, args, wd, cfg.SilenceStderr, log)
	if err != nil {
		return nil, err
	}
	if cfg.Protocol == "uci" {
		return newUCI(p, cfg, log)
	}
	return newXBoard(p, cfg, log)
}

func ResolvePath(cfg config.EngineConfig) string {
	if filepath.IsAbs(cfg.Name) || cfg.Dir == "" {
		return cfg.Name
	}
	return filepath.Join(cfg.Dir, cfg.Name)
}

// commandLineArgs mirrors lichess-bot's engine_options: key: value -> --key=value.
func commandLineArgs(opts map[string]any) []string {
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var args []string
	for _, k := range keys {
		v := opts[k]
		if v == nil {
			args = append(args, "--"+k)
			continue
		}
		args = append(args, fmt.Sprintf("--%s=%v", k, v))
	}
	return args
}

func optionValue(v any) string {
	switch t := v.(type) {
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

// uciVariantName maps lichess variant keys to the UCI_Variant names used by
// Fairy-Stockfish and similar engines.
func uciVariantName(key string) string {
	switch key {
	case "", "standard", "fromPosition", "chess960":
		return "chess"
	case "kingOfTheHill":
		return "kingofthehill"
	case "racingKings":
		return "racingkings"
	case "threeCheck":
		return "3check"
	}
	return strings.ToLower(key)
}

func isStartpos(fen string) bool {
	return fen == "" || fen == "startpos" || fen == StartFEN
}

const StartFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// PonderReporter is implemented by engines that can ponder; Pondering is
// safe to call from any goroutine.
type PonderReporter interface {
	Pondering() bool
}

// ThreadSetter is implemented by engines whose number of search threads can
// be changed while a game is on. SetThreads(0) restores the configured
// count. It reports whether the engine can do it at all.
type ThreadSetter interface {
	SetThreads(n int) bool
}

// OptionReporter is implemented by engines that can say the value of each
// of their options now (the one set, or the default), keyed by the
// engine's own option names. Safe to call from any goroutine.
type OptionReporter interface {
	OptionValues() map[string]string
}

// ThreadReporter is implemented by engines that know how many threads they
// are searching with (0: unknown). Threads is safe to call from any
// goroutine.
type ThreadReporter interface {
	Threads() int
}

// Iteration is the engine's main line once a depth is done (the last info
// line it sent at that depth).
type Iteration struct {
	Depth    int      `json:"depth"`
	SelDepth int      `json:"seldepth,omitempty"`
	Score    string   `json:"score,omitempty"` // side to move's view
	Bound    string   `json:"bound,omitempty"`
	Nodes    int64    `json:"nodes,omitempty"`
	TimeMs   int64    `json:"time,omitempty"`
	PV       []string `json:"pv,omitempty"` // UCI, first moves only
}
