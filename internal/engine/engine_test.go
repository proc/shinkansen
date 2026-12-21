package engine

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"shinkansen/internal/config"
)

func TestParseUCIOption(t *testing.T) {
	cases := map[string]Option{
		"option name Hash type spin default 16 min 1 max 33554432": {Name: "Hash", Type: "spin", Default: "16", Min: "1", Max: "33554432"},
		"option name Clear Hash type button":                       {Name: "Clear Hash", Type: "button"},
		"option name Ponder type check default false":              {Name: "Ponder", Type: "check", Default: "false"},
		"option name SyzygyPath type string default <empty>":       {Name: "SyzygyPath", Type: "string", Default: ""},
		"option name Style type combo default Normal var Solid var Normal var Risky": {
			Name: "Style", Type: "combo", Default: "Normal", Vars: []string{"Solid", "Normal", "Risky"}},
	}
	for line, want := range cases {
		got, ok := parseUCIOption(line)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got  %+v\n want %+v", line, got, want)
		}
	}
}

func TestParseXBoardOption(t *testing.T) {
	o, ok := parseXBoardOption("Hash -spin 64 1 1024")
	if !ok || o.Type != "spin" || o.Default != "64" || o.Max != "1024" {
		t.Fatalf("%+v", o)
	}
	o, _ = parseXBoardOption("Style -combo Solid /// *Normal /// Risky")
	if o.Default != "Normal" || len(o.Vars) != 3 {
		t.Fatalf("%+v", o)
	}
}

func TestGoCommand(t *testing.T) {
	got := goCommand(Limits{WTime: 1000, BTime: 2000, WInc: 10, BInc: 20}, false, []string{"e2e4"})
	if got != "go wtime 1000 btime 2000 winc 10 binc 20 searchmoves e2e4" {
		t.Fatal(got)
	}
}

func TestStockfishSearchAndPonder(t *testing.T) {
	path, err := exec.LookPath("stockfish")
	if err != nil {
		t.Skip("stockfish not installed")
	}
	e, err := New(config.EngineConfig{Protocol: "uci", Dir: filepath.Dir(path), Name: filepath.Base(path), Ponder: true,
		UCIOptions: map[string]any{"Hash": 16, "NotAnOption": 1}}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Quit()
	if len(e.Options()) == 0 {
		t.Fatal("no options detected")
	}
	if err := e.NewGame("standard"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	req := SearchRequest{WhiteToMove: true, Ponder: true, Limits: Limits{WTime: 3000, BTime: 3000, WInc: 100, BInc: 100}}
	r, err := e.Search(ctx, req)
	if err != nil || r.Move == "" || r.Info.Score == nil {
		t.Fatalf("search: %+v %v", r, err)
	}
	// Play the predicted reply to exercise ponderhit, then an unexpected one.
	if r.PonderMove != "" {
		req2 := req
		req2.Moves = []string{r.Move, r.PonderMove}
		start := time.Now()
		r2, err := e.Search(ctx, req2)
		if err != nil || r2.Move == "" {
			t.Fatalf("ponderhit search: %v", err)
		}
		t.Logf("ponderhit move %s in %s", r2.Move, time.Since(start))
	}
	req3 := req
	req3.Moves = []string{"e2e4", "a7a6"}
	r3, err := e.Search(ctx, req3)
	if err != nil || r3.Move == "" {
		t.Fatalf("ponder-miss search: %v", err)
	}
	// Cancellation must still yield a move.
	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	r4, err := e.Search(cctx, SearchRequest{WhiteToMove: true, Limits: Limits{MoveTime: 60000}})
	if err != nil || r4.Move == "" {
		t.Fatalf("cancelled search: %v", err)
	}
}

func TestListOptionsKeepsEngineOrderAndCaches(t *testing.T) {
	path, err := exec.LookPath("stockfish")
	if err != nil {
		t.Skip("stockfish not installed")
	}
	cfg := config.EngineConfig{Protocol: "uci", Name: path, UCIOptions: map[string]any{"Hash": 999}}
	l, err := ListOptions(cfg)
	if err != nil || len(l.Options) < 5 {
		t.Fatalf("%v %+v", err, l)
	}
	// Stockfish lists Debug Log File first, then Threads, Hash — not alphabetical.
	var names []string
	for _, o := range l.Options {
		names = append(names, o.Name)
		if o.Name == "Hash" && o.Default == "999" {
			t.Error("configured values leaked into defaults")
		}
	}
	if names[0] == "Clear Hash" {
		t.Errorf("options look sorted, not in engine order: %v", names[:5])
	}
	start := time.Now()
	l2, _ := ListOptions(cfg)
	if l2 != l || time.Since(start) > 50*time.Millisecond {
		t.Error("second call was not served from cache")
	}
}

func TestPonderLimits(t *testing.T) {
	req := SearchRequest{WhiteToMove: true, Lag: 300, Limits: Limits{WTime: 14000, BTime: 9000, WInc: 1000, BInc: 1000}}
	l := ponderLimits(req, 1200)
	if l.WTime != 14000-1200-300+1000 || l.BTime != 9000 {
		t.Fatalf("white: wtime %d btime %d", l.WTime, l.BTime)
	}
	// Later moves cost the lag too: only our increment is shown net of it.
	if l.WInc != 700 || l.BInc != 1000 {
		t.Fatalf("white: winc %d binc %d", l.WInc, l.BInc)
	}
	req.WhiteToMove = false
	req.Lag = 0
	if l := ponderLimits(req, 500); l.BTime != 9500 || l.WTime != 14000 {
		t.Fatalf("black: wtime %d btime %d", l.WTime, l.BTime)
	}
	// Never below 1 ms before the increment.
	req.Lag = 20000
	if l := ponderLimits(req, 0); l.BTime != 1+1000 || l.BInc != 0 {
		t.Fatalf("floor: btime %d binc %d", l.BTime, l.BInc)
	}
}

// The clock for a normal search: the 30+2 game EsperCat flagged in had
// about 1.7 s of lag a move, which the engine never saw.
func TestLiveLimits(t *testing.T) {
	req := SearchRequest{Lag: 1700, Limits: Limits{WTime: 14000, BTime: 5000, WInc: 2000, BInc: 2000, IncrementMs: 2000}}
	l := liveLimits(req, 100)
	if l.BTime != 5000-100-1700 || l.BInc != 300 || l.WTime != 14000 || l.WInc != 2000 || l.IncrementMs != 300 {
		t.Fatalf("got %+v", l)
	}
	// No lag measured yet: only the time already spent comes off.
	req.Lag = 0
	if l := liveLimits(req, 100); l.BTime != 4900 || l.BInc != 2000 {
		t.Fatalf("no lag: %+v", l)
	}
	// Fixed move time is left alone.
	req = SearchRequest{Lag: 500, Limits: Limits{MoveTime: 1000}}
	if l := liveLimits(req, 300); l != req.Limits {
		t.Fatalf("movetime: %+v", l)
	}
}

func TestParseInfoWDL(t *testing.T) {
	e := &uciEngine{}
	e.parseInfo("info depth 20 seldepth 28 multipv 1 score cp 35 wdl 120 820 60 nodes 1000 pv e2e4")
	in := e.LastInfo()
	if in.WDL == nil || *in.WDL != [3]int{120, 820, 60} || in.Score == nil || in.Score.CP != 35 {
		t.Fatalf("wdl not parsed: %+v", in)
	}
	// A bound score keeps the exact score's WDL; a garbled one is dropped.
	e.parseInfo("info depth 21 score cp 50 lowerbound wdl 200 750 50")
	e.parseInfo("info depth 22 score cp 40 wdl 1 x")
	if in := e.LastInfo(); in.WDL != nil {
		t.Fatalf("garbled wdl kept: %+v", in.WDL)
	}
}
