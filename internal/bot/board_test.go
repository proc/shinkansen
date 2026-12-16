package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/lichess"
)

// A 243-ply 30+2 game (lichess JILr1oed) that flagged while the board was
// replayed in full on every update.
const longGame = "d2d4 g8f6 c2c4 e7e6 g1f3 d7d5 g2g3 d5c4 f1g2 f8e7 d1a4 c7c6 a4c4 b7b5 c4c2 c8b7 e1g1 b8d7 b1c3 e8g8 f1d1 d8b6 f3e5 d7e5 d4e5 f6d5 c3e4 d5b4 c2b3 c6c5 d1d7 b7d5 b3e3 b4c6 e3f4 c6d4 f4g4 d4f5 d7d5 e6d5 g4f5 d5e4 g2e4 g7g6 f5d7 b6d8 d7d8 a8d8 c1h6 c5c4 g1f1 e7c5 e4c6 c5d4 h6f8 d8f8 a1b1 d4e5 c6b5 f8c8 b5a4 h7h5 e2e3 c8b8 b2b3 c4b3 a4b3 e5c7 h2h3 b8d8 b1c1 c7b6 f1e2 g8f8 g3g4 h5g4 h3g4 d8e8 e2f3 e8e7 c1h1 f8g7 h1d1 g7f8 d1h1 f8g8 f3f4 b6c7 f4f3 c7b6 h1d1 g8g7 d1d5 g7f8 a2a4 e7b7 b3a2 f8e7 d5e5 e7f8 a4a5 b6d8 a5a6 b7b2 a2c4 b2c2 c4d3 c2c6 d3b5 d8c7 e5d5 c6f6 f3e2 f6d6 d5c5 c7b6 c5c8 d6d8 c8c6 f8e7 e2f3 d8d6 c6c8 d6d8 c8c4 d8d6 f3g2 b6a5 c4c1 e7f8 c1c8 d6d8 c8c6 f8g7 g2f3 d8d5 b5c4 d5d7 c6c5 a5b6 c5e5 d7c7 c4d3 c7c3 f3e2 g7f8 d3b5 f8g7 e5e8 c3c2 e2f3 g7f6 e8f8 c2c5 b5d3 b6c7 f3g2 c5g5 d3e2 g5c5 f8a8 c7b6 a8b8 c5c2 g2f3 f6g5 b8f8 c2c7 f8d8 c7c3 d8d6 b6c7 d6d5 g5f6 g4g5 f6e7 d5d4 c3c5 f3g4 c5c2 e2b5 c2c5 d4b4 c7b6 f2f4 c5c3 b4e4 e7f8 e4e8 f8g7 e3e4 c3c5 b5d3 c5c3 d3f1 c3c1 f1d3 c1c3 d3e2 c3c2 e2f3 c2c1 g4g3 b6e3 f3e2 c1c3 g3g4 c3c2 g4f3 c2c3 f3g4 c3c2 g4f3 c2c3 e2b5 e3b6 f3g4 c3c5 b5f1 c5c1 f1g2 c1c2 g2f3 c2c1 g4g3 b6e3 e8e7 c1g1 f3g2 g7f8 e7b7 g1a1 g3f3 e3d4 f4f5 g6f5 e4f5 a1a6 f3g4 a6d6 g2e4 f8e8 g4h5"

func TestRebuildBoardIncremental(t *testing.T) {
	all := strings.Fields(longGame)
	g := &gameRunner{full: &lichess.GameFull{}}
	var worst time.Duration
	for n := 1; n <= len(all); n++ {
		g.state.Moves = strings.Join(all[:n], " ")
		start := time.Now()
		g.rebuildBoard()
		worst = max(worst, time.Since(start))
		if g.board == nil || len(g.board.Moves()) != n {
			t.Fatalf("ply %d: board not updated", n)
		}
	}
	// A full replay of this game takes 0.4-0.85 s; one new move, a few ms.
	if worst > 100*time.Millisecond {
		t.Errorf("slowest update took %v", worst)
	}

	full := &gameRunner{full: &lichess.GameFull{}, state: g.state}
	full.rebuildBoard()
	if got, want := g.board.Position().String(), full.board.Position().String(); got != want {
		t.Fatalf("incremental %s, full replay %s", got, want)
	}

	// A takeback shortens the list: the board is replayed from the start.
	g.state.Moves = strings.Join(all[:len(all)-2], " ")
	g.rebuildBoard()
	if g.board == nil || len(g.board.Moves()) != len(all)-2 {
		t.Fatal("takeback not followed")
	}
	// The same position with a different last move also starts over.
	g.state.Moves = strings.Join(append(all[:4:4], "a2a3"), " ")
	g.rebuildBoard()
	if g.board == nil || len(g.board.Moves()) != 5 || g.boardMoves[4] != "a2a3" {
		t.Fatal("diverging move list not replayed")
	}
}

// Engine info can belong to another position than the board: its moves must
// fall back to UCI, never panic (that crashed the bot mid-game).
func TestSanLineIllegalMoves(t *testing.T) {
	pos := chess.StartingPosition()
	got := sanLine(pos, []string{"e2e4", "e3e5", "d7d5"})
	if got[0] != "e4" || got[1] != "e3e5" || got[2] != "d7d5" {
		t.Fatalf("got %v", got)
	}
	if got := sanLine(pos, []string{"e7e5"}); got[0] != "e7e5" {
		t.Fatalf("wrong side to move: %v", got)
	}
	// Castling written king-takes-rook is still recognised.
	g := chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	for _, m := range strings.Fields("e2e4 e7e5 g1f3 b8c6 f1c4 g8f6") {
		if err := g.MoveStr(m); err != nil {
			t.Fatal(err)
		}
	}
	if got := sanLine(g.Position(), []string{"e1h1"}); got[0] != "O-O" {
		t.Fatalf("castling: %v", got)
	}
}

func TestCapturedPieces(t *testing.T) {
	for _, c := range []struct{ name, fen, moves, white, black string }{
		{"none", "", "e2e4 e7e5", "", ""},
		{"trades", "", "e2e4 d7d5 e4d5 d8d5 b1c3 d5g2 f1g2", "qp", "pp"},
		{"en passant", "", "e2e4 a7a6 e4e5 d7d5 e5d6", "p", ""},
		{"castling king takes rook", "", "g1f3 g8f6 g2g3 g7g6 f1g2 f8g7 e1h1", "", ""},
		{"capture with promotion", "1n2k3/P7/8/8/8/8/8/4K3 w - - 0 1", "a7b8q", "n", ""},
		{"captured promoted queen", "r3k3/1P6/8/8/8/8/8/4K3 w - - 0 1", "b7b8q a8b8", "", "q"},
	} {
		g := &gameRunner{full: &lichess.GameFull{InitialFEN: c.fen}}
		g.state.Moves = c.moves
		g.rebuildBoard()
		if g.board == nil {
			t.Fatalf("%s: moves not played", c.name)
		}
		if w, b := capturedPieces(g.board); w != c.white || b != c.black {
			t.Errorf("%s: white took %q, black %q; want %q, %q", c.name, w, b, c.white, c.black)
		}
	}
}
