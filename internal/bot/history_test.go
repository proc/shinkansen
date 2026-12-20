package bot

import (
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	game := func(id, opp, result, speed string, hours int) GameRecord {
		return GameRecord{ID: id, Opponent: opp, Result: result, Speed: speed, Color: "white", EndedAt: t0.Add(time.Duration(hours) * time.Hour)}
	}
	hist := map[string][]GameRecord{
		"a": {game("a3", "BOT Zed", "win", "blitz", 5), game("a1", "Yan", "loss", "bullet", 1)},
		"b": {game("b4", "BOT zedd", "draw", "blitz", 7), game("b2", "Xi", "aborted", "rapid", 3)},
		"c": nil,
	}
	for _, c := range []struct {
		name          string
		f             HistoryFilter
		offset, limit int
		ids           string
		total, at     int
	}{
		{"all, merged by time", HistoryFilter{}, 0, 10, "b4 a3 b2 a1 ", 4, 0},
		{"second page", HistoryFilter{}, 2, 2, "b2 a1 ", 4, 2},
		{"past the end", HistoryFilter{}, 50, 3, "a1 ", 4, 3},
		{"result", HistoryFilter{Result: "loss"}, 0, 10, "a1 ", 1, 0},
		{"query ignores case", HistoryFilter{Query: " ZED"}, 0, 10, "b4 a3 ", 2, 0},
		{"speed", HistoryFilter{AnalyticsFilter: AnalyticsFilter{Speed: "rapid"}}, 0, 10, "b2 ", 1, 0},
		{"none", HistoryFilter{Query: "nobody"}, 20, 10, "", 0, 0},
	} {
		p := History(hist, c.f, c.offset, c.limit)
		ids := ""
		for _, g := range p.Games {
			if g.Bot != g.ID[:1] {
				t.Errorf("%s: game %s given to bot %s", c.name, g.ID, g.Bot)
			}
			ids += g.ID + " "
		}
		if ids != c.ids || p.Total != c.total || p.Offset != c.at {
			t.Errorf("%s: got %q total %d offset %d, want %q %d %d", c.name, ids, p.Total, p.Offset, c.ids, c.total, c.at)
		}
		if len(p.Speedlist) != 3 {
			t.Errorf("%s: speeds %v, want all three", c.name, p.Speedlist)
		}
	}
	p := History(hist, HistoryFilter{}, 0, 1)
	if p.Totals.Win != 1 || p.Totals.Draw != 1 || p.Totals.Loss != 1 || p.Aborted != 1 {
		t.Errorf("counts cover the page only: %+v, %d aborted", p.Totals, p.Aborted)
	}
}
