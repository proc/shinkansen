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
