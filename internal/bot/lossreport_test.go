package bot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/engine"
	"shinkansen/internal/lichess"
)

// memLossStore keeps loss reports and checkpoints in memory.
type memLossStore struct {
	mu          sync.Mutex
	reports     []LossReport // copies, as saved
	checkpoints map[string][]byte
	ckSaves     int
}

func newMemLossStore() *memLossStore { return &memLossStore{checkpoints: map[string][]byte{}} }

func (c *memLossStore) SaveLossReport(_ string, r *LossReport) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.reports {
		if c.reports[i].GameID == r.GameID && c.reports[i].Result == r.Result {
			c.reports[i] = *r
			return "mem://" + r.GameID, nil
		}
	}
	c.reports = append(c.reports, *r)
	return "mem://" + r.GameID, nil
}
func (c *memLossStore) SaveCheckpoint(_, g string, d []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.checkpoints[g] = d
	c.ckSaves++
	return nil
}
func (c *memLossStore) LoadCheckpoint(_, g string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.checkpoints[g]
	if !ok {
		return nil, os.ErrNotExist
	}
	return d, nil
}
func (c *memLossStore) DeleteCheckpoint(_, g string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.checkpoints, g)
	return nil
}
func (c *memLossStore) ListCheckpoints(string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for k := range c.checkpoints {
		out = append(out, k)
	}
	return out, nil
}

func checkReport(t *testing.T, r *LossReport) {
	t.Helper()
	if r.Result != "loss" || r.Status != "outoftime" || r.GameID != "g1" || r.Color != "white" {
		t.Errorf("report header: %+v", r.Summarize())
	}
	if r.Diagnosis.Termination != "lost on time" || len(r.Diagnosis.Summary) == 0 {
		t.Errorf("diagnosis: %+v", r.Diagnosis)
	}
	if len(r.Plies) != len(r.Moves) || len(r.Moves) < 8 {
		t.Fatalf("traced %d plies of %d", len(r.Plies), len(r.Moves))
	}
	for i, p := range r.Plies {
		if p.Ply != i || p.Move != r.Moves[i] || p.SAN == "" || p.FEN == "" {
			t.Errorf("ply %d: %+v", i, p)
		}
		wantSide := "them"
		if i%2 == 0 {
			wantSide = "us"
		}
		if p.Side != wantSide {
			t.Errorf("ply %d side %s", i, p.Side)
		}
		if p.Side == "us" && (p.Source == "" || p.ClockAfter == 0 || p.ClockBefore == 0) {
			t.Errorf("our ply %d lacks search info: %+v", i, p)
		}
	}
	if r.Engine.Name == "" || len(r.Log) == 0 || r.SAN == "" || r.Server.CPUs == 0 || len(r.Runs) != 1 {
		t.Errorf("missing context: engine %q, %d log lines, san %q, %d runs", r.Engine.Name, len(r.Log), r.SAN, len(r.Runs))
	}
	if r.Setup.TimeControl == "" || r.Setup.CPUs == 0 || r.Setup.Engine == "" || !strings.HasPrefix(r.Diagnosis.Summary[1], "setup: "+r.Setup.TimeControl) {
		t.Errorf("setup %+v, summary %q", r.Setup, r.Diagnosis.Summary)
	}
	if !strings.Contains(r.PGN, `[Termination "lost on time"]`) || !strings.Contains(r.PGN, "1. ") {
		t.Errorf("pgn:\n%s", r.PGN)
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if d := os.Getenv("LOSS_DUMP"); d != "" {
		_ = os.WriteFile(d, b, 0o644)
	}
	if strings.Contains(string(b), "test-token") {
		t.Error("report leaks the lichess token")
	}
}

// A lost game leaves a report tracing every ply, and no checkpoint.
func TestLostGameWritesReport(t *testing.T) {
	st := newMemLossStore()
	runFakeGameOpts(t, config.EngineConfig{Protocol: "homemade", Name: "MaterialSearch", HomemadeOptions: map[string]any{"depth": 2}}, false, true, st)
	time.Sleep(100 * time.Millisecond) // the lichess export is added in the background
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.reports) != 1 {
		t.Fatalf("want 1 report, got %d", len(st.reports))
	}
	checkReport(t, &st.reports[0])
	if st.ckSaves == 0 || len(st.checkpoints) != 0 {
		t.Errorf("checkpoints: %d saves, %d left", st.ckSaves, len(st.checkpoints))
	}
}

// With a UCI engine each move records how the search deepened.
func TestLostGameReportStockfish(t *testing.T) {
	path, err := exec.LookPath("stockfish")
	if err != nil {
		t.Skip("stockfish not installed")
	}
	st := newMemLossStore()
	runFakeGameOpts(t, config.EngineConfig{
		Protocol: "uci", Name: path, Ponder: true,
		UCIOptions:    map[string]any{"Threads": 1, "Hash": 16},
		UCIGoCommands: config.GoCommands{MoveTime: 100},
	}, false, true, st)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.reports) != 1 {
		t.Fatalf("want 1 report, got %d", len(st.reports))
	}
	r := &st.reports[0]
	checkReport(t, r)
	if su := r.Setup; su.Threads != 1 || su.ThreadsMax != 1 || su.HashMB != 16 || !su.Ponder || su.GoCommands == nil || su.GoCommands.MoveTime != 100 {
		t.Errorf("setup %+v", su)
	}
	if r.Engine.OptionValues["Hash"] != "16" || r.Engine.OptionValues["Ponder"] != "true" {
		t.Errorf("option values %v", r.Engine.OptionValues)
	}
	withIters, expected := 0, 0
	for _, p := range r.Plies {
		if len(p.Iterations) > 1 && p.Iterations[len(p.Iterations)-1].Depth > 1 && p.Iterations[0].PV[0] != "" {
			withIters++
		}
		if p.Expected != nil {
			expected++
		}
	}
	if withIters < 3 || expected == 0 {
		t.Errorf("%d moves with iterations, %d replies checked against the ponder move", withIters, expected)
	}
}

// A game that ended while no runner followed it is reported from its
// checkpoint at the next start.
func TestOrphanCheckpointReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/game/export/abc12345" || r.Header.Get("Accept") != "application/json" {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(`{"id":"abc12345","status":"outoftime","winner":"black","moves":"e4 e5 Nf3","clocks":[18003,18003,17500]}`))
	}))
	defer srv.Close()
	st := newMemLossStore()
	full := &lichess.GameFull{ID: "abc12345", Variant: lichess.Variant{Key: "standard"}, Speed: "blitz",
		White: lichess.Player{ID: "testbot", Name: "TestBot", Rating: 1500}, Black: lichess.Player{ID: "opp", Name: "Opp", Rating: 1700}}
	cp := gameCheckpoint{GameID: "abc12345", Color: "white", Full: full, UpdatedAt: time.Now(),
		Plies: []PlyTrace{{Ply: 0, Move: "e2e4", Side: "us", Source: "engine", ClockBefore: 180000, SearchMs: 900},
			{Ply: 1, Move: "e7e5", Side: "them"}},
		Pending: &PlyTrace{Ply: 2, Side: "us", ClockBefore: 1200},
		Runs:    []RunInfo{{FromPly: 0, ToPly: 2, End: "the game runner crashed", Panic: "boom\nstack"}},
		Log:     []GameLogLine{{Level: "error", Message: "game crashed: boom"}}}
	data, _ := json.Marshal(cp)
	st.checkpoints["abc12345"] = data
	st.checkpoints["won12345"], _ = json.Marshal(gameCheckpoint{GameID: "won12345", Color: "black", Full: full})

	b := New("test", config.Default(), NewHub())
	b.lossSaver = st
	b.games = map[string]*gameRunner{}
	b.client = lichess.New(srv.URL+"/", "")
	b.sweepCheckpoints(t.Context(), map[string]bool{})

	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.reports) != 1 {
		t.Fatalf("want 1 report, got %d", len(st.reports))
	}
	r := st.reports[0]
	if r.Result != "loss" || r.Status != "outoftime" || len(r.Plies) != 3 || r.LichessExport == nil || r.Panic == "" || len(r.Runs) != 1 {
		t.Errorf("orphan report: result %s status %s plies %d export %v panic %q runs %d", r.Result, r.Status, len(r.Plies), r.LichessExport != nil, r.Panic, len(r.Runs))
	}
	if r.Plies[0].SAN != "e4" || r.Plies[0].FEN == "" || len(r.Notes) == 0 {
		t.Errorf("plies %+v notes %v", r.Plies[0], r.Notes)
	}
	if len(st.checkpoints) != 0 { // won12345 is not on lichess (404): dropped
		t.Errorf("checkpoints left: %d", len(st.checkpoints))
	}
}

// Esper telemetry feeds the book and time-budget diagnosis.
func TestDiagnoseTelemetry(t *testing.T) {
	g := &gameRunner{full: &lichess.GameFull{}, me: "white"}
	g.trace.fromPly = 0
	ev := func(v int) *int { return &v }
	r := &LossReport{Status: "outoftime", Moves: make([]string, 6), Plies: []PlyTrace{
		{Ply: 0, Side: "us", Move: "e2e4", Source: "engine", EvalCP: ev(20), Eval: "+0.20", Telemetry: &engine.Telemetry{Book: &engine.BookMove{Move: "e2e4", Source: "prep", Book: "esper.bin"}}},
		{Ply: 1, Side: "them", Move: "e7e5"},
		{Ply: 2, Side: "us", Move: "g1f3", Source: "engine", SearchMs: 5200, EngineMs: 4800, ClockBefore: 4000, EvalCP: ev(10), Eval: "+0.10",
			Telemetry: &engine.Telemetry{Time: &engine.TimeBudget{Soft: 2000, Hard: 5000}}},
		{Ply: 3, Side: "them", Move: "b8c6"},
		{Ply: 4, Side: "us", Move: "f1c4", Source: "engine", SearchMs: 900, EngineMs: 100, ClockBefore: 3000, EvalCP: ev(-400), Eval: "-4.00"},
	}}
	d := diagnose(r, g)
	if d.EngineBookMoves != 1 || d.EngineBooks[0] != "prep:esper.bin" || len(d.BudgetOverruns) != 1 || len(d.BudgetOverClock) != 1 ||
		len(d.SearchOverhead) != 2 || len(d.EvalDrops) != 1 || d.Termination != "lost on time" {
		t.Errorf("diagnosis %+v", d)
	}
	t.Log(strings.Join(d.Summary, "\n"))
}

// With Esper (SHINKANSEN_ESPER=path to the binary), each move keeps the
// engine's telemetry: its book moves and its time manager's budget.
func TestLostGameReportEsper(t *testing.T) {
	path := os.Getenv("SHINKANSEN_ESPER")
	if path == "" {
		t.Skip("SHINKANSEN_ESPER not set")
	}
	st := newMemLossStore()
	defer func(d time.Duration) { fakeGameTimeout = d }(fakeGameTimeout)
	fakeGameTimeout = 5 * time.Minute // real clock-based searches
	runFakeGameOpts(t, config.EngineConfig{
		Protocol: "uci", Name: path, Ponder: true,
		UCIOptions: map[string]any{"Threads": 1, "Hash": 16, "Telemetry": true},
	}, false, true, st)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.reports) != 1 {
		t.Fatalf("want 1 report, got %d", len(st.reports))
	}
	r := &st.reports[0]
	checkReport(t, r)
	budgets, ours := 0, 0
	for _, p := range r.Plies {
		if p.Side != "us" {
			continue
		}
		ours++
		if p.Telemetry != nil && p.Telemetry.Book != nil {
			budgets++ // a book move has no search
			continue
		}
		if p.Telemetry != nil && p.Telemetry.Time != nil && p.Telemetry.Time.Hard > 0 && len(p.TimeManager) > 0 && len(p.TelemetryLast) > 0 {
			budgets++
		}
	}
	if budgets != ours {
		t.Errorf("telemetry with a time budget on %d of our %d moves", budgets, ours)
	}
	t.Log(strings.Join(r.Diagnosis.Summary, "\n"))
}

// After a rated game, the rating change lichess settles is added to the
// game's record.
func TestRatingDiffRecorded(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/game/export/rg000001" {
			w.WriteHeader(404)
			return
		}
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 { // not settled yet
			_, _ = w.Write([]byte(`{"id":"rg000001","players":{"white":{"rating":1500},"black":{"rating":1600}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"rg000001","players":{"white":{"rating":1500,"ratingDiff":-6},"black":{"rating":1600,"ratingDiff":5}}}`))
	}))
	defer srv.Close()
	b := New("test", config.Default(), NewHub())
	b.ratingDiffWaits = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	got := make(chan GameRecord, 2)
	b.OnGameFinished = func(r GameRecord) { got <- r }
	r := GameRecord{ID: "rg000001", Color: "white", Result: "loss", Rated: true, Rating: 1500}
	b.recent = []GameRecord{r}
	b.stats.Losses = 1
	sub, unsub := b.hub.Subscribe()
	defer unsub()
	go b.fetchRatingDiff(t.Context(), lichess.New(srv.URL+"/", ""), r)
	select {
	case u := <-got:
		if u.RatingDiff == nil || *u.RatingDiff != -6 || u.Rating != 1500 {
			t.Errorf("record %+v", u)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no updated record")
	}
	if s := b.Snapshot(); s.Recent[0].RatingDiff == nil || s.Stats.Losses != 1 {
		t.Errorf("snapshot recent %+v stats %+v", s.Recent[0], s.Stats)
	}
	for {
		select {
		case e := <-sub:
			if e.Kind == "history" && e.GameID == "rg000001" {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("no history event for the update")
		}
	}
}

// From game HURC5iPl: the turn was 32...Rxf5 33.Nxc4 (-0.69 → -3.60); later
// slides inside a lost endgame (-11.23 → mate) must not outrank it, and
// tablebase moves answered at depth 1 are not shallow searches.
func TestDiagnoseDecisiveScores(t *testing.T) {
	g := &gameRunner{full: &lichess.GameFull{}, me: "black"}
	f := false
	var plies []PlyTrace
	us := func(ply int, s engine.Score, depth int, tbhits int64) {
		p := PlyTrace{Ply: ply, Side: "us", Move: "a7a6", Source: "engine"}
		traceResult(&p, &engine.Result{Move: "a7a6", Info: engine.Info{Score: &s, Depth: depth, TBHits: tbhits}})
		plies = append(plies, p)
	}
	them := func(ply int, san string, exp *bool) {
		plies = append(plies, PlyTrace{Ply: ply, Side: "them", Move: "a2a3", SAN: san, Expected: exp})
	}
	cp := func(v int) engine.Score { return engine.Score{CP: v} }
	us(61, cp(-63), 25, 0)
	them(62, "Rag1", nil)
	us(63, cp(-69), 24, 0)
	them(64, "Nxc4", &f)
	us(65, cp(-360), 19, 0)
	them(66, "Bc6", nil)
	us(149, cp(-1057), 17, 0)
	them(150, "b5", nil)
	us(151, cp(-1123), 14, 0)
	them(152, "b6", &f)
	us(153, engine.Score{IsMate: true, Mate: -8}, 46, 0)
	them(156, "Kc5", nil)
	us(157, cp(-19998), 1, 1)
	them(158, "Kd5", nil)
	us(159, cp(-19998), 1, 1)
	r := &LossReport{Status: "mate", Moves: make([]string, 160), Plies: plies}
	d := diagnose(r, g)

	if len(d.EvalDrops) == 0 || d.EvalDrops[0].Ply != 63 || d.EvalDrops[0].ExpectedLoss < 20 {
		t.Fatalf("eval drops %+v", d.EvalDrops)
	}
	for _, x := range d.EvalDrops {
		if x.Ply >= 149 {
			t.Errorf("drop inside the lost endgame reported: %+v", x)
		}
	}
	if len(d.ShallowMoves) != 0 {
		t.Errorf("shallow moves %+v", d.ShallowMoves)
	}
	last := plies[len(plies)-1]
	if *last.EvalCP != -tbEvalCP || last.Eval != "TB loss (-199.98)" {
		t.Errorf("tablebase score: eval_cp %d eval %q", *last.EvalCP, last.Eval)
	}
	if v := plies[len(plies)-5]; *v.EvalCP != -99992 {
		t.Errorf("mate score: %d", *v.EvalCP)
	}
	t.Log(strings.Join(d.Summary, "\n"))
}

func TestDiagnoseBookExit(t *testing.T) {
	g := &gameRunner{full: &lichess.GameFull{}, me: "black"}
	var plies []PlyTrace
	book := func(ply int, move, san string) {
		plies = append(plies, PlyTrace{Ply: ply, Side: "us", Move: move, SAN: san, Source: "engine",
			Telemetry: &engine.Telemetry{Book: &engine.BookMove{Move: move, Source: "book", Book: "Esper book"}}})
	}
	us := func(ply, cp int) {
		p := PlyTrace{Ply: ply, Side: "us", Move: "a7a6", Source: "engine"}
		s := engine.Score{CP: cp}
		traceResult(&p, &engine.Result{Move: "a7a6", Info: engine.Info{Score: &s, Depth: 23}})
		plies = append(plies, p)
	}
	them := func(ply int) { plies = append(plies, PlyTrace{Ply: ply, Side: "them", Move: "a2a3", SAN: "a3"}) }
	book(25, "e8c8", "O-O-O")
	them(26)
	book(27, "d7e5", "Ne5")
	them(28)
	us(29, -109)
	them(30)
	us(31, -99)
	r := &LossReport{Status: "mate", Moves: make([]string, 32), Plies: plies}
	d := diagnose(r, g)
	x := d.BookExit
	if x == nil || x.LastBookPly != 27 || x.Ply != 29 || x.EvalCP != -109 || !strings.HasSuffix(x.LastBookLabel, "Ne5") {
		t.Fatalf("book exit %+v", x)
	}
	if !strings.Contains(strings.Join(d.Summary, "\n"), "left the book already behind") {
		t.Errorf("no book-exit summary line:\n%s", strings.Join(d.Summary, "\n"))
	}

	// A fine book exit is recorded but not flagged.
	plies = plies[:4]
	us(29, -20)
	them(30)
	us(31, -99)
	r.Plies = plies
	d = diagnose(r, g)
	if d.BookExit == nil || d.BookExit.EvalCP != -20 || strings.Contains(strings.Join(d.Summary, "\n"), "left the book") {
		t.Errorf("good exit flagged: %+v %v", d.BookExit, d.Summary)
	}
}

func TestTimeControl(t *testing.T) {
	for _, c := range []struct {
		init, inc int64
		days      int
		want      string
	}{{180000, 2000, 0, "3+2"}, {15000, 0, 0, "0.25+0"}, {90000, 1000, 0, "1.5+1"}, {0, 0, 3, "3 days"}, {0, 0, 0, "unlimited"}} {
		if got := timeControl(c.init, c.inc, c.days); got != c.want {
			t.Errorf("timeControl(%d, %d, %d) = %q, want %q", c.init, c.inc, c.days, got, c.want)
		}
	}
}
