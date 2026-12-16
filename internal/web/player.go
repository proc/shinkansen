package web

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/bot"
	"shinkansen/internal/lichess"
)

// playerCache keeps profiles for a moment, so that moving the mouse over
// names does not cost a request to lichess each time.
type playerCache struct {
	mu sync.Mutex
	m  map[string]cachedPlayer // site and lowercase name
}

type cachedPlayer struct {
	p  *lichess.Profile
	at time.Time
}

const (
	playerTTL      = time.Minute
	playerCacheMax = 500
)

func (c *playerCache) get(key string) *lichess.Profile {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[key]; ok && time.Since(e.at) < playerTTL {
		return e.p
	}
	return nil
}

func (c *playerCache) put(key string, p *lichess.Profile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= playerCacheMax {
		c.m = map[string]cachedPlayer{}
	}
	c.m[key] = cachedPlayer{p, time.Now()}
}

var playerName = regexp.MustCompile(`^[A-Za-z0-9_-]{2,30}$`)

// handlePlayer serves the public profile of a player on the bot's site.
func (s *Server) handlePlayer(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	name := r.PathValue("name")
	if !playerName.MatchString(name) {
		writeErr(w, http.StatusBadRequest, errors.New("not a player name"))
		return
	}
	client := b.Client()
	key := client.BaseURL() + strings.ToLower(name)
	if p := s.players.get(key); p != nil {
		writeJSON(w, http.StatusOK, p)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	p, err := client.Profile(ctx, name)
	if err != nil {
		code := http.StatusBadGateway
		var he *lichess.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			code, err = http.StatusNotFound, errors.New("no such player")
		}
		writeErr(w, code, err)
		return
	}
	s.players.put(key, p)
	writeJSON(w, http.StatusOK, p)
}
