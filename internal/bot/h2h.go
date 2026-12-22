package bot

import (
	"context"
	"slices"
	"strings"
	"sync"

	"shinkansen/internal/lichess"
)

// h2hGames is how many past games the panel shows, as on lichess.
const h2hGames = 20

// HeadToHead is our record against a game's opponent before that game.
type HeadToHead struct {
	Games []H2HGame `json:"games"` // oldest first
	// Score is the lifetime score; Match, that of the current run of games.
	// Either is nil when lichess did not give it.
	Score *H2HScore `json:"score,omitempty"`
	Match *H2HScore `json:"match,omitempty"`
}

type H2HGame struct {
	ID     string `json:"id"`
	Result string `json:"result"` // win|loss|draw, ours
}

type H2HScore struct {
	Us   float64 `json:"us"`
	Them float64 `json:"them"`
}

// h2hMu keeps the lookups of all bots one at a time: many games can start
// together, and lichess limits requests by address.
var h2hMu sync.Mutex

// loadH2H looks up the history with the opponent and adds it to the view.
// What cannot be had is left out; the games then come from our own records.
func (g *gameRunner) loadH2H(ctx context.Context, client *lichess.Client, me string, opp lichess.Player) {
	h2hMu.Lock()
	defer h2hMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	h := &HeadToHead{}
	if t, err := client.Crosstable(lichess.Background(ctx), me, opp.ID); err != nil {
		g.logf("debug", "score against %s: %v", opp.PlainName(), err)
	} else {
		h.Score = h2hScore(&t.Score, me, opp.ID)
		h.Match = h2hScore(t.Matchup, me, opp.ID)
	}
	past, err := client.GamesBetween(ctx, me, opp.ID, h2hGames)
	if err != nil {
		g.logf("debug", "past games against %s: %v", opp.PlainName(), err)
		h.Games = g.recordedH2H(opp)
	} else {
		h.Games = h2hResults(past, me, g.id)
	}
	if ctx.Err() != nil || len(h.Games) == 0 && h.Score == nil {
		return
	}
	g.updateView(func(v *GameView) { v.H2H = h })
}

// h2hScore is nil without any games.
func h2hScore(s *lichess.Score, me, opp string) *H2HScore {
	if s == nil || s.NbGames == 0 {
		return nil
	}
	return &H2HScore{Us: s.Users[strings.ToLower(me)], Them: s.Users[strings.ToLower(opp)]}
}

// h2hResults turns lichess's list (newest first) into our results, oldest
// first, leaving out games that were never played and the current one.
func h2hResults(past []lichess.PastGame, me, current string) []H2HGame {
	out := []H2HGame{}
	for _, p := range past {
		switch p.Status {
		case "created", "started", "aborted", "noStart", "unknownFinish":
			continue
		}
		if p.ID == current {
			continue
		}
		ours := "black"
		if strings.EqualFold(p.Players.White.User.ID, me) {
			ours = "white"
		}
		r := "draw"
		if p.Winner == ours {
			r = "win"
		} else if p.Winner != "" {
			r = "loss"
		}
		out = append(out, H2HGame{ID: p.ID, Result: r})
	}
	slices.Reverse(out)
	return out
}

// recordedH2H is the same from the games we have on record.
func (g *gameRunner) recordedH2H(opp lichess.Player) []H2HGame {
	g.b.mu.Lock()
	recent := slices.Clone(g.b.recent) // newest first
	g.b.mu.Unlock()
	out := []H2HGame{}
	for _, r := range recent {
		if r.ID == g.id || r.Result == "aborted" || !strings.EqualFold(r.Opponent, opp.DisplayName()) && !strings.EqualFold(r.Opponent, opp.PlainName()) {
			continue
		}
		if out = append(out, H2HGame{ID: r.ID, Result: r.Result}); len(out) == h2hGames {
			break
		}
	}
	slices.Reverse(out)
	return out
}
