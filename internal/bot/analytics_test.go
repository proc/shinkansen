package bot

import (
	"testing"
	"time"
)

func TestAnalyze(t *testing.T) {
	t0 := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	d := func(n int) *int { return &n }
	g := func(i int, opp string, rating int, color, result, speed, opening string, diff *int) GameRecord {
		return GameRecord{
			ID: "g" + string(rune('a'+i)), Opponent: opp, OpponentRating: rating, Color: color, Result: result,
			Status: "mate", Variant: "standard", Speed: speed, Opening: opening, Rated: diff != nil,
			Moves: 60, EndedAt: t0.Add(time.Duration(i) * time.Hour), Rating: 2000, RatingDiff: diff,
		}
	}
	hist := map[string][]GameRecord{
		"a": {
			g(0, "Foo", 2000, "white", "win", "blitz", "B90 Sicilian Defense: Najdorf Variation", d(8)),
			g(1, "foo", 2100, "black", "loss", "blitz", "B20 Sicilian Defense", d(-6)),
			g(2, "Bar", 1900, "white", "draw", "bullet", "C00 French Defense", nil),
		},
		"b": {
			g(3, "FOO", 2000, "white", "win", "blitz", "", d(5)),
			g(4, "Baz", 0, "black", "aborted", "blitz", "", nil),
			g(5, "Bar", 1900, "black", "win", "rapid", "C00 French Defense", nil),
		},
	}
	a := Analyze(hist, AnalyticsFilter{})
	if a.Games != 6 || a.Aborted != 1 {
		t.Fatalf("games %d aborted %d", a.Games, a.Aborted)
	}
	if w := a.Totals; w.Win != 3 || w.Draw != 1 || w.Loss != 1 || w.RatingDiff != 7 || w.Rated != 3 {
		t.Fatalf("totals %+v", w)
	}
	// Mean opponent 1980; 400·(3−1)/5 = 160.
	if a.Totals.AvgOpp != 1980 || a.Totals.Perf != 2140 {
		t.Fatalf("avg opp %d perf %d", a.Totals.AvgOpp, a.Totals.Perf)
	}
	if a.White.N() != 3 || a.Black.N() != 2 {
		t.Fatalf("white %d black %d", a.White.N(), a.Black.N())
	}
	// Opponents match case-insensitively, across bots, most games first.
	if o := a.Opponents[0]; o.Key != "foo" || o.WDL.N() != 3 || len(o.Bots) != 2 || o.As.White.Win != 2 || o.As.Black.Loss != 1 {
		t.Fatalf("top opponent %+v", o)
	}
	if a.OppCount != 2 {
		t.Fatalf("opponent count %d", a.OppCount)
	}
	if f := a.Families[1]; f.Key != "Sicilian Defense" || f.WDL.N() != 2 || f.WDL.Loss != 1 {
		t.Fatalf("top family %+v", f)
	}
	if len(a.Openings) != 3 || a.Openings[0].Key != "C00 French Defense" || a.Openings[0].Name != "French Defense (C00)" {
		t.Fatalf("openings %+v", a.Openings)
	}
	if a.Streaks.LongestWin != 2 || a.Streaks.LongestUnbeat != 3 || a.Streaks.Current != 2 || a.Streaks.CurrentResult != "win" {
		t.Fatalf("streaks %+v", a.Streaks)
	}
	if len(a.Bands) != 2 || a.Bands[0].Name != "1800–1999" {
		t.Fatalf("bands %+v", a.Bands)
	}
	if len(a.Ratings) != 3 || a.Ratings[0].Rating != 2008 {
		t.Fatalf("ratings %+v", a.Ratings)
	}
	if len(a.Speedlist) != 3 || len(a.Botlist) != 2 {
		t.Fatalf("lists %v %v", a.Speedlist, a.Botlist)
	}
	rec := map[string]Record{}
	for _, r := range a.Records {
		rec[r.Kind] = r
	}
	// Peak 2008 after g0; the best win is the first of the two over a 2000.
	if rec["peak"].Value != 2008 || rec["best_win"].ID != "ga" || rec["worst_loss"].Value != 2100 || rec["biggest_drop"].Value != -6 || rec["longest"].Moves != 30 {
		t.Fatalf("records %+v", a.Records)
	}
	// 2026-03-01 is a Sunday: 12:00 UTC is hour 6·24+12 of the week.
	if p := a.Punch[6*24+12]; len(a.Punch) != 168 || p != [3]int{1, 0, 0} {
		t.Fatalf("punch %v", p)
	}
	// Ours is 2000 throughout: two 2000s (even), a 2100 and two 1900s.
	if len(a.Matchups) != 3 || a.Matchups[1].WDL.N() != 2 || a.Matchups[2].WDL.Loss != 1 {
		t.Fatalf("matchups %+v", a.Matchups)
	}
	if a.Expected.N != 5 || a.Expected.Actual != 3.5 || a.Expected.Points < 2.5 || a.Expected.Points > 2.7 {
		t.Fatalf("expected %+v", a.Expected)
	}
	// Bot a: loss after a win, draw after a loss. Bot b: a win after a win
	// (the aborted game between does not count).
	if len(a.After) != 2 || a.After[0].WDL.N() != 2 || a.After[1].WDL.Draw != 1 {
		t.Fatalf("after %+v", a.After)
	}
	if len(a.ECO) != 2 || a.ECO[0].Key != "B" || a.ECO[0].WDL.N() != 2 {
		t.Fatalf("eco %+v", a.ECO)
	}
	if len(a.Titles) != 1 || a.Titles[0].Key != "none" || opponentTitle("BOT Foo") != "BOT" || opponentTitle("Bot Foo") != "none" {
		t.Fatalf("titles %+v", a.Titles)
	}
	if m := a.MoveStats; m.Total != 150 || m.Median != 30 || m.Win != 30 {
		t.Fatalf("move stats %+v", m)
	}

	a = Analyze(hist, AnalyticsFilter{Speed: "blitz", Color: "white"})
	if a.Games != 2 || a.Totals.Win != 2 || len(a.Speedlist) != 3 {
		t.Fatalf("filtered: %d games %+v", a.Games, a.Totals)
	}
	a = Analyze(hist, AnalyticsFilter{Since: t0.Add(4 * time.Hour)})
	if a.Games != 2 {
		t.Fatalf("since: %d games", a.Games)
	}
}

func TestSplitOpening(t *testing.T) {
	eco, name, fam := SplitOpening("B90 Sicilian Defense: Najdorf Variation")
	if eco != "B90" || name != "Sicilian Defense: Najdorf Variation" || fam != "Sicilian Defense" {
		t.Fatal(eco, name, fam)
	}
	eco, name, fam = SplitOpening("Queen's Gambit Declined, Exchange")
	if eco != "" || name != "Queen's Gambit Declined, Exchange" || fam != "Queen's Gambit Declined" {
		t.Fatal(eco, name, fam)
	}
}
