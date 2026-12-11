package bot

import "sort"

const (
	// Moves remembered, and how many it takes before there is an estimate.
	lagSamples    = 15
	lagMinSamples = 3
	// A move counts for at most this many times the median: a single slow
	// move should not set the pace, but sustained lag should be learned fast.
	lagSpikeCap = 3.0
	// Plies played before measuring: clocks start only after both sides have
	// moved and lichess's first moves are slow on its end too.
	lagSkipPlies = 6
	// Samples are clamped to this (ms); anything larger is a stall, not lag.
	lagMaxSample = 5000
)

// lagProbe is the clock lichess should show after our move if moving cost
// nothing beyond the time we took.
type lagProbe struct {
	plies    int   // ply count once our move is in
	expected int64 // ms
}

// lagMeter keeps what our recent moves cost beyond our own thinking.
type lagMeter struct {
	samples []float64
}

func (m *lagMeter) add(ms int64) {
	ms = min(max(ms, 0), lagMaxSample)
	if len(m.samples) == lagSamples {
		m.samples = m.samples[1:]
	}
	m.samples = append(m.samples, float64(ms))
}

func (m *lagMeter) count() int { return len(m.samples) }

// estimate is the mean of the recent samples with each one capped at
// lagSpikeCap times their median, in ms; 0 until there are enough of them.
func (m *lagMeter) estimate() int64 {
	if len(m.samples) < lagMinSamples {
		return 0
	}
	v := append([]float64(nil), m.samples...)
	sort.Float64s(v)
	mid := len(v) / 2
	median := v[mid]
	if len(v)%2 == 0 {
		median = (v[mid-1] + v[mid]) / 2
	}
	sum := 0.0
	for _, x := range v {
		sum += min(x, lagSpikeCap*median)
	}
	return int64(sum / float64(len(v)))
}
