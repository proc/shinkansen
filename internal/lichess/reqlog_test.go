package lichess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequestLogRecordsMovePosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "secret")
	c.SetLabel("botA")
	from := time.Now()
	if err := c.MakeMove(context.Background(), "g1", "e2e4", true); err != nil {
		t.Fatal(err)
	}
	got := RequestsBetween(from, time.Now(), 0)
	if len(got) != 1 {
		t.Fatalf("got %d requests, want 1", len(got))
	}
	r := got[0]
	if r.Bot != "botA" || r.Method != "POST" || r.Status != 200 {
		t.Fatalf("bad entry %+v", r)
	}
	if want := "/api/bot/game/g1/move/e2e4?offeringDraw=true"; len(r.URL) < len(want) || r.URL[len(r.URL)-len(want):] != want {
		t.Fatalf("url %q", r.URL)
	}
	if got := RequestsBetween(time.Now().Add(time.Hour), time.Now().Add(2*time.Hour), 0); len(got) != 0 {
		t.Fatalf("window filter: got %d", len(got))
	}
}

func TestRequestLogKeepsLatest(t *testing.T) {
	base := time.Now().Add(-time.Minute)
	for i := 0; i < reqLogSize+10; i++ {
		logRequest(APIRequest{URL: "x", Start: base.Add(time.Duration(i) * time.Microsecond)})
	}
	got := RequestsBetween(base, base.Add(time.Second), 5)
	if len(got) != 5 || !got[4].Start.Equal(base.Add(time.Duration(reqLogSize+9)*time.Microsecond)) {
		t.Fatalf("got %d, last %v", len(got), got[len(got)-1].Start)
	}
}
