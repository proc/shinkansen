package bot

import (
	"fmt"
	"sort"
	"time"
)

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
	// Where our side of the move's time went, for slowMoveReport.
	prep, search, other, send time.Duration
}

// Thresholds above which a move's costs are logged.
const (
	slowLag  = 1000 * time.Millisecond // clock lost beyond what we timed
	slowPrep = 300 * time.Millisecond  // state in to search start
	slowSend = 1000 * time.Millisecond // move POST round trip
)

// slowMoveReport explains a move that cost the clock much more than
// expected, or "" when nothing stands out. lag is in ms.
func (p *lagProbe) slowMoveReport(lag int64) string {
	if time.Duration(lag)*time.Millisecond < slowLag && p.prep < slowPrep && p.send < slowSend {
		return ""
	}
	ms := func(d time.Duration) int64 { return d.Milliseconds() }
	return fmt.Sprintf("Slow move: %d ms before searching, %d ms searching, %d ms other, %d ms sending; the lichess clock took %d ms more than that (network or lichess)",
		ms(p.prep), ms(p.search), ms(p.other), ms(p.send), max(lag, 0))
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

// LagSample is one move's lag, for the panel's latency readout.
type LagSample struct {
	Time   time.Time `json:"t"`
	Bot    string    `json:"bot"`
	Game   string    `json:"game"`
	LagMs  int64     `json:"lag_ms"`  // clock lost beyond what the bot timed
	SendMs int64     `json:"send_ms"` // move POST round trip
}

// lagHistory is the bot's most recent samples, across games.
const lagHistory = 200

func (b *Bot) addLagSample(s LagSample) {
	b.lagMu.Lock()
	defer b.lagMu.Unlock()
	if len(b.lagSamples) >= lagHistory {
		b.lagSamples = append(b.lagSamples[:0], b.lagSamples[len(b.lagSamples)-lagHistory+1:]...)
	}
	b.lagSamples = append(b.lagSamples, s)
}

// LagSamples returns a copy of the bot's recent samples, oldest first.
func (b *Bot) LagSamples() []LagSample {
	b.lagMu.Lock()
	defer b.lagMu.Unlock()
	return append([]LagSample(nil), b.lagSamples...)
}
