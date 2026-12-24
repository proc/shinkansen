package lichess

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// Score is the points two players (by lowercase id) made against each other.
type Score struct {
	Users   map[string]float64 `json:"users"`
	NbGames int                `json:"nbGames"`
}

// Crosstable is two players' lifetime score and, while they are playing
// each other, that of the match they are in.
type Crosstable struct {
	Score
	Matchup *Score `json:"matchup"`
}

func (c *Client) Crosstable(ctx context.Context, user1, user2 string) (*Crosstable, error) {
	var t Crosstable
	err := c.do(ctx, http.MethodGet, "api/crosstable/"+url.PathEscape(user1)+"/"+url.PathEscape(user2)+"?matchup=true", nil, &t)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// PastGame is what the list of a user's games says about one of them.
type PastGame struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Winner  string `json:"winner"` // white|black, empty without one
	Players struct {
		White struct {
			User User `json:"user"`
		} `json:"white"`
		Black struct {
			User User `json:"user"`
		} `json:"black"`
	} `json:"players"`
}

// GamesBetween returns user's last finished games against vs, newest first.
// Lichess answers 404 without a valid token.
func (c *Client) GamesBetween(ctx context.Context, user, vs string, n int) ([]PastGame, error) {
	const key = "api/games/user"
	if err := c.checkLimit(key); err != nil {
		return nil, err
	}
	q := url.Values{"vs": {vs}, "max": {strconv.Itoa(n)}, "moves": {"false"}, "tags": {"false"}}
	req, err := c.newRequest(ctx, http.MethodGet, c.base+key+"/"+url.PathEscape(user)+"?"+q.Encode(), nil, true)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/x-ndjson")
	// Through the queue like every other /api request, and behind moves.
	turn, err := c.turn(Background(ctx), key)
	if err != nil {
		return nil, err
	}
	if turn != nil {
		turn.cacheable = true
	}
	resp, err := c.http.Do(req)
	turn.done(err == nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		d := retryAfter(resp.Header, b)
		c.setLimit(key, d)
		return nil, &HTTPError{Status: resp.StatusCode, Body: string(b), Path: key, RetryAfter: d}
	}
	if resp.StatusCode >= 300 {
		return nil, &HTTPError{Status: resp.StatusCode, Body: string(b), Path: key}
	}
	if err != nil {
		return nil, err
	}
	var games []PastGame
	for dec := json.NewDecoder(bytes.NewReader(b)); ; {
		var g PastGame
		if err := dec.Decode(&g); err == io.EOF {
			return games, nil
		} else if err != nil {
			return nil, fmt.Errorf("games between players: %w", err)
		}
		games = append(games, g)
	}
}
