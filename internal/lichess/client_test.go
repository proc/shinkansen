package lichess

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPlayerNames(t *testing.T) {
	bot := Player{Name: "Apx_Engine", Title: "BOT"}
	if got := bot.PlainName(); got != "Apx_Engine" {
		t.Errorf("PlainName = %q, want the name without the title", got)
	}
	if got := bot.DisplayName(); got != "BOT Apx_Engine" {
		t.Errorf("DisplayName = %q", got)
	}
	ai := Player{AILevel: 5}
	if ai.PlainName() != "AI level 5" || ai.DisplayName() != "AI level 5" {
		t.Errorf("AI names: %q %q", ai.PlainName(), ai.DisplayName())
	}
}

func TestVariantAcceptsKeyOrObject(t *testing.T) {
	var a, b Variant
	if err := json.Unmarshal([]byte(`"atomic"`), &a); err != nil || a.Key != "atomic" {
		t.Fatalf("string form: %+v %v", a, err)
	}
	if err := json.Unmarshal([]byte(`{"key":"standard","name":"Standard"}`), &b); err != nil || b.Key != "standard" || b.Name != "Standard" {
		t.Fatalf("object form: %+v %v", b, err)
	}
}

// A 429 on one challenge blocks challenges to every opponent until the
// back-off ends, but only for this client (account).
func TestChallengeRateLimitIsPerAccount(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":"Too many requests","ratelimit":{"key":"bot.challenge","seconds":90}}`))
	}))
	defer srv.Close()
	a := New(srv.URL, "a")
	before := time.Now()
	if _, err := a.CreateChallenge(context.Background(), ChallengeRequest{Username: "x"}); err == nil {
		t.Fatal("want error on 429")
	}
	until := a.ChallengeLimitedUntil()
	if d := until.Sub(before); d < 89*time.Second || d > 91*time.Second {
		t.Fatalf("limited for %v, want ~90s", d)
	}
	if _, err := a.CreateChallenge(context.Background(), ChallengeRequest{Username: "y"}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("challenging another bot: err = %v, want ErrRateLimited", err)
	}
	if hits != 1 {
		t.Fatalf("server hit %d times, want 1", hits)
	}
	b := New(srv.URL, "b")
	if !b.ChallengeLimitedUntil().IsZero() {
		t.Fatal("another account's client must not be limited")
	}
}

// A 429 backs off the kind of request it answered. Chat and moves of a game
// must not share a key: a limit on chat would stop moves.
func TestEndpointKeySeparatesGameActions(t *testing.T) {
	for path, want := range map[string]string{
		"api/bot/game/abcd1234/chat":                        "api/bot/game/chat",
		"api/bot/game/abcd1234/move/e2e4":                   "api/bot/game/move",
		"api/bot/game/abcd1234/move/e2e4?offeringDraw=true": "api/bot/game/move",
		"api/bot/game/abcd1234/draw/yes":                    "api/bot/game/draw",
		"api/bot/game/stream/abcd1234":                      "api/bot/game",
		"api/challenge/abcd1234/accept":                     "api/challenge/abcd1234",
		"/api/account":                                      "api/account",
		"api/team/t/arena?max=20":                           "api/team/t",
	} {
		if got := endpointKey(path); got != want {
			t.Errorf("endpointKey(%q) = %q, want %q", path, got, want)
		}
	}
}

// A stream whose request is never answered is given up after the idle time:
// the stream client has no timeout of its own.
func TestStreamGivesUpWhenNoAnswerComes(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := New(srv.URL, "t")
	start := time.Now()
	err := c.Stream(context.Background(), "api/stream/event", 300*time.Millisecond, func([]byte) error { return nil })
	if !errors.Is(err, ErrStreamIdle) {
		t.Fatalf("err = %v, want ErrStreamIdle", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("gave up after %v", d)
	}
}

// A 429 for one game export holds back the export of any other game.
func TestExportRateLimitIsShared(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := New(srv.URL, "t")
	if _, err := c.ExportPGN(context.Background(), "game0001"); err == nil {
		t.Fatal("want an error on 429")
	}
	if _, err := c.ExportGameJSON(context.Background(), "game0002"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("second export: err = %v, want ErrRateLimited", err)
	}
	if hits != 1 {
		t.Fatalf("server hit %d times, want 1", hits)
	}
	if endpointKey("api/bot/game/abcd1234/move/e2e4") == endpointKey("game/export/abcd1234") {
		t.Fatal("exports share a key with moves")
	}
}

// A ticket given back unsent stood for no request: the next one is not
// spaced after it.
func TestUnsentTicketIsNotARequest(t *testing.T) {
	c := New("http://unsent-ticket.test", "t")
	g := c.gate
	g.mu.Lock()
	last := g.last
	g.mu.Unlock()
	turn, err := c.MoveTurn(context.Background(), Turn{Clock: time.Minute, Spacing: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	turn.Done()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.last.Equal(last) {
		t.Error("an unsent ticket moved the time of the last request")
	}
	if len(g.inflight) != 0 {
		t.Errorf("%d tickets still out", len(g.inflight))
	}
}
