package bot

import (
	"sync"
	"sync/atomic"

	"github.com/notnil/chess"
	"github.com/notnil/chess/opening"
)

// The ECO opening names (from notnil/chess). Building the table takes about
// 0.3 s, so it is loaded in the background on first use rather than on a
// game's clock; until it is ready lookups find nothing and the name fills
// in on a later move.
var (
	ecoBook atomic.Pointer[opening.BookECO]
	ecoOnce sync.Once
)

// openingOf names the opening a game's moves are in, as "B90 Sicilian
// Defense: Najdorf Variation", or "" when none is known (yet). The name is
// the deepest named line the moves follow, so it stays put once the game
// leaves the table.
func openingOf(moves []*chess.Move) string {
	ecoOnce.Do(func() { go func() { ecoBook.Store(opening.NewBookECO()) }() })
	b := ecoBook.Load()
	if b == nil || len(moves) == 0 {
		return ""
	}
	o := b.Find(moves)
	if o == nil {
		return ""
	}
	return o.Code() + " " + o.Title()
}
