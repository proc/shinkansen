package engine

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strconv"
	"sync"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
)

// HomemadeFunc picks a move for the position. It is the Go counterpart of
// lichess-bot's homemade.py: write a function, register it, and set
// engine.protocol: homemade with engine.name set to the registered name.
type HomemadeFunc func(ctx context.Context, g *chess.Game, req SearchRequest, opts map[string]any) (*Result, error)

var (
	homemadeMu sync.RWMutex
	homemade   = map[string]HomemadeFunc{}
)

func RegisterHomemade(name string, fn HomemadeFunc) {
	homemadeMu.Lock()
	homemade[name] = fn
	homemadeMu.Unlock()
}

func HomemadeNames() []string {
	homemadeMu.RLock()
	defer homemadeMu.RUnlock()
	var out []string
	for k := range homemade {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type homemadeEngine struct {
	name string
	fn   HomemadeFunc
	opts map[string]any
	mu   sync.Mutex
	info Info
}

func newHomemade(cfg config.EngineConfig) (*homemadeEngine, error) {
	homemadeMu.RLock()
	fn, ok := homemade[cfg.Name]
	homemadeMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("no homemade engine named %q (available: %v)", cfg.Name, HomemadeNames())
	}
	return &homemadeEngine{name: cfg.Name, fn: fn, opts: cfg.HomemadeOptions}, nil
}

func (h *homemadeEngine) Name() string      { return h.name }
func (h *homemadeEngine) Protocol() string  { return "homemade" }
func (h *homemadeEngine) Options() []Option { return nil }
func (h *homemadeEngine) StopPondering()    {}
func (h *homemadeEngine) Quit()             {}

func (h *homemadeEngine) NewGame(variant string) error {
	if variant != "" && variant != "standard" && variant != "fromPosition" {
		return fmt.Errorf("homemade engines only play standard chess, not %s", variant)
	}
	return nil
}

func (h *homemadeEngine) LastInfo() Info {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.info
}

func (h *homemadeEngine) Search(ctx context.Context, req SearchRequest) (*Result, error) {
	g, err := newChessGame(req.InitialFEN)
	if err != nil {
		return nil, err
	}
	for _, m := range req.Moves {
		if err := g.MoveStr(m); err != nil {
			return nil, fmt.Errorf("replaying %s: %w", m, err)
		}
	}
	r, err := h.fn(ctx, g, req, h.opts)
	if err != nil {
		return nil, err
	}
	r.Info.Source = "engine"
	h.mu.Lock()
	h.info = r.Info
	h.mu.Unlock()
	return r, nil
}

func uciOf(g *chess.Game, m *chess.Move) string {
	return chess.UCINotation{}.Encode(g.Position(), m)
}

func candidateMoves(g *chess.Game, req SearchRequest) []*chess.Move {
	moves := g.ValidMoves()
	if len(req.SearchMoves) == 0 {
		return moves
	}
	allowed := map[string]bool{}
	for _, m := range req.SearchMoves {
		allowed[m] = true
	}
	var out []*chess.Move
	for _, m := range moves {
		if allowed[uciOf(g, m)] {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return moves
	}
	return out
}

func init() {
	RegisterHomemade("RandomMove", func(_ context.Context, g *chess.Game, req SearchRequest, _ map[string]any) (*Result, error) {
		ms := candidateMoves(g, req)
		if len(ms) == 0 {
			return nil, fmt.Errorf("no legal moves")
		}
		return &Result{Move: uciOf(g, ms[rand.Intn(len(ms))])}, nil
	})
	RegisterHomemade("Alphabetical", func(_ context.Context, g *chess.Game, req SearchRequest, _ map[string]any) (*Result, error) {
		ms := candidateMoves(g, req)
		if len(ms) == 0 {
			return nil, fmt.Errorf("no legal moves")
		}
		sans := make([]string, len(ms))
		for i, m := range ms {
			sans[i] = chess.AlgebraicNotation{}.Encode(g.Position(), m)
		}
		best := 0
		for i := range sans {
			if sans[i] < sans[best] {
				best = i
			}
		}
		return &Result{Move: uciOf(g, ms[best])}, nil
	})
	RegisterHomemade("FirstMove", func(_ context.Context, g *chess.Game, req SearchRequest, _ map[string]any) (*Result, error) {
		ms := candidateMoves(g, req)
		if len(ms) == 0 {
			return nil, fmt.Errorf("no legal moves")
		}
		us := make([]string, len(ms))
		for i, m := range ms {
			us[i] = uciOf(g, m)
		}
		sort.Strings(us)
		return &Result{Move: us[0]}, nil
	})
	RegisterHomemade("MaterialSearch", materialSearch)
}

// ---- a small alpha-beta material searcher, as a starting point ----

var pieceValue = map[chess.PieceType]int{
	chess.Pawn: 100, chess.Knight: 320, chess.Bishop: 330, chess.Rook: 500, chess.Queen: 900,
}

func evaluate(pos *chess.Position) int {
	score := 0
	for sq, p := range pos.Board().SquareMap() {
		v := pieceValue[p.Type()]
		// Light centralisation bonus so the engine isn't aimless.
		f, r := int(sq.File()), int(sq.Rank())
		if p.Type() == chess.Knight || p.Type() == chess.Pawn || p.Type() == chess.Bishop {
			v += 6 - (absInt(2*f-7)+absInt(2*r-7))/2
		}
		if p.Color() == pos.Turn() {
			score += v
		} else {
			score -= v
		}
	}
	return score
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func negamax(ctx context.Context, pos *chess.Position, depth, alpha, beta int, nodes *int64) int {
	*nodes++
	switch pos.Status() {
	case chess.Checkmate:
		return -100000 - depth
	case chess.Stalemate:
		return 0
	}
	if depth == 0 || ctx.Err() != nil {
		return evaluate(pos)
	}
	moves := pos.ValidMoves()
	sort.SliceStable(moves, func(i, j int) bool {
		return moves[i].HasTag(chess.Capture) && !moves[j].HasTag(chess.Capture)
	})
	for _, m := range moves {
		v := -negamax(ctx, pos.Update(m), depth-1, -beta, -alpha, nodes)
		if v >= beta {
			return beta
		}
		if v > alpha {
			alpha = v
		}
	}
	return alpha
}

func materialSearch(ctx context.Context, g *chess.Game, req SearchRequest, opts map[string]any) (*Result, error) {
	depth := 3
	if v, ok := opts["depth"]; ok {
		if d, err := strconv.Atoi(fmt.Sprint(v)); err == nil && d > 0 {
			depth = d
		}
	}
	ms := candidateMoves(g, req)
	if len(ms) == 0 {
		return nil, fmt.Errorf("no legal moves")
	}
	rand.Shuffle(len(ms), func(i, j int) { ms[i], ms[j] = ms[j], ms[i] })
	var nodes int64
	best, bestScore := ms[0], -1<<30
	pos := g.Position()
	for _, m := range ms {
		v := -negamax(ctx, pos.Update(m), depth-1, -1<<30, -bestScore, &nodes)
		if v > bestScore {
			best, bestScore = m, v
		}
	}
	s := &Score{CP: bestScore}
	if absInt(bestScore) >= 100000 {
		s = &Score{IsMate: true, Mate: 1}
		if bestScore < 0 {
			s.Mate = -1
		}
	}
	return &Result{Move: uciOf(g, best), Info: Info{Depth: depth, Nodes: nodes, Score: s, PV: []string{uciOf(g, best)}}}, nil
}
