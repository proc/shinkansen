package bot

import (
	"strings"
	"testing"
	"time"
)

func TestLagMeter(t *testing.T) {
	var m lagMeter
	m.add(300)
	m.add(320)
	if m.estimate() != 0 {
		t.Fatalf("estimate before enough samples = %d", m.estimate())
	}
	m.add(280)
	if got := m.estimate(); got != 300 {
		t.Fatalf("estimate = %d, want 300", got)
	}
	// A single stall is capped at 3x the median.
	m.add(5000)
	if got := m.estimate(); got > 600 {
		t.Fatalf("spike moved estimate to %d", got)
	}
	// Negative samples (lichess lag compensation) count as zero.
	m.add(-200)
	if m.samples[len(m.samples)-1] != 0 {
		t.Fatal("negative sample not clamped")
	}
	for i := 0; i < 40; i++ {
		m.add(100)
	}
	if m.count() != lagSamples || m.estimate() != 100 {
		t.Fatalf("window: count %d estimate %d", m.count(), m.estimate())
	}
}

func TestSlowMoveReport(t *testing.T) {
	p := &lagProbe{prep: 20 * time.Millisecond, search: 400 * time.Millisecond, send: 150 * time.Millisecond}
	if msg := p.slowMoveReport(300); msg != "" {
		t.Fatalf("ordinary move reported: %s", msg)
	}
	if msg := p.slowMoveReport(4200); !strings.Contains(msg, "4200 ms more") {
		t.Fatalf("lag not reported: %q", msg)
	}
	p.prep = 800 * time.Millisecond
	if msg := p.slowMoveReport(0); !strings.Contains(msg, "800 ms before searching") {
		t.Fatalf("slow prep not reported: %q", msg)
	}
}
