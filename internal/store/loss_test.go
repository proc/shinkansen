package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shinkansen/internal/bot"
)

func TestLossReportRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &bot.LossReport{GameID: "abcd1234", Result: "loss", Status: "mate", EndedAt: time.Now(), Diagnosis: bot.Diagnosis{Termination: "checkmated"}}
	path, err := s.SaveLossReport("mybot", r)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != s.LossDir("mybot") {
		t.Errorf("saved at %s", path)
	}
	b, err := s.LoadLossReport("mybot", "abcd1234")
	if err != nil {
		t.Fatal(err)
	}
	var got bot.LossReport
	if json.Unmarshal(b, &got) != nil || got.Status != "mate" {
		t.Errorf("loaded %s", b)
	}
	l, _ := s.LossSummaries("mybot", 10)
	if len(l) != 1 || l[0].Termination != "checkmated" {
		t.Errorf("summaries %+v", l)
	}
	if _, err := os.Stat(filepath.Join(s.LossDir("mybot"), "index.jsonl")); err != nil {
		t.Error(err)
	}
	if _, err := s.LoadLossReport("mybot", "../x"); err == nil {
		t.Error("path traversal accepted")
	}
	if _, err := s.SaveLossReport("mybot", &bot.LossReport{GameID: "../../etc"}); err == nil {
		t.Error("bad game id accepted")
	}
}

// A game recorded again (with its rating change) appears once, updated, in
// its original place.
func TestHistoryKeepsLatestRecordPerGame(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	diff := -7
	for _, r := range []bot.GameRecord{
		{ID: "g1", Result: "loss", Rated: true},
		{ID: "g2", Result: "win"},
		{ID: "g1", Result: "loss", Rated: true, Rating: 1500, RatingDiff: &diff},
	} {
		if err := s.AppendHistory("b", r); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.LoadHistory("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h[0].ID != "g2" || h[1].ID != "g1" || h[1].RatingDiff == nil || *h[1].RatingDiff != -7 || h[1].Rating != 1500 {
		t.Errorf("history %+v", h)
	}
}
