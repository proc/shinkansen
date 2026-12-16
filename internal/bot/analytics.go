package bot

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Analytics is what the analytics page shows: every finished game of the
// bots asked for, counted every way the page breaks them down. Aborted
// games count towards the game total and nothing else: they have no result.
type Analytics struct {
	Games     int       `json:"games"`
	Aborted   int       `json:"aborted"`
	Totals    WDL       `json:"totals"`
	White     WDL       `json:"white"`
	Black     WDL       `json:"black"`
	First     time.Time `json:"first,omitempty"`
	Last      time.Time `json:"last,omitempty"`
	AvgMoves  float64   `json:"avg_moves"`
	Streaks   Streaks   `json:"streaks"`
	Bots      []Group   `json:"bots"`
	Speeds    []Group   `json:"speeds"`
	Variants  []Group   `json:"variants"`
	Openings  []Group   `json:"openings"`  // by ECO line, "B90 Sicilian Defense: Najdorf Variation"
	Families  []Group   `json:"families"`  // by opening family, "Sicilian Defense"
	Opponents []Group   `json:"opponents"` // most games first, the first maxOpponents
	OppCount  int       `json:"opponent_count"`
	Bands     []Group   `json:"bands"`   // by opponent rating, 200-point bands
	Endings   []Group   `json:"endings"` // by how the game ended (lichess status)
	Lengths   []Group   `json:"lengths"` // by number of moves
	Days      []Day     `json:"days"`    // oldest first, days with games only
	Ratings   []Point   `json:"ratings"` // oldest first, rated games with a rating
	Speedlist []string  `json:"speed_list"`
	Botlist   []string  `json:"bot_list"`
}

// WDL is a win/draw/loss count, with the score and the rating figures that
// follow from it.
type WDL struct {
	Win  int `json:"win"`
	Draw int `json:"draw"`
	Loss int `json:"loss"`
	// AvgOpp is the mean opponent rating over games with one; Perf, the
	// rating these results are worth against them (the linear estimate
	// lichess and FIDE use: AvgOpp + 400·(W−L)/N).
	AvgOpp int `json:"avg_opp,omitempty"`
	Perf   int `json:"perf,omitempty"`
	// RatingDiff is the net rating change over the games whose change is
	// known; Rated, how many those are.
	RatingDiff int `json:"rating_diff"`
	Rated      int `json:"rated"`

	oppSum, oppN int
}

func (w WDL) N() int { return w.Win + w.Draw + w.Loss }

// Group is one row of a breakdown.
type Group struct {
	Key  string    `json:"key"`
	Name string    `json:"name,omitempty"` // for display, when Key is not
	WDL  WDL       `json:"wdl"`
	As   *ColorWDL `json:"as,omitempty"` // by our color, for openings and opponents
	Last time.Time `json:"last,omitempty"`
	Bots []string  `json:"bots,omitempty"` // which bots played it, for opponents
}

type ColorWDL struct {
	White WDL `json:"white"`
	Black WDL `json:"black"`
}

type Streaks struct {
	LongestWin    int    `json:"longest_win"`
	LongestUnbeat int    `json:"longest_unbeaten"`
	LongestLoss   int    `json:"longest_loss"`
	Current       int    `json:"current"`        // length of the run the latest games make
	CurrentResult string `json:"current_result"` // win|draw|loss
}

type Day struct {
	Date string `json:"date"` // YYYY-MM-DD, UTC
	WDL  WDL    `json:"wdl"`
}

// Point is our rating after a rated game.
type Point struct {
	T      time.Time `json:"t"`
	Bot    string    `json:"bot"`
	Speed  string    `json:"speed"`
	Rating int       `json:"rating"`
}

// AnalyticsFilter narrows the games counted. Empty fields match all.
type AnalyticsFilter struct {
	Speed   string
	Variant string
	Rated   string // "rated", "casual" or ""
	Color   string // "white", "black" or ""
	Since   time.Time
}

func (f AnalyticsFilter) match(r GameRecord) bool {
	if f.Speed != "" && r.Speed != f.Speed {
		return false
	}
	if f.Variant != "" && r.Variant != f.Variant {
		return false
	}
	if (f.Rated == "rated" && !r.Rated) || (f.Rated == "casual" && r.Rated) {
		return false
	}
	if f.Color != "" && r.Color != f.Color {
		return false
	}
	return f.Since.IsZero() || !r.EndedAt.Before(f.Since)
}

func (w *WDL) add(r GameRecord) {
	switch r.Result {
	case "win":
		w.Win++
	case "draw":
		w.Draw++
	case "loss":
		w.Loss++
	default:
		return
	}
	if r.OpponentRating > 0 {
		w.oppSum += r.OpponentRating
		w.oppN++
	}
	if r.RatingDiff != nil {
		w.RatingDiff += *r.RatingDiff
		w.Rated++
	}
}

func (w *WDL) finish() {
	if w.oppN == 0 {
		return
	}
	w.AvgOpp = int(math.Round(float64(w.oppSum) / float64(w.oppN)))
	// The performance over the games with a known opponent rating only;
	// the others would skew it towards the average.
	w.Perf = int(math.Round(float64(w.oppSum)/float64(w.oppN) + 400*float64(w.Win-w.Loss)/float64(w.N())))
}

type groups struct {
	m     map[string]*Group
	color bool
}

func newGroups(color bool) *groups { return &groups{m: map[string]*Group{}, color: color} }

func (g *groups) add(key, name string, r GameRecord, bot string) {
	if key == "" {
		return
	}
	x := g.m[key]
	if x == nil {
		x = &Group{Key: key, Name: name}
		if g.color {
			x.As = &ColorWDL{}
		}
		g.m[key] = x
	}
	x.WDL.add(r)
	if x.As != nil {
		switch r.Color {
		case "white":
			x.As.White.add(r)
		case "black":
			x.As.Black.add(r)
		}
	}
	if r.EndedAt.After(x.Last) {
		x.Last = r.EndedAt
	}
	if bot != "" {
		i := sort.SearchStrings(x.Bots, bot)
		if i == len(x.Bots) || x.Bots[i] != bot {
			x.Bots = append(x.Bots, "")
			copy(x.Bots[i+1:], x.Bots[i:])
			x.Bots[i] = bot
		}
	}
}

// list returns the groups, most games first, then by less (or key).
func (g *groups) list(less func(a, b *Group) bool) []Group {
	out := make([]Group, 0, len(g.m))
	for _, x := range g.m {
		x.WDL.finish()
		if x.As != nil {
			x.As.White.finish()
			x.As.Black.finish()
		}
		out = append(out, *x)
	}
	if less == nil {
		less = func(a, b *Group) bool {
			if a.WDL.N() != b.WDL.N() {
				return a.WDL.N() > b.WDL.N()
			}
			return a.Key < b.Key
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return less(&out[i], &out[j]) })
	return out
}

func byKey(a, b *Group) bool { return a.Key < b.Key }

// SplitOpening splits a recorded opening, "B90 Sicilian Defense: Najdorf
// Variation", into its ECO code, its full name and its family (the name up
// to the first colon or comma).
func SplitOpening(s string) (eco, name, family string) {
	s = strings.TrimSpace(s)
	if c, rest, ok := strings.Cut(s, " "); ok && len(c) == 3 && c[0] >= 'A' && c[0] <= 'E' {
		eco, s = c, rest
	}
	family = s
	if i := strings.IndexAny(family, ":,"); i >= 0 {
		family = strings.TrimSpace(family[:i])
	}
	return eco, s, family
}

// ratingBand is the 200-point band an opponent's rating is in: a key that
// sorts in order, and its name.
func ratingBand(r int) (key, name string) {
	if r <= 0 {
		return "", ""
	}
	lo := r / 200 * 200
	return fmt.Sprintf("%05d", lo), fmt.Sprintf("%d–%d", lo, lo+199)
}

// lengthBucket groups games by their number of moves (full moves).
func lengthBucket(plies int) (key, name string) {
	m := (plies + 1) / 2
	switch {
	case m <= 20:
		return "1", "≤ 20 moves"
	case m <= 40:
		return "2", "21–40 moves"
	case m <= 60:
		return "3", "41–60 moves"
	case m <= 80:
		return "4", "61–80 moves"
	default:
		return "5", "> 80 moves"
	}
}

const maxOpponents = 300

// Analyze counts the games of the bots given (bot id → its history, in any
// order) that the filter lets through.
func Analyze(hist map[string][]GameRecord, f AnalyticsFilter) Analytics {
	type rec struct {
		bot string
		r   GameRecord
	}
	var all []rec
	speeds := map[string]bool{}
	var botIDs []string
	for id, h := range hist {
		botIDs = append(botIDs, id)
		for _, r := range h {
			if r.Speed != "" {
				speeds[r.Speed] = true
			}
			if f.match(r) {
				all = append(all, rec{id, r})
			}
		}
	}
	sort.Strings(botIDs)
	sort.SliceStable(all, func(i, j int) bool { return all[i].r.EndedAt.Before(all[j].r.EndedAt) })

	a := Analytics{Botlist: botIDs, Speedlist: make([]string, 0, len(speeds))}
	for s := range speeds {
		a.Speedlist = append(a.Speedlist, s)
	}
	sort.Strings(a.Speedlist)

	bots, spd, vars := newGroups(false), newGroups(false), newGroups(false)
	opens, fams, opps := newGroups(true), newGroups(true), newGroups(true)
	bands, ends, lens := newGroups(false), newGroups(false), newGroups(false)
	days := map[string]*WDL{}
	var moves, decided int
	var run, unbeat, win, loss int
	var runRes string

	for _, x := range all {
		r := x.r
		a.Games++
		if a.First.IsZero() || r.EndedAt.Before(a.First) {
			a.First = r.EndedAt
		}
		if r.EndedAt.After(a.Last) {
			a.Last = r.EndedAt
		}
		if r.Result != "win" && r.Result != "draw" && r.Result != "loss" {
			a.Aborted++
			continue
		}
		decided++
		moves += r.Moves
		a.Totals.add(r)
		switch r.Color {
		case "white":
			a.White.add(r)
		case "black":
			a.Black.add(r)
		}
		bots.add(x.bot, "", r, "")
		spd.add(r.Speed, "", r, "")
		vars.add(r.Variant, "", r, "")
		if r.Opening != "" {
			eco, name, fam := SplitOpening(r.Opening)
			if eco != "" {
				name += " (" + eco + ")"
			}
			opens.add(r.Opening, name, r, "")
			fams.add(fam, "", r, "")
		}
		opps.add(strings.ToLower(r.Opponent), r.Opponent, r, x.bot)
		bk, bn := ratingBand(r.OpponentRating)
		bands.add(bk, bn, r, "")
		ends.add(r.Status, "", r, "")
		k, n := lengthBucket(r.Moves)
		lens.add(k, n, r, "")
		d := r.EndedAt.UTC().Format("2006-01-02")
		if days[d] == nil {
			days[d] = &WDL{}
		}
		days[d].add(r)
		if r.Rated && r.Rating > 0 && r.RatingDiff != nil {
			a.Ratings = append(a.Ratings, Point{T: r.EndedAt, Bot: x.bot, Speed: r.Speed, Rating: r.Rating + *r.RatingDiff})
		}

		// Streaks, in the order the games ended, across all bots counted.
		if r.Result == runRes {
			run++
		} else {
			run, runRes = 1, r.Result
		}
		switch r.Result {
		case "win":
			win++
			loss = 0
			unbeat++
		case "draw":
			win, loss = 0, 0
			unbeat++
		case "loss":
			loss++
			win, unbeat = 0, 0
		}
		a.Streaks.LongestWin = max(a.Streaks.LongestWin, win)
		a.Streaks.LongestLoss = max(a.Streaks.LongestLoss, loss)
		a.Streaks.LongestUnbeat = max(a.Streaks.LongestUnbeat, unbeat)
	}
	a.Streaks.Current, a.Streaks.CurrentResult = run, runRes
	a.Totals.finish()
	a.White.finish()
	a.Black.finish()
	if decided > 0 {
		a.AvgMoves = math.Round(float64(moves)/float64(decided)/2*10) / 10
	}

	a.Bots = bots.list(nil)
	a.Speeds = spd.list(nil)
	a.Variants = vars.list(nil)
	a.Openings = opens.list(nil)
	a.Families = fams.list(nil)
	a.Opponents = opps.list(nil)
	a.OppCount = len(a.Opponents)
	if len(a.Opponents) > maxOpponents {
		a.Opponents = a.Opponents[:maxOpponents]
	}
	a.Bands = bands.list(byKey)
	a.Endings = ends.list(nil)
	a.Lengths = lens.list(byKey)
	for d, w := range days {
		w.finish()
		a.Days = append(a.Days, Day{Date: d, WDL: *w})
	}
	sort.Slice(a.Days, func(i, j int) bool { return a.Days[i].Date < a.Days[j].Date })
	if a.Ratings == nil {
		a.Ratings = []Point{}
	}
	return a
}
