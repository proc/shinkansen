package bot

import (
	"testing"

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
