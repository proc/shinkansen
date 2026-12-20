package bot

import (
	"testing"
	"time"

	"shinkansen/internal/engine"
)

// Between a search starting and its first telemetry line the engine has no
// search rows: the card must keep the last ones rather than blank them.
func TestTelemetryViewKeepsRowsBetweenSearches(t *testing.T) {
	prev := telemetryView(&engine.Telemetry{
		Enabled:      true,
		ThreadDepths: []int{20, 19},
		Root:         []engine.RootMove{{Move: "e2e4", Effort: 0.7}},
		Time:         &engine.TimeBudget{Soft: 900, Hard: 2700},
	}, nil, nil, nil)
	if prev == nil || len(prev.Root) != 1 || prev.Root[0].Effort != 70 {
		t.Fatalf("view = %+v", prev)
	}
	v := telemetryView(&engine.Telemetry{Enabled: true, SyzygyPieces: 6}, nil, nil, prev)
	if v == nil || !v.Enabled || v.SyzygyPieces != 6 || len(v.ThreadDepths) != 2 || len(v.Root) != 1 || v.Time == nil {
		t.Fatalf("rows dropped between searches: %+v", v)
	}
	// An engine with telemetry on still gets a view with nothing to show yet.
	if v := telemetryView(&engine.Telemetry{Enabled: true}, nil, nil, nil); v == nil || !v.Enabled {
		t.Fatalf("enabled telemetry gave %+v", v)
	}
	if v := telemetryView(&engine.Telemetry{}, nil, nil, nil); v != nil {
		t.Fatalf("no telemetry gave %+v", v)
	}
}

// The view says how old the clock times are, so the panel counts down from
// when lichess reported them rather than from its last refresh.
func TestGameViewClockAge(t *testing.T) {
	g := &gameRunner{}
	g.view_.WTime = 60000
	g.view_.clockAt = time.Now().Add(-1500 * time.Millisecond)
	if age := g.view().ClockAge; age < 1500 || age > 3000 {
		t.Fatalf("clock age %d ms, want about 1500", age)
	}
	if (&gameRunner{}).view().ClockAge != 0 {
		t.Fatal("clock age without a report")
	}
}

// Engines send depth and nodes before a search's first score: the eval must
// stay up until there is a new one, then give way to it.
func TestEvalKeptUntilNextScore(t *testing.T) {
	last := statsFrom(engine.Info{Depth: 24, Nodes: 9000, Score: &engine.Score{CP: 35}, PV: []string{"e2e4"}}, "idle", nil, nil)
	early := statsFrom(engine.Info{Depth: 1, Nodes: 20}, "thinking", nil, nil)
	early.keepEval(last)
	if early.Eval == "" || early.Eval != last.Eval || early.Depth != 24 || len(early.PV) != 1 {
		t.Fatalf("eval dropped before the first score: %+v", early)
	}
	if early.Mode != "thinking" || early.Nodes != 20 {
		t.Fatalf("the new search's own figures were lost: %+v", early)
	}
	next := statsFrom(engine.Info{Depth: 2, Nodes: 50, Score: &engine.Score{CP: -10}}, "thinking", nil, nil)
	want := next.Eval
	next.keepEval(early)
	if next.Eval != want || next.Depth != 2 {
		t.Fatalf("a new score was overridden: %+v", next)
	}
	first := statsFrom(engine.Info{Depth: 1}, "thinking", nil, nil)
	first.keepEval(nil)
	if first.Eval != "" || first.Depth != 1 {
		t.Fatalf("eval from nowhere: %+v", first)
	}
}
