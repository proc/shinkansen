package engine

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
)

// xboardEngine speaks the Chess Engine Communication Protocol (v2).
// The position is re-sent from scratch for every search, which keeps the
// engine in sync after takebacks without tracking incremental state.
type xboardEngine struct {
	p        *process
	cfg      config.EngineConfig
	log      Logger
	name     string
	features map[string]string
	opts     []Option

	lines chan string
	moves chan string

	mu      sync.Mutex
	info    Info
	smu     sync.Mutex
	variant string
}

var featureRe = regexp.MustCompile(`(\w+)=("[^"]*"|\S+)`)

func newXBoard(p *process, cfg config.EngineConfig, log Logger) (*xboardEngine, error) {
	e := &xboardEngine{
		p: p, cfg: cfg, log: log,
		features: map[string]string{},
		lines:    make(chan string, 512),
		moves:    make(chan string, 4),
	}
	p.setHandler(e.handle)
	if err := e.handshake(); err != nil {
		p.kill(time.Second)
		return nil, err
	}
	return e, nil
}

func (e *xboardEngine) handle(line string) {
	t := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(t, "move "), t == "resign", strings.HasPrefix(t, "offer draw"),
		strings.HasPrefix(t, "1-0"), strings.HasPrefix(t, "0-1"), strings.HasPrefix(t, "1/2-1/2"):
		e.moves <- t
	case strings.HasPrefix(t, "#"), strings.HasPrefix(t, "telluser"), strings.HasPrefix(t, "tellics"):
		e.log("engine: %s", t)
	default:
		if e.parseThinking(t) {
			return
		}
		select {
		case e.lines <- t:
		default:
		}
	}
}

func (e *xboardEngine) handshake() error {
	_ = e.p.send("xboard")
	_ = e.p.send("protover 2")
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		l, err := waitLine(ctx, e.p.done, e.lines, time.Until(deadline), func(l string) bool {
			return strings.HasPrefix(l, "feature ")
		})
		if err != nil {
			break // engines without protover 2 never send done=1
		}
		for _, m := range featureRe.FindAllStringSubmatch(l, -1) {
			k, v := m[1], strings.Trim(m[2], `"`)
			if k == "option" {
				if o, ok := parseXBoardOption(v); ok {
					e.opts = append(e.opts, o)
				}
			} else {
				e.features[k] = v
			}
			_ = e.p.send("accepted " + k)
		}
		if e.features["done"] == "1" {
			break
		}
	}
	if !e.p.alive() {
		return ErrEngineDied
	}
	e.name = e.features["myname"]
	if e.name == "" {
		e.name = e.cfg.Name
	}
	keys := make([]string, 0, len(e.cfg.XBoardOptions))
	for k := range e.cfg.XBoardOptions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := optionValue(e.cfg.XBoardOptions[k])
		switch k {
		case "memory", "cores":
			_ = e.p.send(k + " " + v)
		case "egtpath":
			_ = e.p.send("egtpath " + v)
		default:
			_ = e.p.send(fmt.Sprintf("option %s=%s", k, v))
		}
	}
	return nil
}

// parseXBoardOption parses e.g. "Hash -spin 64 1 1024" or "Style -combo Solid /// Normal".
func parseXBoardOption(s string) (Option, bool) {
	idx := strings.Index(s, " -")
	if idx < 0 {
		return Option{}, false
	}
	o := Option{Name: s[:idx]}
	rest := strings.Fields(s[idx+2:])
	if len(rest) == 0 {
		return o, false
	}
	o.Type = rest[0]
	args := rest[1:]
	switch o.Type {
	case "spin", "slider":
		o.Type = "spin"
		if len(args) >= 3 {
			o.Default, o.Min, o.Max = args[0], args[1], args[2]
		}
	case "check":
		if len(args) > 0 {
			o.Default = map[string]string{"1": "true", "0": "false"}[args[0]]
		}
	case "combo":
		for _, v := range strings.Split(strings.Join(args, " "), "///") {
			v = strings.TrimSpace(v)
			if strings.HasPrefix(v, "*") {
				v = strings.TrimPrefix(v, "*")
				o.Default = v
			}
			if v != "" {
				o.Vars = append(o.Vars, v)
			}
		}
	case "string", "file", "path":
		o.Type = "string"
		o.Default = strings.Join(args, " ")
	default:
		o.Type = "button"
	}
	return o, true
}

func (e *xboardEngine) parseThinking(l string) bool {
	f := strings.Fields(l)
	if len(f) < 4 {
		return false
	}
	ply, err1 := strconv.Atoi(strings.TrimRight(f[0], ".&"))
	score, err2 := strconv.Atoi(f[1])
	cs, err3 := strconv.ParseInt(f[2], 10, 64)
	nodes, err4 := strconv.ParseInt(f[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return false
	}
	s := &Score{CP: score}
	// Common mate conventions: 100000+N or 32767-N style scores.
	if abs(score) >= 99000 {
		s.IsMate = true
		n := 100000 - abs(score)
		if score < 0 {
			n = -n
		}
		s.Mate = (n + 1) / 2
	}
	pv := f[4:]
	e.mu.Lock()
	e.info = Info{Depth: ply, Score: s, TimeMs: cs * 10, Nodes: nodes, PV: pv, Source: "engine"}
	e.mu.Unlock()
	return true
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (e *xboardEngine) Name() string      { return e.name }
func (e *xboardEngine) Protocol() string  { return "xboard" }
func (e *xboardEngine) Options() []Option { return e.opts }
func (e *xboardEngine) StopPondering()    {}

func (e *xboardEngine) NewGame(variant string) error {
	if variant != "" && variant != "standard" && variant != "fromPosition" {
		want := xboardVariantName(variant)
		if !strings.Contains(","+e.features["variants"]+",", ","+want+",") {
			return fmt.Errorf("engine %s does not support variant %s", e.name, variant)
		}
	}
	e.variant = variant
	return nil
}

func xboardVariantName(v string) string {
	switch v {
	case "chess960":
		return "fischerandom"
	case "threeCheck":
		return "3check"
	case "kingOfTheHill":
		return "kingofthehill"
	case "racingKings":
		return "racingkings"
	case "antichess":
		return "giveaway"
	}
	return strings.ToLower(v)
}

func (e *xboardEngine) LastInfo() Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.info
}

func (e *xboardEngine) Search(ctx context.Context, req SearchRequest) (*Result, error) {
	e.smu.Lock()
	defer e.smu.Unlock()
	if !e.p.alive() {
		return nil, ErrEngineDied
	}
	useSAN := e.features["san"] == "1"
	usermove := e.features["usermove"] == "1"
	var board *chess.Game
	if useSAN {
		g, err := newChessGame(req.InitialFEN)
		if err != nil {
			return nil, fmt.Errorf("engine needs SAN, which needs a standard position: %w", err)
		}
		board = g
	}
	send := func(s string) { _ = e.p.send(s) }

	send("new")
	if e.variant != "" && e.variant != "standard" && e.variant != "fromPosition" {
		send("variant " + xboardVariantName(e.variant))
	}
	send("force")
	send("post")
	send("easy")
	if !isStartpos(req.InitialFEN) {
		if e.features["setboard"] == "0" {
			return nil, errors.New("engine does not support setboard")
		}
		send("setboard " + req.InitialFEN)
	}
	for _, m := range req.Moves {
		mv := m
		if useSAN {
			san, err := uciToSAN(board, m)
			if err != nil {
				return nil, err
			}
			mv = san
			if err := board.MoveStr(m); err != nil {
				return nil, err
			}
		}
		if usermove {
			mv = "usermove " + mv
		}
		send(mv)
	}

	start := req.ClockStart
	if start.IsZero() || time.Since(start) < 0 {
		start = time.Now()
	}
	l := liveLimits(req, time.Since(start).Milliseconds())
	switch {
	case l.Nodes > 0:
		// XBoard has no node limit of its own. "nps N" makes the engine
		// count its time in nodes, N to the second, so one second a move is
		// N nodes a move. The clock means nothing to it then, so none is
		// sent. ("new" above put the engine back on real time.)
		send(fmt.Sprintf("nps %d", l.Nodes))
		send("st 1")
	case l.MoveTime > 0:
		send(fmt.Sprintf("st %d", max64(l.MoveTime/1000, 1)))
	case l.WTime > 0 || l.BTime > 0:
		base := l.InitialMs / 1000
		inc := l.IncrementMs / 1000
		send(fmt.Sprintf("level 0 %d:%02d %d", base/60, base%60, inc))
		mine, theirs := l.WTime, l.BTime
		if !req.WhiteToMove {
			mine, theirs = theirs, mine
		}
		send(fmt.Sprintf("time %d", max64(mine/10, 1)))
		send(fmt.Sprintf("otim %d", max64(theirs/10, 1)))
	}
	if l.Depth > 0 {
		send(fmt.Sprintf("sd %d", l.Depth))
	}
	e.mu.Lock()
	e.info = Info{}
	e.mu.Unlock()
	// Anything left from the last search (a result claim after its move)
	// would be taken for this one's answer, and every later answer would be
	// one search late.
	for drained := false; !drained; {
		select {
		case <-e.moves:
		default:
			drained = true
		}
	}
	send("go")

	var line string
	select {
	case line = <-e.moves:
	case <-e.p.done:
		return nil, ErrEngineDied
	case <-ctx.Done():
		send("?") // move now
		select {
		case line = <-e.moves:
		case <-time.After(10 * time.Second):
			return nil, errors.New("engine ignored move-now")
		}
	}
	send("force")
	res := &Result{Info: e.LastInfo()}
	res.Info.Source = "engine"
	switch {
	case line == "resign", strings.HasPrefix(line, "1-0") && !req.WhiteToMove, strings.HasPrefix(line, "0-1") && req.WhiteToMove:
		res.Resign = true
		return res, nil
	case strings.HasPrefix(line, "offer draw"):
		res.DrawOffer = true
		// The move usually follows the draw offer.
		select {
		case line = <-e.moves:
		case <-time.After(30 * time.Second):
			return nil, errors.New("engine offered draw but sent no move")
		}
	}
	if !strings.HasPrefix(line, "move ") {
		return nil, fmt.Errorf("unexpected engine output %q", line)
	}
	mv := strings.TrimSpace(strings.TrimPrefix(line, "move "))
	if useSAN {
		u, err := sanToUCI(board, mv)
		if err != nil {
			return nil, err
		}
		mv = u
	}
	res.Move = mv
	return res, nil
}

func (e *xboardEngine) Quit() {
	_ = e.p.send("quit")
	e.p.kill(3 * time.Second)
}

// ---- small notnil/chess helpers shared with homemade engines ----

func newChessGame(fen string) (*chess.Game, error) {
	opts := []func(*chess.Game){chess.UseNotation(chess.UCINotation{})}
	if !isStartpos(fen) {
		f, err := chess.FEN(fen)
		if err != nil {
			return nil, err
		}
		opts = append(opts, f)
	}
	return chess.NewGame(opts...), nil
}

func uciToSAN(g *chess.Game, uci string) (string, error) {
	m, err := chess.UCINotation{}.Decode(g.Position(), uci)
	if err != nil {
		return "", err
	}
	return chess.AlgebraicNotation{}.Encode(g.Position(), m), nil
}

func sanToUCI(g *chess.Game, san string) (string, error) {
	m, err := chess.AlgebraicNotation{}.Decode(g.Position(), san)
	if err != nil {
		// Some engines answer with coordinates even in SAN mode.
		if _, err2 := (chess.UCINotation{}).Decode(g.Position(), san); err2 == nil {
			return san, nil
		}
		return "", err
	}
	return chess.UCINotation{}.Encode(g.Position(), m), nil
}
