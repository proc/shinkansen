package engine

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// Telemetry is what an engine reports about itself beyond standard UCI info:
// from its "info string <name> telemetry {json}" lines (Esper's Telemetry
// option) and from what it says about its Syzygy tablebases.
type Telemetry struct {
	// Enabled: the engine has a Telemetry option and it is on.
	Enabled bool `json:"enabled,omitempty"`
	// Book is the book move of the current or last search (nil: it searched).
	Book *BookMove `json:"book,omitempty"`
	// BookMoves is how many book moves the engine has played this game.
	BookMoves int `json:"book_moves,omitempty"`
	// SyzygyPieces is the largest Syzygy tablebases the engine loaded
	// (0: none, or it did not say).
	SyzygyPieces int `json:"syzygy_pieces,omitempty"`
	// From the current search's latest tick/iter line.
	ThreadDepths []int       `json:"thread_depths,omitempty"`
	Root         []RootMove  `json:"root,omitempty"` // by search effort, most first
	Time         *TimeBudget `json:"time,omitempty"`
}

// BookMove is a move the engine played from its own book.
type BookMove struct {
	Move   string `json:"move"`
	Source string `json:"source"` // prep|hand|book
	Book   string `json:"book"`
}

// RootMove is one root move of a search: its share of the nodes and score.
type RootMove struct {
	Move   string  `json:"move"`
	Effort float64 `json:"effort"` // 0..1
	Score  *Score  `json:"score,omitempty"`
}

// TimeBudget is the engine's time manager for the current search, in ms.
type TimeBudget struct {
	Soft   int64 `json:"soft"`
	Hard   int64 `json:"hard"`
	Target int64 `json:"target,omitempty"`
	Fixed  bool  `json:"fixed,omitempty"`
}

// WDLReporter is implemented by engines that may send win/draw/loss
// estimates (UCI_ShowWDL). Safe from any goroutine.
type WDLReporter interface {
	ShowsWDL() bool
}

// TelemetryReporter is implemented by engines that can report Telemetry.
// Safe from any goroutine.
type TelemetryReporter interface {
	Telemetry() Telemetry
}

// telemetryLine is the JSON of one telemetry line (Esper v2/v3).
type telemetryLine struct {
	Kind    string `json:"kind"`
	Move    string `json:"move"`
	Source  string `json:"source"`
	Book    string `json:"book"`
	Threads []int  `json:"threads"`
	Root    []struct {
		M string  `json:"m"`
		E float64 `json:"e"`
		S *string `json:"s"`
	} `json:"root"`
	TM *struct {
		Soft   int64    `json:"soft"`
		Hard   int64    `json:"hard"`
		Target *float64 `json:"target"`
		Fixed  bool     `json:"fixed"`
	} `json:"tm"`
}

// telemetryJSON returns the JSON of an "info string <name> telemetry {...}"
// line, or "".
func telemetryJSON(line string) string {
	rest, ok := strings.CutPrefix(line, "info string ")
	if !ok {
		return ""
	}
	i := strings.Index(rest, " telemetry {")
	if i < 0 || strings.ContainsAny(rest[:i], " \t") {
		return ""
	}
	return rest[i+len(" telemetry "):]
}

var (
	syzygyLoaded = regexp.MustCompile(`(?i)syzygy.*?up to (\d+)[- ]?(?:man|pieces?)|up to (\d+)[- ]?man\b`)
	syzygyNone   = regexp.MustCompile(`(?i)no syzygy tablebases`)
)

// syzygyPieces reads how many pieces of Syzygy tablebases an info string says
// the engine loaded: n, true when it says so, 0, true when it says none.
func syzygyPieces(line string) (int, bool) {
	if syzygyNone.MatchString(line) {
		return 0, true
	}
	if m := syzygyLoaded.FindStringSubmatch(line); m != nil {
		s := m[1]
		if s == "" {
			s = m[2]
		}
		n, err := strconv.Atoi(s)
		return n, err == nil
	}
	return 0, false
}

// parseScoreUCI parses "cp 34" or "mate -3".
func parseScoreUCI(s string) *Score {
	f := strings.Fields(s)
	if len(f) < 2 {
		return nil
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return nil
	}
	switch f[0] {
	case "cp":
		return &Score{CP: n}
	case "mate":
		return &Score{IsMate: true, Mate: n}
	}
	return nil
}

// applyTelemetry folds one telemetry line into t; book reports whether it
// was a book move.
func applyTelemetry(t *Telemetry, js string) (book bool) {
	var l telemetryLine
	if err := json.Unmarshal([]byte(js), &l); err != nil {
		return false
	}
	switch l.Kind {
	case "book":
		t.Book = &BookMove{Move: l.Move, Source: l.Source, Book: l.Book}
		return true
	case "tick", "iter":
		if l.Threads != nil {
			t.ThreadDepths = l.Threads
		}
		if l.Root != nil {
			t.Root = t.Root[:0:0]
			for _, r := range l.Root {
				rm := RootMove{Move: r.M, Effort: r.E}
				if r.S != nil {
					rm.Score = parseScoreUCI(*r.S)
				}
				t.Root = append(t.Root, rm)
			}
		}
		if l.TM != nil {
			tb := &TimeBudget{Soft: l.TM.Soft, Hard: l.TM.Hard, Fixed: l.TM.Fixed}
			if l.TM.Target != nil {
				tb.Target = int64(*l.TM.Target)
			}
			t.Time = tb
		} else {
			t.Time = nil
		}
	}
	return false
}

// copy returns t with its slices and pointers not shared.
func (t Telemetry) copy() Telemetry {
	if t.Book != nil {
		b := *t.Book
		t.Book = &b
	}
	if t.Time != nil {
		tb := *t.Time
		t.Time = &tb
	}
	t.ThreadDepths = append([]int(nil), t.ThreadDepths...)
	t.Root = append([]RootMove(nil), t.Root...)
	return t
}

// TMSample is the engine's time manager at one moment of a search, as the
// engine reported it (Esper: soft, hard, target, falling, reduction,
// instability, effort, bmc...).
type TMSample struct {
	T     int64           `json:"t"` // ms into the search, as the engine counts
	Depth int             `json:"depth,omitempty"`
	Best  string          `json:"best,omitempty"` // UCI
	TM    json.RawMessage `json:"tm"`
}

// searchTelemetry is what a search's telemetry lines leave for its result.
type searchTelemetry struct {
	tm       []TMSample
	lastTime *TimeBudget
	last     json.RawMessage
}

const maxTMSamples = 200

// recordTelemetryLocked keeps a telemetry line for the search's result.
// e.mu held.
func (e *uciEngine) recordTelemetryLocked(js string) {
	var l struct {
		Kind  string          `json:"kind"`
		T     int64           `json:"t"`
		Depth int             `json:"depth"`
		Best  string          `json:"best"`
		TM    json.RawMessage `json:"tm"`
	}
	if json.Unmarshal([]byte(js), &l) != nil || (l.Kind != "tick" && l.Kind != "iter") {
		return
	}
	st := &e.searchTel
	st.last = json.RawMessage(js)
	if len(l.TM) == 0 || string(l.TM) == "null" {
		return
	}
	if e.telem.Time != nil {
		tb := *e.telem.Time
		st.lastTime = &tb
	}
	// Only changes: Esper repeats an unchanged budget.
	if n := len(st.tm); n > 0 && string(st.tm[n-1].TM) == string(l.TM) {
		return
	}
	if len(st.tm) < maxTMSamples {
		st.tm = append(st.tm, TMSample{T: l.T, Depth: l.Depth, Best: l.Best, TM: l.TM})
	}
}
