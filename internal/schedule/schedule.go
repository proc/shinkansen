// Package schedule creates lichess tournaments on a schedule: Arena and
// Swiss tournaments that repeat daily, on weekdays or monthly, or that are
// held once on a given date.
package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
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

	// What.
	Kind          string `json:"kind"` // arena|swiss
	Name          string `json:"name"`
	Description   string `json:"description"`
	Team          string `json:"team"`      // swiss: its team; arena: members only, empty for anyone
	Limit         int    `json:"limit"`     // clock, seconds
	Increment     int    `json:"increment"` // seconds
	Variant       string `json:"variant"`
	Rated         bool   `json:"rated"`
	MinRating     int    `json:"min_rating"` // 0 = none, as for the next two
	MaxRating     int    `json:"max_rating"`
	MinRatedGames int    `json:"min_rated_games"`
	Minutes       int    `json:"minutes"`        // arena
	Berserk       bool   `json:"berserk"`        // arena
	BotsAllowed   bool   `json:"bots_allowed"`   // arena
	Rounds        int    `json:"rounds"`         // swiss
	RoundInterval int    `json:"round_interval"` // swiss, seconds; 0 = automatic
}

// Choices are the values lichess accepts where it takes only some.
type Choices struct {
	ArenaLimits     []int    `json:"arena_limits"`
	ArenaIncrements []int    `json:"arena_increments"`
	ArenaMinutes    []int    `json:"arena_minutes"`
	SwissLimits     []int    `json:"swiss_limits"`
	RoundIntervals  []int    `json:"round_intervals"`
	MinRatings      []int    `json:"min_ratings"`
	MaxRatings      []int    `json:"max_ratings"`
	RatedGames      []int    `json:"rated_games"`
	Variants        []string `json:"variants"`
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

	if n := utf8.RuneCountInString(s.Name); n != 0 && (n < 2 || n > 30) {
		return errors.New("the name must be 2 to 30 characters (or empty, and lichess picks one)")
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

	switch s.Kind {
	case Arena:
		s.Rounds, s.RoundInterval = 0, 0
		if !slices.Contains(Allowed.ArenaLimits, s.Limit) || !slices.Contains(Allowed.ArenaIncrements, s.Increment) {
			return errors.New("lichess does not offer that clock for arenas")
		}
		if !slices.Contains(Allowed.ArenaMinutes, s.Minutes) {
			return fmt.Errorf("lichess does not offer arenas of %d minutes", s.Minutes)
		}
		// Lichess wants room for 3 to 150 games, by its own estimate.
		games := float64(s.Minutes*60) / (1.6*float64(s.Limit) + 48*float64(s.Increment) + 15)
		if games < 3 {
			return errors.New("the arena is too short for that clock")
		}
		if games > 150 {
			return errors.New("the arena is too long for that clock")
		}
		if s.Berserk && s.Increment > s.Limit/30 {
			s.Berserk = false // lichess refuses it with so large an increment
		}
	case Swiss:
		s.Minutes, s.Berserk, s.BotsAllowed = 0, false, false
		if s.Team == "" {
			return errors.New("a swiss needs a team")
		}
		if !slices.Contains(Allowed.SwissLimits, s.Limit) || s.Increment < 0 || s.Increment > 120 {
			return errors.New("lichess does not offer that clock for swisses")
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
