package bot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"shinkansen/internal/lichess"
)

func h2hRunner(t *testing.T, mux *http.ServeMux) (*gameRunner, *lichess.Client) {
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	g := chatTestRunner(t)
	return g, lichess.New(srv.URL, "tok")
}

func TestLoadH2H(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/crosstable/me/rival", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("matchup") != "true" {
			t.Error("matchup not asked for")
		}
		_, _ = w.Write([]byte(`{"users":{"me":314.5,"rival":297.5},"nbGames":612,"matchup":{"users":{"me":1.5,"rival":0.5},"nbGames":2}}`))
	})
	mux.HandleFunc("GET /api/games/user/me", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("vs") != "rival" || r.Header.Get("Accept") != "application/x-ndjson" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		const us, them = `{"user":{"id":"me"}}`, `{"user":{"id":"rival"}}`
		_, _ = w.Write([]byte(`{"id":"n4","status":"aborted","players":{"white":` + us + `,"black":` + them + `}}
{"id":"n3","status":"draw","players":{"white":` + us + `,"black":` + them + `}}
{"id":"n2","status":"mate","winner":"black","players":{"white":` + them + `,"black":` + us + `}}
{"id":"n1","status":"resign","winner":"black","players":{"white":` + us + `,"black":` + them + `}}
`))
	})
	g, client := h2hRunner(t, mux)
	g.loadH2H(context.Background(), client, "me", lichess.Player{ID: "rival", Name: "Rival"})
	want := &HeadToHead{
		Games: []H2HGame{{"n1", "loss"}, {"n2", "win"}, {"n3", "draw"}},
		Score: &H2HScore{314.5, 297.5}, Match: &H2HScore{1.5, 0.5},
	}
	if got := g.view().H2H; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// Without lichess's answers the games come from our own records.
func TestLoadH2HFromRecords(t *testing.T) {
	g, client := h2hRunner(t, http.NewServeMux())
	g.loadH2H(context.Background(), client, "me", lichess.Player{ID: "rival", Name: "Rival"})
	want := &HeadToHead{Games: []H2HGame{{"b", "draw"}, {"a", "win"}}}
	if got := g.view().H2H; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}
