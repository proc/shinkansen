package lichess

import (
	"context"
	"net/http"
	"net/url"
)

// Profile is what a player's public page says about them.
type Profile struct {
	ID           string          `json:"id"`
	Username     string          `json:"username"`
	Title        string          `json:"title,omitempty"`
	Disabled     bool            `json:"disabled,omitempty"`
	TOSViolation bool            `json:"tosViolation,omitempty"`
	Perfs        map[string]Perf `json:"perfs"`
	CreatedAt    int64           `json:"createdAt,omitempty"` // ms
	PlayTime     struct {
		Total int64 `json:"total"` // seconds
	} `json:"playTime"`
	Count struct {
		All   int `json:"all"`
		Rated int `json:"rated"`
	} `json:"count"`
	Playing string `json:"playing,omitempty"` // URL of the game being played
	Online  bool   `json:"online"`
}

// Profile reads a player's public profile and whether they are online.
func (c *Client) Profile(ctx context.Context, name string) (*Profile, error) {
	var p Profile
	if err := c.do(ctx, http.MethodGet, "api/user/"+url.PathEscape(name), nil, &p); err != nil {
		return nil, err
	}
	// The profile does not say who is online. Without an answer, playing does.
	var st []struct {
		Online bool `json:"online"`
	}
	if c.do(ctx, http.MethodGet, "api/users/status?ids="+url.QueryEscape(name), nil, &st) == nil && len(st) == 1 {
		p.Online = st[0].Online
	}
	p.Online = p.Online || p.Playing != ""
	return &p, nil
}
