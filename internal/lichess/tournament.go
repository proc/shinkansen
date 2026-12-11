package lichess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

func (a *Arena) Starts() time.Time   { return time.UnixMilli(a.StartsAt) }
func (a *Arena) Finishes() time.Time { return time.UnixMilli(a.FinishesAt) }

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
