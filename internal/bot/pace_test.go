package bot

import (
	"context"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

func TestMovePacing(t *testing.T) {
	g := newGameRunner(New("b", config.Default(), NewHub()), "g1")
	g.full = &lichess.GameFull{Speed: "bullet"}
	cfg := &config.Config{MovePacing: 200}

	// Fast moves and a single slow one do not turn pacing on.
	g.notePaceHold(10, 30*time.Millisecond)
	g.notePaceHold(12, 400*time.Millisecond)
	g.notePaceHold(14, 30*time.Millisecond)
	if g.pace {
		t.Fatal("paced after one held move")
	}
	// Held moves early in the game do not count.
	g.notePaceHold(2, 400*time.Millisecond)
	g.notePaceHold(3, 400*time.Millisecond)
	if g.pace {
		t.Fatal("paced on opening moves")
	}
	start := time.Now()
	g.paceMove(context.Background(), cfg)
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("waited before pacing was on")
	}

	g.notePaceHold(20, 250*time.Millisecond)
	g.notePaceHold(22, 250*time.Millisecond)
	if !g.pace {
		t.Fatal("not paced after two held moves")
	}
	start = time.Now()
	g.paceMove(context.Background(), cfg)
	if d := time.Since(start); d < 150*time.Millisecond || d > 270*time.Millisecond {
		t.Fatalf("paced wait %v, want about 170ms (200 less the 30ms round trip)", d)
	}
	// Already past the interval: no wait.
	g.moveBack = time.Now().Add(-time.Second)
	start = time.Now()
	g.paceMove(context.Background(), cfg)
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("waited past the interval")
	}
	// Off when 0.
	g.moveBack = time.Now()
	start = time.Now()
	g.paceMove(context.Background(), &config.Config{})
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("waited with pacing off")
	}

	// Moves on the grid keep pacing on; a few seconds of slower play end it,
	// and it takes two held moves in a row to start again.
	for i := 0; i < 20; i++ {
		g.moveBack = time.Now().Add(-335 * time.Millisecond)
		g.notePaceHold(30+2*i, 25*time.Millisecond)
	}
	if !g.pace {
		t.Fatal("pacing ended while moves stayed on the grid")
	}
	g.moveBack = time.Now().Add(-4 * time.Second)
	g.notePaceHold(80, 25*time.Millisecond)
	if g.pace {
		t.Fatal("still paced after the allowance refilled")
	}
	g.notePaceHold(82, 250*time.Millisecond)
	if g.pace {
		t.Fatal("paced again after one held move")
	}
	g.notePaceHold(84, 250*time.Millisecond)
	if !g.pace {
		t.Fatal("not paced again after two held moves")
	}
}

// From a server far from lichess every move request takes long: that is not a
// hold (all 108 games on such a server were paced, up to 12 s of a 30 s game).
func TestMovePacingFarServer(t *testing.T) {
	g := newGameRunner(New("b", config.Default(), NewHub()), "g1")
	g.full = &lichess.GameFull{Speed: "bullet"}
	for i, ms := range []int{158, 179, 159, 158, 158, 160, 156, 246, 158, 163, 209, 167, 158} {
		g.notePaceHold(1+2*i, time.Duration(ms)*time.Millisecond)
		if g.pace {
			t.Fatalf("paced by the plain round trip (move %d)", i+1)
		}
	}
	// Real holds on top of it still count.
	g.notePaceHold(31, 300*time.Millisecond)
	g.notePaceHold(33, 300*time.Millisecond)
	if !g.pace {
		t.Fatal("not paced after two held moves")
	}
	// The wait allows for the round trip: 310 ms apart at lichess's end.
	start := time.Now()
	g.paceMove(context.Background(), &config.Config{MovePacing: 310})
	if d := time.Since(start); d < 130*time.Millisecond || d > 260*time.Millisecond {
		t.Fatalf("paced wait %v, want about 154ms", d)
	}
}
