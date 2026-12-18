package lichess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Arena status codes.
const (
	ArenaCreated  = 10
	ArenaStarted  = 20
	ArenaFinished = 30
)

// Arena is an Arena tournament as lichess lists them.
type Arena struct {
	ID         string `json:"id"`
	FullName   string `json:"fullName"`
	Status     int    `json:"status"`
	StartsAt   int64  `json:"startsAt"`   // unix ms
	FinishesAt int64  `json:"finishesAt"` // unix ms
	Minutes    int    `json:"minutes"`
	NbPlayers  int    `json:"nbPlayers"`
	Clock      struct {
		Limit     int `json:"limit"`     // seconds
		Increment int `json:"increment"` // seconds
	} `json:"clock"`
	Variant     Variant `json:"variant"`
	Rated       bool    `json:"rated"`
	BotsAllowed bool    `json:"botsAllowed"`
	Private     bool    `json:"private"`
	TeamBattle  *struct {
		Teams []string `json:"teams"`
	} `json:"teamBattle,omitempty"`
}

// ArenaDetails is what only the single-tournament endpoint tells: the team
// arena list leaves out botsAllowed and the entry conditions.
type ArenaDetails struct {
	BotsAllowed bool `json:"botsAllowed"`
	Private     bool `json:"private"`
	Verdicts    *struct {
		Accepted bool `json:"accepted"`
		List     []struct {
			Condition string `json:"condition"`
			Verdict   string `json:"verdict"`
		} `json:"list"`
	} `json:"verdicts,omitempty"`
	// Me is set when the requesting account is in the arena.
	Me *struct {
		Withdraw bool `json:"withdraw"`
	} `json:"me,omitempty"`
	Standing struct {
		Players []struct {
			Name     string `json:"name"`
			Withdraw bool   `json:"withdraw"`
		} `json:"players"`
	} `json:"standing"`
}

// Joined reports whether username is in the arena (and not withdrawn):
// from "me" when the token's account is asking, else the first standings
// page.
func (d *ArenaDetails) Joined(username string) bool {
	if d.Me != nil {
		return !d.Me.Withdraw
	}
	for _, p := range d.Standing.Players {
		if username != "" && strings.EqualFold(p.Name, username) {
			return !p.Withdraw
		}
	}
	return false
}

// Refusals lists the entry conditions the requesting account fails.
func (d *ArenaDetails) Refusals() []string {
	var out []string
	if d.Verdicts == nil {
		return nil
	}
	for _, v := range d.Verdicts.List {
		if v.Verdict != "ok" {
			out = append(out, v.Condition)
		}
	}
	return out
}

// ArenaInfo fetches an arena's details as the bot's account sees them.
func (c *Client) ArenaInfo(ctx context.Context, id string) (*ArenaDetails, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var d ArenaDetails
	if err := c.do(ctx, http.MethodGet, "api/tournament/"+url.PathEscape(id), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (a *Arena) Starts() time.Time   { return time.UnixMilli(a.StartsAt) }
func (a *Arena) Finishes() time.Time { return time.UnixMilli(a.FinishesAt) }

// Team is a lichess team as /api/team/of lists it.
type Team struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UserTeams lists the teams username is a member of.
func (c *Client) UserTeams(ctx context.Context, username string) ([]Team, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out []Team
	err := c.do(ctx, http.MethodGet, "api/team/of/"+url.PathEscape(username), nil, &out)
	return out, err
}

// JoinTeam joins a team, or asks to when the team reviews requests. message
// goes to the team's leaders with such a request; password is the entry
// code of a team that has one. Needs a token with the team:write scope.
func (c *Client) JoinTeam(ctx context.Context, teamID, message, password string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	form := url.Values{}
	if message != "" {
		form.Set("message", message)
	}
	if password != "" {
		form.Set("password", password)
	}
	// Not under /api, unlike the other team endpoints; without the Accept
	// header lichess answers with the team's web page.
	return c.doAccept(ctx, http.MethodPost, "team/"+url.PathEscape(teamID)+"/join", form, nil, "application/json")
}

// TeamArenas lists a team's Arena tournaments, newest start first.
func (c *Client) TeamArenas(ctx context.Context, teamID string, max int) ([]Arena, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out []Arena
	path := fmt.Sprintf("api/team/%s/arena?max=%d", url.PathEscape(teamID), max)
	err := c.Stream(ctx, path, 20*time.Second, func(line []byte) error {
		if line == nil {
			return nil
		}
		var a Arena
		if err := json.Unmarshal(line, &a); err == nil && a.ID != "" {
			out = append(out, a)
		}
		return nil
	})
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return out, err
}

// JoinArena joins (or unpauses) an Arena tournament. team is required for
// team battles. pairMeAsap asks to be paired at once in a started arena.
// Needs a token with the tournament:write scope.
func (c *Client) JoinArena(ctx context.Context, id, team string, pairMeAsap bool) error {
	form := url.Values{}
	if team != "" {
		form.Set("team", team)
	}
	if pairMeAsap {
		form.Set("pairMeAsap", "true")
	}
	return c.do(ctx, http.MethodPost, "api/tournament/"+url.PathEscape(id)+"/join", form, nil)
}

// WithdrawArena leaves a future arena or pauses in a running one.
func (c *Client) WithdrawArena(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, "api/tournament/"+url.PathEscape(id)+"/withdraw", url.Values{}, nil)
}
