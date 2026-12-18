// Package schedule creates lichess tournaments on a schedule: Arena and
// Swiss tournaments that repeat daily, on weekdays or monthly, or that are
// held once on a given date.
package schedule

import (
	"cmp"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // schedules name time zones; servers may lack the database
	"unicode/utf8"
)

const (
	Arena = "arena"
	Swiss = "swiss"

	Daily   = "daily"
	Weekly  = "weekly"
	Monthly = "monthly"
	Once    = "once"
)

// Schedule is a tournament to create and when to hold it.
type Schedule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`

	// When. Time is the start, local to Timezone.
	Repeat   string `json:"repeat"`    // daily|weekly|monthly|once
	Weekdays []int  `json:"weekdays"`  // weekly: 0 = Sunday … 6 = Saturday
	MonthDay int    `json:"month_day"` // monthly: 1–31, the last day in shorter months
	Date     string `json:"date"`      // once: YYYY-MM-DD
	Time     string `json:"time"`      // HH:MM
	Timezone string `json:"timezone"`  // IANA name
	// LeadHours is how long before its start a tournament is created on
	// lichess, so players can see and join it.
	LeadHours int `json:"lead_hours"`
	// RecreateDeleted creates a tournament again when it was deleted on
	// lichess before its start; without it the start is skipped.
	RecreateDeleted bool `json:"recreate_deleted"`

	// What.
	Kind string `json:"kind"` // arena|swiss
	// Name may hold variables such as {date} and {clock}, filled in for
	// each tournament (NameFor).
	Name        string `json:"name"`
	Description string `json:"description"`
	Team        string `json:"team"`      // swiss: its team; arena: members only, empty for anyone
	Limit       int    `json:"limit"`     // clock, seconds
	Increment   int    `json:"increment"` // seconds
	// Clocks, when not empty, are the time controls to pick from at random
	// for each tournament; Limit and Increment then hold the first of them.
	Clocks        []Clock `json:"clocks"`
	Variant       string  `json:"variant"`
	Rated         bool    `json:"rated"`
	MinRating     int     `json:"min_rating"` // 0 = none, as for the next two
	MaxRating     int     `json:"max_rating"`
	MinRatedGames int     `json:"min_rated_games"`
	Minutes       int     `json:"minutes"`        // arena
	Berserk       bool    `json:"berserk"`        // arena
	BotsAllowed   bool    `json:"bots_allowed"`   // arena
	Rounds        int     `json:"rounds"`         // swiss
	RoundInterval int     `json:"round_interval"` // swiss, seconds; 0 = automatic
}

// Clock is a time control: seconds on the clock and added per move.
type Clock struct {
	Limit     int `json:"limit"`
	Increment int `json:"increment"`
}

// String is the clock as lichess writes it, e.g. "3+2" or "0.5+0".
func (c Clock) String() string {
	return strconv.FormatFloat(float64(c.Limit)/60, 'f', -1, 64) + "+" + strconv.Itoa(c.Increment)
}

// maxClocks bounds a schedule's list of clocks to pick from.
const maxClocks = 30

// ClockFor is the time control of the tournament starting at start: the
// schedule's own, or one of Clocks. The pick is random from one tournament
// to the next, yet always the same for a given start, so that a creation
// that is retried or looked up on lichess asks for the same clock.
func (s *Schedule) ClockFor(start time.Time) Clock {
	if len(s.Clocks) == 0 {
		return Clock{s.Limit, s.Increment}
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s|%d", s.ID, start.Unix())
	return s.Clocks[rand.New(rand.NewPCG(h.Sum64(), 0)).IntN(len(s.Clocks))]
}

// NameVars are the variables a schedule's name may hold, with an example
// of what each becomes.
var NameVars = []NameVar{
	{"date", "12-31-26"}, {"weekday", "Thursday"}, {"month", "December"}, {"day", "31"}, {"year", "2026"}, {"time", "18:00"},
	{"clock", "3+2"}, {"speed", "Blitz"}, {"variant", "Chess960"},
}

type NameVar struct {
	Name    string `json:"name"`
	Example string `json:"example"`
}

var (
	nameVarRe    = regexp.MustCompile(`\{[^{}]*\}`)
	variantNames = map[string]string{"standard": "Standard", "chess960": "Chess960", "crazyhouse": "Crazyhouse", "antichess": "Antichess",
		"atomic": "Atomic", "horde": "Horde", "kingOfTheHill": "King of the Hill", "racingKings": "Racing Kings", "threeCheck": "Three-check"}
)

// speedName is the speed lichess files clock c under.
func speedName(c Clock) string {
	switch t := c.Limit + 40*c.Increment; {
	case t < 30:
		return "UltraBullet"
	case t < 180:
		return "Bullet"
	case t < 480:
		return "Blitz"
	case t < 1500:
		return "Rapid"
	}
	return "Classical"
}

// NameFor is the name of the tournament starting at start with clock c:
// the schedule's name with its variables filled in. Dates and times are
// the schedule's own time zone's. A variable it does not know is an error.
func (s *Schedule) NameFor(start time.Time, c Clock) (string, error) {
	if loc, err := time.LoadLocation(s.Timezone); err == nil {
		start = start.In(loc)
	}
	var unknown []string
	name := nameVarRe.ReplaceAllStringFunc(s.Name, func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v[1 : len(v)-1])) {
		case "date":
			return start.Format("01-02-06")
		case "weekday":
			return start.Weekday().String()
		case "month":
			return start.Month().String()
		case "day":
			return strconv.Itoa(start.Day())
		case "year":
			return strconv.Itoa(start.Year())
		case "time":
			return start.Format("15:04")
		case "clock":
			return c.String()
		case "speed":
			return speedName(c)
		case "variant":
			return cmp.Or(variantNames[s.Variant], s.Variant)
		}
		unknown = append(unknown, v)
		return v
	})
	if len(unknown) > 0 {
		var known []string
		for _, v := range NameVars {
			known = append(known, "{"+v.Name+"}")
		}
		return "", fmt.Errorf("the name has an unknown variable %s; there are %s", unknown[0], strings.Join(known, ", "))
	}
	return strings.Join(strings.Fields(name), " "), nil
}

// checkName fills the name in for every clock and the longest date, and
// holds each result to lichess's 2 to 30 characters.
func (s *Schedule) checkName() error {
	if s.Name == "" {
		return nil
	}
	if strings.ContainsAny(nameVarRe.ReplaceAllString(s.Name, ""), "{}") {
		return errors.New("the name has a stray { or }: write variables like {date}")
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil // checkWhen reports it
	}
	// Wednesday 30 September: the longest weekday and month names.
	longest := time.Date(2026, time.September, 30, 12, 0, 0, 0, loc)
	clocks := s.Clocks
	if len(clocks) == 0 {
		clocks = []Clock{{s.Limit, s.Increment}}
	}
	for _, c := range clocks {
		name, err := s.NameFor(longest, c)
		if err != nil {
			return err
		}
		if n := utf8.RuneCountInString(name); n < 2 || n > 30 {
			if name != s.Name {
				return fmt.Errorf("the name must be 2 to 30 characters once filled in: %q is %d", name, n)
			}
			return errors.New("the name must be 2 to 30 characters (or empty, and lichess picks one)")
		}
	}
	return nil
}

// berserkOK reports whether lichess lets players berserk with clock c.
func berserkOK(c Clock) bool { return c.Increment <= c.Limit/30 }

// Choices are the values lichess accepts where it takes only some.
type Choices struct {
	ArenaLimits     []int     `json:"arena_limits"`
	ArenaIncrements []int     `json:"arena_increments"`
	ArenaMinutes    []int     `json:"arena_minutes"`
	SwissLimits     []int     `json:"swiss_limits"`
	RoundIntervals  []int     `json:"round_intervals"`
	MinRatings      []int     `json:"min_ratings"`
	MaxRatings      []int     `json:"max_ratings"`
	RatedGames      []int     `json:"rated_games"`
	Variants        []string  `json:"variants"`
	NameVars        []NameVar `json:"name_vars"`
}

var Allowed = func() Choices {
	steps := func(from, to int) (out []int) {
		for v := from; v <= to; v += 100 {
			out = append(out, v)
		}
		return
	}
	limits := []int{0, 15, 30, 45, 60, 90, 120, 180, 240, 300, 360, 420, 480, 600, 900, 1200, 1500, 1800, 2400, 3000, 3600}
	return Choices{
		ArenaLimits:     limits,
		ArenaIncrements: []int{0, 1, 2, 3, 4, 5, 6, 7, 10, 15, 20, 25, 30, 40, 50, 60},
		ArenaMinutes:    []int{20, 25, 30, 35, 40, 45, 50, 55, 60, 70, 80, 90, 100, 110, 120, 150, 180, 210, 240, 270, 300, 330, 360, 420, 480, 540, 600, 720},
		SwissLimits:     append(slices.Clone(limits), 4200, 4800, 5400, 6000, 6600, 7200, 7800, 8400, 9000, 9600, 10200, 10800),
		RoundIntervals:  []int{0, 5, 10, 20, 30, 45, 60, 120, 180, 300, 600, 900, 1200, 1800, 2700, 3600, 86400, 172800, 604800},
		MinRatings:      steps(1000, 2600),
		MaxRatings:      steps(800, 2200),
		RatedGames:      []int{5, 10, 15, 20, 30, 40, 50, 75, 100, 150, 200},
		Variants:        []string{"standard", "chess960", "crazyhouse", "antichess", "atomic", "horde", "kingOfTheHill", "racingKings", "threeCheck"},
		NameVars:        NameVars,
	}
}()

const maxLeadHours = 7 * 24

var teamRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

// teamID accepts a team's id or its URL.
func teamID(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "/team/"); i >= 0 {
		s = s[i+len("/team/"):]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(s)
}

// Normalize tidies s and checks it against lichess's rules.
func (s *Schedule) Normalize() error {
	s.Name = strings.TrimSpace(s.Name)
	s.Description = strings.TrimSpace(s.Description)
	s.Team = teamID(s.Team)
	if s.Variant == "" {
		s.Variant = "standard"
	}
	if s.Timezone == "" {
		s.Timezone = "UTC"
	}

	if s.Team != "" && !teamRe.MatchString(s.Team) {
		return fmt.Errorf("%q is not a team id", s.Team)
	}
	if s.LeadHours < 1 || s.LeadHours > maxLeadHours {
		return fmt.Errorf("create it 1 to %d hours ahead", maxLeadHours)
	}
	if err := s.checkWhen(); err != nil {
		return err
	}
	if len(s.Clocks) > maxClocks {
		return fmt.Errorf("pick from at most %d clocks", maxClocks)
	}
	var clocks []Clock
	for _, c := range s.Clocks {
		if !slices.Contains(clocks, c) {
			clocks = append(clocks, c)
		}
	}
	if s.Clocks = clocks; len(clocks) > 0 {
		s.Limit, s.Increment = clocks[0].Limit, clocks[0].Increment
	} else {
		s.Clocks = []Clock{}
	}
	if s.Limit+s.Increment <= 0 {
		return errors.New("the clock needs time or an increment")
	}
	if !slices.Contains(Allowed.Variants, s.Variant) {
		return fmt.Errorf("unknown variant %q", s.Variant)
	}
	optional := func(v int, allowed []int, what string) error {
		if v != 0 && !slices.Contains(allowed, v) {
			return fmt.Errorf("lichess does not offer a %s of %d", what, v)
		}
		return nil
	}
	if err := errors.Join(optional(s.MinRating, Allowed.MinRatings, "minimum rating"),
		optional(s.MaxRating, Allowed.MaxRatings, "maximum rating"),
		optional(s.MinRatedGames, Allowed.RatedGames, "minimum number of rated games")); err != nil {
		return err
	}
	if s.MinRating > 0 && s.MaxRating > 0 && s.MinRating >= s.MaxRating {
		return errors.New("the minimum rating must be below the maximum")
	}

	if err := s.checkName(); err != nil {
		return err
	}

	switch s.Kind {
	case Arena:
		s.Rounds, s.RoundInterval = 0, 0
		if !slices.Contains(Allowed.ArenaMinutes, s.Minutes) {
			return fmt.Errorf("lichess does not offer arenas of %d minutes", s.Minutes)
		}
		if err := s.eachClock(s.arenaClock); err != nil {
			return err
		}
		// With several clocks it is decided for each tournament's own.
		if len(s.Clocks) == 0 && !berserkOK(Clock{s.Limit, s.Increment}) {
			s.Berserk = false // lichess refuses it with so large an increment
		}
	case Swiss:
		s.Minutes, s.Berserk, s.BotsAllowed = 0, false, false
		if s.Team == "" {
			return errors.New("a swiss needs a team")
		}
		if err := s.eachClock(func(c Clock) error {
			if c.Limit+c.Increment <= 0 || !slices.Contains(Allowed.SwissLimits, c.Limit) || c.Increment < 0 || c.Increment > 120 {
				return errors.New("lichess does not offer that clock for swisses")
			}
			return nil
		}); err != nil {
			return err
		}
		if s.Rounds < 3 || s.Rounds > 100 {
			return errors.New("a swiss has 3 to 100 rounds")
		}
		if !slices.Contains(Allowed.RoundIntervals, s.RoundInterval) {
			return fmt.Errorf("lichess does not offer %d seconds between rounds", s.RoundInterval)
		}
	default:
		return fmt.Errorf("unknown tournament type %q", s.Kind)
	}
	return nil
}

// eachClock checks every clock the schedule may use, naming the one at
// fault when there are several.
func (s *Schedule) eachClock(check func(Clock) error) error {
	if len(s.Clocks) == 0 {
		return check(Clock{s.Limit, s.Increment})
	}
	for _, c := range s.Clocks {
		if err := check(c); err != nil {
			return fmt.Errorf("clock %s: %w", c, err)
		}
	}
	return nil
}

func (s *Schedule) arenaClock(c Clock) error {
	if c.Limit+c.Increment <= 0 || !slices.Contains(Allowed.ArenaLimits, c.Limit) || !slices.Contains(Allowed.ArenaIncrements, c.Increment) {
		return errors.New("lichess does not offer that clock for arenas")
	}
	// Lichess wants room for 3 to 150 games, by its own estimate.
	games := float64(s.Minutes*60) / (1.6*float64(c.Limit) + 48*float64(c.Increment) + 15)
	if games < 3 {
		return errors.New("the arena is too short for that clock")
	}
	if games > 150 {
		return errors.New("the arena is too long for that clock")
	}
	return nil
}

func (s *Schedule) checkWhen() error {
	if _, err := time.Parse("15:04", s.Time); err != nil {
		return errors.New("the start time must be HH:MM")
	}
	if s.Timezone == "Local" {
		return errors.New("name the time zone, e.g. Europe/Paris")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		return fmt.Errorf("unknown time zone %q", s.Timezone)
	}
	days, monthDay, date := s.Weekdays, s.MonthDay, s.Date
	s.Weekdays, s.MonthDay, s.Date = []int{}, 0, ""
	switch s.Repeat {
	case Daily:
	case Weekly:
		slices.Sort(days)
		days = slices.Compact(days)
		if len(days) == 0 || days[0] < 0 || days[len(days)-1] > 6 {
			return errors.New("pick at least one day of the week")
		}
		s.Weekdays = days
	case Monthly:
		if monthDay < 1 || monthDay > 31 {
			return errors.New("the day of the month must be 1 to 31")
		}
		s.MonthDay = monthDay
	case Once:
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return errors.New("pick a date")
		}
		s.Date = date
	default:
		return fmt.Errorf("unknown repeat %q", s.Repeat)
	}
	return nil
}

// Starts returns up to max start times after from, no later than until (if
// it is set), soonest first. Days are the schedule's own time zone's, so
// the wall clock time holds through daylight saving changes.
func (s *Schedule) Starts(from, until time.Time, max int) []time.Time {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil
	}
	clock, err := time.Parse("15:04", s.Time)
	if err != nil {
		return nil
	}
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, loc)
	}
	var out []time.Time
	add := func(t time.Time) {
		if t.After(from) && (until.IsZero() || !t.After(until)) && len(out) < max {
			out = append(out, t)
		}
	}
	if s.Repeat == Once {
		if d, err := time.Parse(time.DateOnly, s.Date); err == nil {
			add(at(d.Date()))
		}
		return out
	}
	y, m, d := from.In(loc).Date()
	for i := 0; i < 32*max && len(out) < max; i++ {
		day := time.Date(y, m, d+i, 12, 0, 0, 0, loc) // noon: exists in every zone
		if !until.IsZero() && day.Add(-24*time.Hour).After(until) {
			break
		}
		switch s.Repeat {
		case Weekly:
			if !slices.Contains(s.Weekdays, int(day.Weekday())) {
				continue
			}
		case Monthly:
			last := time.Date(day.Year(), day.Month()+1, 0, 12, 0, 0, 0, loc).Day()
			if day.Day() != min(s.MonthDay, last) {
				continue
			}
		}
		add(at(day.Date()))
	}
	return out
}
