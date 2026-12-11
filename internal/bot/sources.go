package bot

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"sort"
	"strings"

	"github.com/notnil/chess"

	"shinkansen/internal/book"
	"shinkansen/internal/config"
	"shinkansen/internal/engine"
)

func (g *gameRunner) bookMove(cfg *config.Config, moveNumber int) *engine.Result {
	pc := cfg.Engine.Polyglot
	if !pc.Enabled || g.board == nil || (pc.MaxDepth > 0 && moveNumber > pc.MaxDepth) {
		return nil
	}
	variant := g.full.Variant.Key
	if variant == "fromPosition" {
		variant = "standard"
	}
	books := pc.Book[variant]
	if len(books) == 0 {
		return nil
	}
	mv, err := book.Pick(books, g.board.Position(), pc.MinWeight, pc.Selection)
	if err != nil {
		if !errors.Is(err, book.ErrNoMove) {
			g.logf("warn", "book: %v", err)
		}
		return nil
	}
	return &engine.Result{Move: mv, Info: engine.Info{Source: "book"}}
}

// onlineMove tries the online sources in lichess-bot's order.
func (g *gameRunner) onlineMove(ctx context.Context, cfg *config.Config, req *engine.SearchRequest, moveNumber int) *engine.Result {
	om := cfg.Engine.OnlineMoves
	if g.board == nil {
		return nil
	}
	timeLeft := g.myTime() / 1000
	if g.isCorrespondence() {
		timeLeft = 1 << 30
	}
	fen := g.board.Position().String()

	// Endgame tablebase.
	if eg := om.OnlineEGTB; eg.Enabled && timeLeft >= int64(eg.MinTime) && pieceCount(g.board.Position()) <= eg.MaxPieces {
		mv, wdl, suggestions, err := g.egtbMove(ctx, cfg, fen)
		if err != nil {
			g.logf("debug", "egtb: %v", err)
		} else {
			g.lastEGTBWDL = &wdl
			if eg.MoveQuality == "suggest" && len(suggestions) > 1 {
				req.SearchMoves = suggestions
				return nil // let the engine choose among equally good moves
			}
			if mv != "" {
				return &engine.Result{Move: mv, Info: engine.Info{Source: "egtb", Score: wdlScore(wdl)}}
			}
		}
	}

	if om.MaxDepth > 0 && moveNumber > om.MaxDepth {
		return nil
	}
	if om.MaxOutOfBookMoves > 0 && g.outOfBook >= om.MaxOutOfBookMoves {
		return nil
	}
	tried := false
	type src struct {
		enabled bool
		minTime int
		fn      func() (string, *engine.Score, error)
		name    string
	}
	sources := []src{
		{om.ChessDB.Enabled, om.ChessDB.MinTime, func() (string, *engine.Score, error) { return g.chessDBMove(ctx, cfg, fen) }, "chessdb"},
		{om.LichessCloudAnalysis.Enabled, om.LichessCloudAnalysis.MinTime, func() (string, *engine.Score, error) { return g.cloudMove(ctx, cfg, fen) }, "cloud"},
		{om.LichessOpeningExplorer.Enabled, om.LichessOpeningExplorer.MinTime, func() (string, *engine.Score, error) { return g.explorerMove(ctx, cfg, fen) }, "explorer"},
	}
	for _, s := range sources {
		if !s.enabled || timeLeft < int64(s.minTime) {
			continue
		}
		tried = true
		mv, score, err := s.fn()
		if err != nil || mv == "" {
			if err != nil {
				g.logf("debug", "%s: %v", s.name, err)
			}
			continue
		}
		g.outOfBook = 0
		return &engine.Result{Move: mv, Info: engine.Info{Source: s.name, Score: score}}
	}
	if tried {
		g.outOfBook++
	}
	return nil
}

func wdlScore(wdl int) *engine.Score {
	switch {
	case wdl >= 2:
		return &engine.Score{CP: 10000}
	case wdl <= -2:
		return &engine.Score{CP: -10000}
	}
	return &engine.Score{CP: 0}
}

// egtbMove returns the best move, our WDL (-2..2) and, for "suggest", the
// set of moves sharing the best outcome.
func (g *gameRunner) egtbMove(ctx context.Context, cfg *config.Config, fen string) (string, int, []string, error) {
	eg := cfg.Engine.OnlineMoves.OnlineEGTB
	retries := cfg.Engine.OnlineMoves.MaxRetries
	if eg.Source == "chessdb" {
		var r struct {
			Status string `json:"status"`
			Moves  []struct {
				UCI   string `json:"uci"`
				Score int    `json:"score"`
			} `json:"moves"`
		}
		u := "https://www.chessdb.cn/cdb.php?action=queryall&json=1&board=" + url.QueryEscape(fen)
		if err := g.b.client.GetJSON(ctx, u, retries, &r); err != nil {
			return "", 0, nil, err
		}
		if r.Status != "ok" || len(r.Moves) == 0 {
			return "", 0, nil, fmt.Errorf("chessdb egtb: %s", r.Status)
		}
		toWDL := func(s int) int {
			switch {
			case s > 20000:
				return 2
			case s < -20000:
				return -2
			case s == 0:
				return 0
			}
			return 99 // not a tablebase score
		}
		best := toWDL(r.Moves[0].Score)
		if best == 99 {
			return "", 0, nil, errors.New("position not in chessdb tablebase")
		}
		var sugg []string
		for _, m := range r.Moves {
			if toWDL(m.Score) == best {
				sugg = append(sugg, m.UCI)
			}
		}
		return r.Moves[0].UCI, best, sugg, nil
	}

	var r struct {
		Category string `json:"category"`
		Moves    []struct {
			UCI      string `json:"uci"`
			Category string `json:"category"`
		} `json:"moves"`
	}
	variant := "standard"
	switch g.full.Variant.Key {
	case "atomic", "antichess":
		variant = g.full.Variant.Key
	}
	u := fmt.Sprintf("https://tablebase.lichess.ovh/%s?fen=%s", variant, url.QueryEscape(fen))
	if err := g.b.client.GetJSON(ctx, u, retries, &r); err != nil {
		return "", 0, nil, err
	}
	wdlOf := map[string]int{"win": 2, "cursed-win": 1, "draw": 0, "blessed-loss": -1, "loss": -2}
	wdl, ok := wdlOf[r.Category]
	if !ok || len(r.Moves) == 0 {
		return "", 0, nil, fmt.Errorf("tablebase: category %q", r.Category)
	}
	// Move categories are from the opponent's point of view.
	best := -wdlOf[r.Moves[0].Category]
	var sugg []string
	for _, m := range r.Moves {
		if -wdlOf[m.Category] == best {
			sugg = append(sugg, m.UCI)
		}
	}
	return r.Moves[0].UCI, wdl, sugg, nil
}

func (g *gameRunner) chessDBMove(ctx context.Context, cfg *config.Config, fen string) (string, *engine.Score, error) {
	c := cfg.Engine.OnlineMoves.ChessDB
	retries := cfg.Engine.OnlineMoves.MaxRetries
	switch c.MoveQuality {
	case "best":
		var r struct {
			Status string   `json:"status"`
			Score  int      `json:"score"`
			Depth  int      `json:"depth"`
			PV     []string `json:"pv"`
		}
		u := "https://www.chessdb.cn/cdb.php?action=querypv&json=1&board=" + url.QueryEscape(fen)
		if err := g.b.client.GetJSON(ctx, u, retries, &r); err != nil {
			return "", nil, err
		}
		if r.Status != "ok" || len(r.PV) == 0 || r.Depth < c.MinDepth {
			return "", nil, nil
		}
		return r.PV[0], &engine.Score{CP: r.Score}, nil
	default: // good | all
		var r struct {
			Status string `json:"status"`
			Moves  []struct {
				UCI   string `json:"uci"`
				Score int    `json:"score"`
				Rank  int    `json:"rank"`
			} `json:"moves"`
		}
		u := "https://www.chessdb.cn/cdb.php?action=queryall&json=1&board=" + url.QueryEscape(fen)
		if err := g.b.client.GetJSON(ctx, u, retries, &r); err != nil {
			return "", nil, err
		}
		if r.Status != "ok" {
			return "", nil, nil
		}
		var cands []int
		for i, m := range r.Moves {
			if c.MoveQuality == "all" || m.Rank >= 1 {
				cands = append(cands, i)
			}
		}
		if len(cands) == 0 {
			return "", nil, nil
		}
		m := r.Moves[cands[rand.Intn(len(cands))]]
		return m.UCI, &engine.Score{CP: m.Score}, nil
	}
}

func (g *gameRunner) cloudMove(ctx context.Context, cfg *config.Config, fen string) (string, *engine.Score, error) {
	c := cfg.Engine.OnlineMoves.LichessCloudAnalysis
	multi := 1
	if c.MoveQuality == "good" {
		multi = 5
	}
	var r struct {
		Depth  int `json:"depth"`
		Knodes int `json:"knodes"`
		PVs    []struct {
			Moves string `json:"moves"`
			CP    *int   `json:"cp"`
			Mate  *int   `json:"mate"`
		} `json:"pvs"`
	}
	u := fmt.Sprintf("%sapi/cloud-eval?fen=%s&multiPv=%d", g.b.client.BaseURL(), url.QueryEscape(fen), multi)
	if v := g.full.Variant.Key; v != "standard" && v != "fromPosition" {
		u += "&variant=" + v
	}
	if err := g.b.client.GetJSON(ctx, u, cfg.Engine.OnlineMoves.MaxRetries, &r); err != nil {
		return "", nil, err
	}
	if len(r.PVs) == 0 || r.Depth < c.MinDepth || r.Knodes < c.MinKnodes {
		return "", nil, nil
	}
	// Cloud scores are from white's point of view.
	sign := 1
	if !g.whiteToMove() {
		sign = -1
	}
	scoreOf := func(i int) engine.Score {
		p := r.PVs[i]
		if p.Mate != nil {
			return engine.Score{IsMate: true, Mate: *p.Mate * sign}
		}
		if p.CP != nil {
			return engine.Score{CP: *p.CP * sign}
		}
		return engine.Score{}
	}
	pick := 0
	if c.MoveQuality == "good" {
		best := scoreOf(0).Value()
		var cands []int
		for i := range r.PVs {
			if best-scoreOf(i).Value() <= c.MaxScoreDifference {
				cands = append(cands, i)
			}
		}
		pick = cands[rand.Intn(len(cands))]
	}
	mv := strings.Fields(r.PVs[pick].Moves)
	if len(mv) == 0 {
		return "", nil, nil
	}
	s := scoreOf(pick)
	return fixCastlingForBoard(g.board, mv[0]), &s, nil
}

// fixCastlingForBoard maps king-takes-rook castling (used by some online
// sources) to the e1g1 form for standard games.
func fixCastlingForBoard(b *chess.Game, m string) string {
	if b == nil {
		return m
	}
	if mv := legalUCI(b.Position(), m); mv != nil && (chess.UCINotation{}).Encode(b.Position(), mv) == m {
		return m
	}
	return fixCastling(m)
}

func (g *gameRunner) explorerMove(ctx context.Context, cfg *config.Config, fen string) (string, *engine.Score, error) {
	c := cfg.Engine.OnlineMoves.LichessOpeningExplorer
	var r struct {
		Moves []struct {
			UCI   string `json:"uci"`
			White int    `json:"white"`
			Draws int    `json:"draws"`
			Black int    `json:"black"`
		} `json:"moves"`
	}
	q := url.Values{"fen": {fen}, "moves": {"20"}}
	source := c.Source
	if source == "" {
		source = "masters"
	}
	if v := g.full.Variant.Key; v != "standard" && v != "fromPosition" {
		q.Set("variant", v)
		if source == "masters" {
			source = "lichess"
		}
	}
	switch source {
	case "player":
		if c.PlayerName == "" {
			return "", nil, errors.New("explorer source=player needs player_name")
		}
		q.Set("player", c.PlayerName)
		q.Set("color", map[bool]string{true: "white", false: "black"}[g.whiteToMove()])
		q.Set("recentGames", "0")
	case "lichess":
		q.Set("speeds", g.full.Speed)
	}
	u := "https://explorer.lichess.ovh/" + source + "?" + q.Encode()
	if err := g.b.client.GetJSON(ctx, u, cfg.Engine.OnlineMoves.MaxRetries, &r); err != nil {
		return "", nil, err
	}
	type cand struct {
		uci     string
		games   int
		winrate float64
	}
	var cands []cand
	for _, m := range r.Moves {
		games := m.White + m.Draws + m.Black
		if games < c.MinGames || games == 0 {
			continue
		}
		wins := m.White
		if !g.whiteToMove() {
			wins = m.Black
		}
		cands = append(cands, cand{m.UCI, games, (float64(wins) + 0.5*float64(m.Draws)) / float64(games)})
	}
	if len(cands) == 0 {
		return "", nil, nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if c.Sort == "games_played" {
			return cands[i].games > cands[j].games
		}
		return cands[i].winrate > cands[j].winrate
	})
	return fixCastlingForBoard(g.board, cands[0].uci), nil, nil
}
