package lichess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Creating tournaments needs a token with the tournament:write scope.
// Lichess allows about 12 public ones a day per account.

// Conditions are the entry conditions arenas and swisses share; zero means
// no such condition.
type Conditions struct {
	MinRating     int
	MaxRating     int
	MinRatedGames int
}

func (c Conditions) set(f url.Values) {
	for k, v := range map[string]int{
		"conditions.minRating.rating": c.MinRating,
		"conditions.maxRating.rating": c.MaxRating,
		"conditions.nbRatedGame.nb":   c.MinRatedGames,
	} {
		if v > 0 {
			f.Set(k, strconv.Itoa(v))
		}
	}
}

// NewArena describes an Arena tournament to create.
type NewArena struct {
	Name        string // empty: lichess picks one
	Description string
	Limit       int // clock, seconds
	Increment   int // seconds
	Minutes     int // how long the arena lasts
	Start       time.Time
	Variant     string
	Rated       bool
	Berserk     bool
	Team        string // only this team's members may join; empty: anyone
	BotsAllowed bool
	Conditions  Conditions
}

// NewSwiss describes a Swiss tournament to create.
type NewSwiss struct {
	Team          string // the team it belongs to (required)
	Name          string
	Description   string
	Limit         int // clock, seconds
	Increment     int // seconds
	Rounds        int
	RoundInterval int // seconds; 0: lichess decides
	Start         time.Time
	Variant       string
	Rated         bool
	Conditions    Conditions
}

// Created is a tournament as its creation answered.
type Created struct {
	ID   string
	Name string
}

func setText(f url.Values, key, v string) {
	if v != "" {
		f.Set(key, v)
	}
}

func (c *Client) CreateArena(ctx context.Context, a NewArena) (Created, error) {
	f := url.Values{
		// The arena endpoint takes the clock in minutes (0.25 = 15 s).
		"clockTime":       {strconv.FormatFloat(float64(a.Limit)/60, 'f', -1, 64)},
		"clockIncrement":  {strconv.Itoa(a.Increment)},
		"minutes":         {strconv.Itoa(a.Minutes)},
		"startDate":       {strconv.FormatInt(a.Start.UnixMilli(), 10)},
		"variant":         {orDefault(a.Variant, "standard")},
		"rated":           {strconv.FormatBool(a.Rated)},
		"berserkable":     {strconv.FormatBool(a.Berserk)},
		"conditions.bots": {strconv.FormatBool(a.BotsAllowed)},
	}
	setText(f, "name", a.Name)
	setText(f, "description", a.Description)
	setText(f, "conditions.teamMember.teamId", a.Team)
	a.Conditions.set(f)
	var r struct {
		ID       string `json:"id"`
		FullName string `json:"fullName"`
	}
	if err := c.do(ctx, http.MethodPost, "api/tournament", f, &r); err != nil {
		return Created{}, err
	}
	if r.ID == "" {
		return Created{}, errors.New("lichess did not return the new tournament's id")
	}
	return Created{ID: r.ID, Name: r.FullName}, nil
}

func (c *Client) CreateSwiss(ctx context.Context, s NewSwiss) (Created, error) {
	f := url.Values{
		"clock.limit":     {strconv.Itoa(s.Limit)},
		"clock.increment": {strconv.Itoa(s.Increment)},
		"nbRounds":        {strconv.Itoa(s.Rounds)},
		"startsAt":        {strconv.FormatInt(s.Start.UnixMilli(), 10)},
		"variant":         {orDefault(s.Variant, "standard")},
		"rated":           {strconv.FormatBool(s.Rated)},
	}
	if s.RoundInterval > 0 {
		f.Set("roundInterval", strconv.Itoa(s.RoundInterval))
	}
	setText(f, "name", s.Name)
	setText(f, "description", s.Description)
	s.Conditions.set(f)
	var r struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(ctx, http.MethodPost, "api/swiss/new/"+url.PathEscape(s.Team), f, &r); err != nil {
		return Created{}, err
	}
	if r.ID == "" {
		return Created{}, errors.New("lichess did not return the new tournament's id")
	}
	return Created{ID: r.ID, Name: r.Name}, nil
}

// TournamentExists reports whether lichess still has the arena, or swiss,
// with that id: one that was cancelled or deleted is gone (404).
func (c *Client) TournamentExists(ctx context.Context, swiss bool, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	path := "api/tournament/"
	if swiss {
		path = "api/swiss/"
	}
	err := c.do(ctx, http.MethodGet, path+url.PathEscape(id), nil, nil)
	var he *HTTPError
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// Swiss is a Swiss tournament as lichess lists them.
type Swiss struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	StartsAt time.Time `json:"startsAt"`
	Clock    struct {
		Limit     int `json:"limit"`
		Increment int `json:"increment"`
	} `json:"clock"`
}

// CreatedArenas lists the arenas username created that have not started.
func (c *Client) CreatedArenas(ctx context.Context, username string, max int) ([]Arena, error) {
	return streamAll[Arena](ctx, c, fmt.Sprintf("api/user/%s/tournament/created?nb=%d&status=%d", url.PathEscape(username), max, ArenaCreated))
}

// TeamSwisses lists a team's Swiss tournaments, newest first.
func (c *Client) TeamSwisses(ctx context.Context, team string, max int) ([]Swiss, error) {
	return streamAll[Swiss](ctx, c, fmt.Sprintf("api/team/%s/swiss?max=%d", url.PathEscape(team), max))
}

// streamAll reads a whole NDJSON list. A line that does not parse is an
// error: callers rely on the list being complete.
func streamAll[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out []T
	err := c.Stream(ctx, path, 20*time.Second, func(line []byte) error {
		if line == nil {
			return nil
		}
		var v T
		if err := json.Unmarshal(line, &v); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	})
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return out, err
}
