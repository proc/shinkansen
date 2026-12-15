package bot

import "testing"

type chStatsMem struct{ saved []ChallengeStats }

func (m *chStatsMem) SaveChallengeStats(_ string, s ChallengeStats) error {
	m.saved = append(m.saved, s)
	return nil
}
func (m *chStatsMem) LoadChallengeStats(string) (ChallengeStats, error) { return ChallengeStats{}, nil }

func TestChallengeStats(t *testing.T) {
	mem := &chStatsMem{}
	b := New("t", nil, nil)
	b.lossSaver = mem
	b.LoadChallengeStats(ChallengeStats{Sent: 10, Matchmaking: 4, Accepted: 3, Declined: 5})

	b.mu.Lock()
	b.countSent("a", true) // by hand, then its echo
	b.countSent("a", true)
	b.countSent("m", true)  // matchmaking: the echo came first...
	b.countSent("m", false) // ...then the reply to the request
	b.countSent("m", true)
	b.countOutcome("a", true)
	b.countOutcome("a", true) // counted once
	b.countOutcome("m", false)
	b.countOutcome("x", true) // someone else's challenge
	b.countSent("m", false)   // late duplicate after the answer
	b.mu.Unlock()

	want := ChallengeStats{Sent: 12, Matchmaking: 5, Accepted: 4, Declined: 6}
	b.mu.Lock()
	got := b.chStats
	b.mu.Unlock()
	if got != want {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
	b.flushChallengeStats()
	b.flushChallengeStats() // unchanged: not saved again
	if len(mem.saved) != 1 || mem.saved[0] != want {
		t.Fatalf("saved %+v", mem.saved)
	}
}
