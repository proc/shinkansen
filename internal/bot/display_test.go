package bot

import (
	"strings"
	"testing"

	"shinkansen/internal/lichess"
)

func TestDisplayPosition(t *testing.T) {
	for _, c := range []struct{ name, variant, fen, moves, want, white, black string }{
		{"960 start", "chess960", "bqnbnrkr/pppppppp/8/8/8/8/PPPPPPPP/BQNBNRKR w HFhf - 0 1", "",
			"bqnbnrkr/pppppppp/8/8/8/8/PPPPPPPP/BQNBNRKR w", "", ""},
		{"king and rook trade squares", "chess960", "4k3/8/8/8/8/8/8/5KR1 w G - 0 1", "f1g1", "4k3/8/8/8/8/8/8/5RK1 b", "", ""},
		{"king stays, rook jumps", "chess960", "6kr/8/8/8/8/8/8/4K3 b h - 0 1", "g8h8", "5rk1/8/8/8/8/8/8/4K3 w", "", ""},
		{"queenside, king moves right", "chess960", "4k3/8/8/8/8/8/8/RK6 w A - 0 1", "b1a1", "4k3/8/8/8/8/8/8/2KR4 b", "", ""},
		{"king takes enemy rook", "chess960", "4k3/8/8/8/8/8/8/4Kr2 w - - 0 1", "e1f1", "4k3/8/8/8/8/8/8/5K2 b", "r", ""},
		{"en passant and promotion", "chess960", "1n2k3/P7/8/8/3p4/8/4P3/4K3 w - - 0 1", "e2e4 d4e3 a7b8q", "1Q2k3/8/8/8/8/4p3/8/4K3 b", "n", "p"},
		{"usual castling", "kingOfTheHill", "startpos", "g1f3 g8f6 g2g3 g7g6 f1g2 f8g7 e1g1",
			"rnbqk2r/ppppppbp/5np1/8/8/5NP1/PPPPPPBP/RNBQ1RK1 b", "", ""},
	} {
		fen, w, b, ok := displayPosition(c.variant, c.fen, strings.Fields(c.moves))
		if !ok || fen != c.want+" - - 0 1" || w != c.white || b != c.black {
			t.Errorf("%s: %v %q took %q/%q; want %q, %q/%q", c.name, ok, fen, w, b, c.want, c.white, c.black)
		}
	}
	if _, _, _, ok := displayPosition("atomic", "startpos", nil); ok {
		t.Error("atomic shown as ordinary chess")
	}
	if _, _, _, ok := displayPosition("chess960", "startpos", []string{"e4e5"}); ok {
		t.Error("move from an empty square accepted")
	}
}

// Over a long game it agrees with the move generator at every ply.
func TestDisplayPositionMatchesBoard(t *testing.T) {
	all := strings.Fields(longGame)
	g := &gameRunner{full: &lichess.GameFull{}}
	for n := 1; n <= len(all); n++ {
		g.state.Moves = strings.Join(all[:n], " ")
		g.rebuildBoard()
		want := strings.Join(strings.Fields(g.board.Position().String())[:2], " ")
		ww, wb := capturedPieces(g.board)
		fen, w, b, ok := displayPosition("chess960", "startpos", all[:n])
		if !ok || fen != want+" - - 0 1" || w != ww || b != wb {
			t.Fatalf("ply %d: %q %q/%q; want %q %q/%q", n, fen, w, b, want, ww, wb)
		}
	}
}
