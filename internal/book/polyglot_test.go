package book

import (
	"testing"

	"github.com/notnil/chess"
)

// Reference values from the Polyglot specification / python-chess.
func TestHash(t *testing.T) {
	g := chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	if h := Hash(g.Position()); h != 0x463b96181691fc9c {
		t.Fatalf("start: got %x", h)
	}
	for _, m := range []string{"e2e4", "d7d5", "e4e5", "f7f5"} {
		if err := g.MoveStr(m); err != nil {
			t.Fatal(err)
		}
	}
	if h := Hash(g.Position()); h != 0x22a48b5a8e47ff78 {
		t.Fatalf("after e4 d5 e5 f5: got %x", h)
	}
	g2 := chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	_ = g2.MoveStr("e2e4")
	if h := Hash(g2.Position()); h != 0x823c9b50fd114196 {
		t.Fatalf("after e4: got %x", h)
	}
}
