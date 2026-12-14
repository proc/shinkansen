package bot

import (
	"testing"
	"time"

	"github.com/notnil/chess"
)

func TestOpeningOf(t *testing.T) {
	g := chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	for _, m := range []string{"e2e4", "c7c5", "g1f3", "d7d6", "d2d4", "c5d4", "f3d4", "g8f6", "b1c3", "a7a6"} {
		if err := g.MoveStr(m); err != nil {
			t.Fatal(err)
		}
	}
	// The table loads in the background: nothing until it is ready.
	deadline := time.Now().Add(10 * time.Second)
	name := openingOf(g.Moves())
	for name == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		name = openingOf(g.Moves())
	}
	if name != "B90 Sicilian Defense: Najdorf Variation" {
		t.Fatalf("opening = %q", name)
	}
	// Leaving the table keeps the last named line.
	for _, m := range []string{"a2a3", "h7h6", "a3a4"} {
		g.MoveStr(m)
	}
	if got := openingOf(g.Moves()); got != name {
		t.Fatalf("after leaving the table: %q", got)
	}
	if got := openingOf(nil); got != "" {
		t.Fatalf("no moves: %q", got)
	}
}
