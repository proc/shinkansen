package bot

import (
	"encoding/json"
	"testing"

	"shinkansen/internal/lichess"
)

func TestGameTimeControl(t *testing.T) {
	cases := map[string]string{
		`{"clock":{"initial":180000,"increment":2000}}`: "3+2",
		`{"clock":{"initial":30000,"increment":0}}`:     "½+0",
		`{"daysPerTurn":1}`:                             "1 day",
		`{"daysPerTurn":3}`:                             "3 days",
		`{}`:                                            "unlimited",
	}
	for in, want := range cases {
		var gf lichess.GameFull
		if err := json.Unmarshal([]byte(in), &gf); err != nil {
			t.Fatal(err)
		}
		if got := gameTimeControl(&gf); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}
