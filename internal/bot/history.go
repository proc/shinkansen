package bot

import (
	"sort"
	"strings"
)

// BotGame is a finished game and the bot that played it.
type BotGame struct {
	Bot string `json:"bot"`
	GameRecord
}

// HistoryFilter narrows the games of the history page. Empty fields match all.
type HistoryFilter struct {
	AnalyticsFilter
	Result string // win|loss|draw|aborted
	Query  string // part of the opponent's name, the opening or the game id
}

func (f HistoryFilter) match(r GameRecord) bool {
	if !f.AnalyticsFilter.match(r) || (f.Result != "" && r.Result != f.Result) {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	if q == "" {
		return true
	}
	for _, s := range []string{r.Opponent, r.Opening, r.ID} {
		if strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// HistoryPage is one page of the games of several bots, newest first, with
// counts over every game the filter lets through.
type HistoryPage struct {
	Games     []BotGame `json:"games"`
	Total     int       `json:"total"`
	Offset    int       `json:"offset"`
	Aborted   int       `json:"aborted"`
	Totals    WDL       `json:"totals"`
	Speedlist []string  `json:"speed_list"` // every speed played, filtered or not
}

// History merges the bots' games (bot id → its history, in any order) and
// returns limit of those the filter lets through, from offset on. An offset
// past the end gives the last page.
func History(hist map[string][]GameRecord, f HistoryFilter, offset, limit int) HistoryPage {
	p := HistoryPage{Games: []BotGame{}, Speedlist: []string{}}
	var all []BotGame
	speeds := map[string]bool{}
	for id, h := range hist {
		for _, r := range h {
			if r.Speed != "" && !speeds[r.Speed] {
				speeds[r.Speed] = true
				p.Speedlist = append(p.Speedlist, r.Speed)
			}
			if !f.match(r) {
				continue
			}
			all = append(all, BotGame{id, r})
			p.Totals.add(r)
			if r.Result == "aborted" {
				p.Aborted++
			}
		}
	}
	p.Totals.finish()
	sort.Strings(p.Speedlist)
	// Ties are broken by bot and game, so pages stay the same between requests.
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if !a.EndedAt.Equal(b.EndedAt) {
			return a.EndedAt.After(b.EndedAt)
		}
		if a.Bot != b.Bot {
			return a.Bot < b.Bot
		}
		return a.ID < b.ID
	})
	p.Total = len(all)
	if offset >= len(all) {
		offset = max(0, (len(all)-1)/limit*limit)
	}
	p.Offset = offset
	p.Games = append(p.Games, all[offset:min(offset+limit, len(all))]...)
	return p
}
