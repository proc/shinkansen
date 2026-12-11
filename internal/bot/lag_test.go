package bot

import "testing"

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
