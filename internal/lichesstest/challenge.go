package lichesstest

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Challenge is a challenge between two accounts.
type Challenge struct {
	ID               string
	Challenger, Dest *Account
	Opts             GameOpts // the game it becomes; White and Black are set on accept
	Variant          string   // "standard" by default
	Color            string   // the challenger's: white, black or random

	s             *Server
	status        string // created, accepted, declined, canceled
	declineReason string
	game          *Game
}

func (c *Challenge) json() map[string]any {
	who := func(a *Account) map[string]any {
		m := map[string]any{"id": a.ID, "name": a.Name, "rating": a.Rating, "online": true}
		if a.Title != "" {
			m["title"] = a.Title
		}
		return m
	}
	g := &Game{opts: c.Opts}
	tc := map[string]any{"type": "unlimited"}
	if g.hasClock() {
		lim, inc := int(c.Opts.Initial.Seconds()), int(c.Opts.Increment.Seconds())
		tc = map[string]any{"type": "clock", "limit": lim, "increment": inc, "show": strconv.Itoa(lim/60) + "+" + strconv.Itoa(inc)}
	}
	variant := c.Variant
	if variant == "" {
		variant = "standard"
	}
	color := c.Color
	if color == "" {
		color = "random"
	}
	m := map[string]any{
		"id": c.ID, "url": c.s.URL + c.ID, "status": c.status,
		"challenger": who(c.Challenger), "destUser": who(c.Dest),
		"variant": map[string]any{"key": variant, "name": variant},
		"rated":   c.Opts.Rated, "speed": g.speed(), "timeControl": tc, "color": color,
		"perf": map[string]any{"name": g.speed()},
	}
	if c.declineReason != "" {
		m["declineReason"], m["declineReasonKey"] = c.declineReason, c.declineReason
	}
	return m
}

// Challenge has from challenge to. Its game uses o's clock and limits.
func (s *Server) Challenge(from, to *Account, o GameOpts) *Challenge {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.challenge(from, to, o, "", "")
}

// ChallengeVariant is Challenge for a variant other than standard.
func (s *Server) ChallengeVariant(from, to *Account, o GameOpts, variant string) *Challenge {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.challenge(from, to, o, variant, "")
}

func (s *Server) challenge(from, to *Account, o GameOpts, variant, color string) *Challenge {
	c := &Challenge{ID: s.newID("ch"), Challenger: from, Dest: to, Opts: o, Variant: variant, Color: color, s: s, status: "created"}
	s.challenges[c.ID] = c
	ev := map[string]any{"type": "challenge", "challenge": c.json()}
	to.event(ev)
	from.event(ev)
	if sc := to.Script; sc != nil && sc.Challenge != "ignore" {
		time.AfterFunc(sc.Think, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if c.status != "created" {
				return
			}
			if sc.Challenge == "decline" {
				c.decline("generic")
			} else {
				c.accept()
			}
		})
	}
	return c
}

// accept starts the challenge's game. Holds s.mu.
func (c *Challenge) accept() {
	c.status = "accepted"
	o := c.Opts
	o.ID = c.ID // on lichess a game has the id of its challenge
	o.White, o.Black = c.Challenger, c.Dest
	// "random" gives the challenger white on odd challenge ids, so that
	// tests see both colours.
	if c.Color == "black" || (c.Color != "white" && c.s.nextID%2 == 0) {
		o.White, o.Black = c.Dest, c.Challenger
	}
	c.game = c.s.startGame(o)
}

func (c *Challenge) decline(reason string) {
	c.status, c.declineReason = "declined", reason
	c.Challenger.event(map[string]any{"type": "challengeDeclined", "challenge": c.json()})
}

// Status is created, accepted, declined or canceled, with the reason given
// for declining.
func (c *Challenge) Status() (status, declineReason string) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.status, c.declineReason
}

// Game is the game the challenge became, once accepted.
func (c *Challenge) Game() *Game {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.game
}

// WaitStatus waits until the challenge is no longer pending.
func (c *Challenge) WaitStatus(timeout time.Duration) (status, declineReason string) {
	c.s.t.Helper()
	for deadline := time.Now().Add(timeout); ; time.Sleep(5 * time.Millisecond) {
		if st, why := c.Status(); st != "created" {
			return st, why
		}
		if time.Now().After(deadline) {
			c.s.t.Fatalf("lichesstest: challenge %s still pending after %s", c.ID, timeout)
		}
	}
}

// Cancel withdraws the challenge, as its challenger would.
func (c *Challenge) Cancel() {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.cancel()
}

func (c *Challenge) cancel() {
	if c.status != "created" {
		return
	}
	c.status = "canceled"
	ev := map[string]any{"type": "challengeCanceled", "challenge": c.json()}
	c.Dest.event(ev)
	c.Challenger.event(ev)
}

// Challenges lists every challenge made so far, oldest first.
func (s *Server) Challenges() []*Challenge {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Challenge, 0, len(s.challenges))
	for _, c := range s.challenges {
		out = append(out, c)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].ID < out[j-1].ID; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func (s *Server) challengeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/challenge", func(w http.ResponseWriter, r *http.Request) {
		a := account(r)
		in, out := []any{}, []any{}
		s.mu.Lock()
		for _, c := range s.challenges {
			if c.status != "created" {
				continue
			}
			if c.Dest == a {
				in = append(in, c.json())
			} else if c.Challenger == a {
				out = append(out, c.json())
			}
		}
		s.mu.Unlock()
		writeJSON(w, 200, map[string]any{"in": in, "out": out})
	})
	mux.HandleFunc("POST /api/challenge/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a := account(r)
		s.mu.Lock()
		defer s.mu.Unlock()
		c := s.challenges[r.PathValue("id")]
		if c == nil || c.status != "created" {
			writeJSON(w, 404, map[string]any{"error": "No such challenge"})
			return
		}
		switch action := r.PathValue("action"); {
		case action == "accept" && c.Dest == a:
			c.accept()
		case action == "decline" && c.Dest == a:
			reason := r.Form.Get("reason")
			if reason == "" {
				reason = "generic"
			}
			c.decline(reason)
		case action == "cancel" && c.Challenger == a:
			c.cancel()
		default:
			writeJSON(w, 404, map[string]any{"error": "No such challenge"})
			return
		}
		ok(w)
	})
	mux.HandleFunc("POST /api/challenge/{user}", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		a := account(r)
		s.mu.Lock()
		defer s.mu.Unlock()
		to := s.byID[strings.ToLower(r.PathValue("user"))]
		if to == nil {
			writeJSON(w, 404, map[string]any{"error": "No such user"})
			return
		}
		sec := func(k string) time.Duration {
			n, _ := strconv.Atoi(r.Form.Get(k))
			return time.Duration(n) * time.Second
		}
		o := GameOpts{Initial: sec("clock.limit"), Increment: sec("clock.increment"), Rated: r.Form.Get("rated") == "true"}
		variant := r.Form.Get("variant")
		if variant == "standard" {
			variant = ""
		}
		c := s.challenge(a, to, o, variant, r.Form.Get("color"))
		writeJSON(w, 200, c.json())
	})
}
