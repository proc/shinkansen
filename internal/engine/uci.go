package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"shinkansen/internal/config"
)

type uciEngine struct {
	p     *process
	cfg   config.EngineConfig
	log   Logger
	name  string
	opts  map[string]Option // keyed by lower-case name
	order []string          // lower-case names in the order the engine listed them

	other    chan string // non-info, non-bestmove lines
	bestmove chan string

	mu          sync.Mutex
	info        Info
	iters       []Iteration     // guarded by mu; since the last go (not ponderhit)
	searchTel   searchTelemetry // guarded by mu; likewise
	telem       Telemetry       // guarded by mu
	showWDL     bool            // UCI_ShowWDL is on; guarded by mu
	smu         sync.Mutex      // serialises searches
	pondering   bool
	ponderKey   string
	infoStrings sync.Map // "info string" lines already logged
	// ponderNow mirrors pondering for readers outside the search lock.
	ponderNow atomic.Bool
	// ponderGo is the go command of the running ponder search, kept so the
	// search can be restarted after a change of thread count.
	ponderGo string

	// Thread sharing (see SetThreads). threadsWant is the thread count asked
	// for and threadsSet the one the engine was last told; 0 is the engine's
	// configured count. They differ while a search is in the way.
	threadsWant atomic.Int64
	threadsSet  atomic.Int64
	// fewerThreads wakes a running search that holds more threads than it is
	// now allowed (see waitSearch).
	fewerThreads chan struct{}

	// optVals are the option values last sent, keyed by lower-case name.
	optMu   sync.Mutex
	optVals map[string]string
}

// SetThreads changes how many threads the engine searches with (0: back to
// its configured count) and reports whether the engine has a Threads option.
// UCI only allows setoption while the engine is not searching, so the change
// takes effect at once if the engine is idle or pondering (the ponder search
// is stopped and started again). A search for a move is only interrupted to
// take threads away, which another game is waiting for (see waitSearch);
// extra threads wait until it has produced its move. Safe from any goroutine;
// does not block.
func (e *uciEngine) SetThreads(n int) bool {
	o, ok := e.opts["threads"]
	if !ok || o.Type != "spin" {
		return false
	}
	if n > 0 {
		if lo, err := strconv.Atoi(o.Min); err == nil && n < lo {
			n = lo
		}
		if hi, err := strconv.Atoi(o.Max); err == nil && n > hi {
			n = hi
		}
	}
	e.threadsWant.Store(int64(n))
	if int64(n) != e.threadsSet.Load() {
		if e.tooManyThreads() {
			select {
			case e.fewerThreads <- struct{}{}:
			default: // already told
			}
		}
		go e.syncThreads()
	}
	return true
}

// tooManyThreads reports whether the engine searches with more threads than
// it was last asked to.
func (e *uciEngine) tooManyThreads() bool {
	return e.threadCount(e.threadsWant.Load()) < e.threadCount(e.threadsSet.Load())
}

// threadCount is the number of threads n stands for: 0 is the configured one.
func (e *uciEngine) threadCount(n int64) int {
	if n > 0 {
		return int(n)
	}
	c, _ := strconv.Atoi(optionValue(e.configuredThreads()))
	return c
}

// Threads is the thread count the engine is searching with now: the one it
// was last told, which lags behind SetThreads while a search is in the way.
// 0 means unknown (no Threads option). Safe from any goroutine.
func (e *uciEngine) Threads() int {
	if _, ok := e.opts["threads"]; !ok {
		return 0
	}
	return e.threadCount(e.threadsSet.Load())
}

// syncThreads applies a pending thread count unless a search is running;
// that search applies it itself when it ends.
func (e *uciEngine) syncThreads() {
	// Again after unlocking: a count asked for while this one was being
	// applied found the lock taken and left it to us.
	for e.threadsWant.Load() != e.threadsSet.Load() && e.p.alive() {
		if !e.smu.TryLock() {
			return
		}
		e.syncThreadsLocked()
		e.smu.Unlock()
	}
}

// syncThreadsLocked tells the engine the thread count last asked for, if it
// has not been told yet. The caller holds smu and no search other than a
// ponder search is running.
func (e *uciEngine) syncThreadsLocked() {
	want := e.threadsWant.Load()
	if want == e.threadsSet.Load() || !e.p.alive() {
		return
	}
	var v any = want
	if want == 0 {
		v = e.configuredThreads()
	}
	repondering := e.pondering
	if repondering {
		e.stopPonderLocked()
	}
	e.setOption("Threads", v)
	e.threadsSet.Store(want)
	e.log("engine threads set to %v", v)
	if repondering && e.p.alive() {
		e.resetInfo()
		_ = e.p.send(e.ponderKey)
		_ = e.p.send(e.ponderGo)
		e.pondering = true
		e.ponderNow.Store(true)
	}
}

// configuredThreads is the Threads value from the bot's engine options, or
// the engine's own default.
func (e *uciEngine) configuredThreads() any {
	for k, v := range e.cfg.UCIOptions {
		if strings.EqualFold(k, "threads") {
			return v
		}
	}
	return e.opts["threads"].Default
}

// Pondering reports whether the engine is searching on the opponent's time.
func (e *uciEngine) Pondering() bool { return e.ponderNow.Load() }

func newUCI(p *process, cfg config.EngineConfig, log Logger) (*uciEngine, error) {
	e := &uciEngine{
		p: p, cfg: cfg, log: log,
		opts:     map[string]Option{},
		other:    make(chan string, 512),
		bestmove: make(chan string, 4),

		fewerThreads: make(chan struct{}, 1),
	}
	p.setHandler(e.handle)
	if err := e.handshake(); err != nil {
		p.kill(time.Second)
		return nil, err
	}
	return e, nil
}

func (e *uciEngine) handle(line string) {
	switch {
	case strings.HasPrefix(line, "info "):
		if strings.HasPrefix(line, "info string") {
			if js := telemetryJSON(line); js != "" {
				e.mu.Lock()
				if applyTelemetry(&e.telem, js) && !e.ponderNow.Load() {
					e.telem.BookMoves++
				}
				e.recordTelemetryLocked(js)
				e.mu.Unlock()
				return
			}
			if n, ok := syzygyPieces(line); ok {
				e.mu.Lock()
				e.telem.SyzygyPieces = n
				e.mu.Unlock()
			}
			// Engines repeat these (Stockfish prints its NNUE/thread setup on
			// every search); log each distinct message once.
			if _, seen := e.infoStrings.LoadOrStore(line, true); !seen {
				e.log("engine: %s", line)
			}
			return
		}
		e.parseInfo(line)
	case strings.HasPrefix(line, "bestmove"):
		e.bestmove <- line
	default:
		select {
		case e.other <- line:
		default:
		}
	}
}

func (e *uciEngine) handshake() error {
	if err := e.p.send("uci"); err != nil {
		return err
	}
	ctx := context.Background()
	for done := false; !done; {
		l, err := waitLine(ctx, e.p.done, e.other, 15*time.Second, func(string) bool { return true })
		if err != nil {
			return fmt.Errorf("uci handshake: %w", err)
		}
		switch {
		case strings.HasPrefix(l, "id name "):
			e.name = strings.TrimSpace(strings.TrimPrefix(l, "id name "))
		case strings.HasPrefix(l, "option "):
			if o, ok := parseUCIOption(l); ok {
				if _, dup := e.opts[strings.ToLower(o.Name)]; !dup {
					e.order = append(e.order, strings.ToLower(o.Name))
				}
				e.opts[strings.ToLower(o.Name)] = o
			}
		case l == "uciok":
			done = true
		}
	}
	if e.name == "" {
		e.name = e.cfg.Name
	}
	keys := make([]string, 0, len(e.cfg.UCIOptions))
	for k := range e.cfg.UCIOptions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		e.setOption(k, e.cfg.UCIOptions[k])
	}
	if e.cfg.Ponder {
		e.setOption("Ponder", true)
	}
	// Engines with telemetry (Esper) report their book, time manager and
	// threads in info strings: turn it on unless the config says otherwise.
	if o, ok := e.opts["telemetry"]; ok && o.Type == "check" {
		on := true
		for k, v := range e.cfg.UCIOptions {
			if strings.EqualFold(k, "telemetry") {
				on = strings.EqualFold(optionValue(v), "true")
			}
		}
		if on {
			e.setOption("Telemetry", true)
		}
		e.mu.Lock()
		e.telem.Enabled = on
		e.mu.Unlock()
	}
	// Engines that can estimate win/draw/loss chances (UCI_ShowWDL) send
	// them with every score, for the W/D/L bar: on unless the config says
	// otherwise.
	if o, ok := e.opts["uci_showwdl"]; ok && o.Type == "check" {
		on := true
		for k, v := range e.cfg.UCIOptions {
			if strings.EqualFold(k, "uci_showwdl") {
				on = strings.EqualFold(optionValue(v), "true")
			}
		}
		if on {
			e.setOption("UCI_ShowWDL", true)
		}
		e.mu.Lock()
		e.showWDL = on
		e.mu.Unlock()
	}
	return e.isReady(30 * time.Second)
}

func (e *uciEngine) setOption(name string, v any) {
	o, ok := e.opts[strings.ToLower(name)]
	if !ok {
		e.log("engine does not support option %q; skipping", name)
		return
	}
	if o.Type == "button" {
		_ = e.p.send("setoption name " + o.Name)
		return
	}
	val := optionValue(v)
	_ = e.p.send(fmt.Sprintf("setoption name %s value %s", o.Name, val))
	e.optMu.Lock()
	if e.optVals == nil {
		e.optVals = map[string]string{}
	}
	e.optVals[strings.ToLower(name)] = val
	e.optMu.Unlock()
}

// OptionValues is the value of each of the engine's options (buttons
// aside): the one last sent, or the engine's default. Safe from any
// goroutine.
func (e *uciEngine) OptionValues() map[string]string {
	e.optMu.Lock()
	defer e.optMu.Unlock()
	out := make(map[string]string, len(e.opts))
	for k, o := range e.opts {
		if o.Type == "button" {
			continue
		}
		if v, ok := e.optVals[k]; ok {
			out[o.Name] = v
		} else {
			out[o.Name] = o.Default
		}
	}
	return out
}

func (e *uciEngine) isReady(timeout time.Duration) error {
	if err := e.p.send("isready"); err != nil {
		return err
	}
	_, err := waitLine(context.Background(), e.p.done, e.other, timeout, func(l string) bool { return l == "readyok" })
	return err
}

func (e *uciEngine) Name() string     { return e.name }
func (e *uciEngine) Protocol() string { return "uci" }

func (e *uciEngine) Options() []Option {
	// Keep the engine's own declaration order; engines group related options.
	out := make([]Option, 0, len(e.order))
	for _, k := range e.order {
		out = append(out, e.opts[k])
	}
	return out
}

// SetOpponent sends UCI_Opponent ("title rating computer|human name", each
// "none" when unknown) and UCI_RatingAdv (our rating less theirs) to an engine
// that has those options; engines use them to judge how welcome a draw is.
func (e *uciEngine) SetOpponent(opp Opponent, ownRating int) {
	if _, ok := e.opts["uci_opponent"]; ok {
		title, rating, kind, name := "none", "none", "human", opp.Name
		if opp.Title != "" {
			title = opp.Title
		}
		if opp.Rating > 0 {
			rating = fmt.Sprint(opp.Rating)
		}
		if opp.Bot {
			kind = "computer"
		}
		if name == "" {
			name = "none"
		}
		e.setOption("UCI_Opponent", strings.Join([]string{title, rating, kind, name}, " "))
	}
	if _, ok := e.opts["uci_ratingadv"]; ok && ownRating > 0 && opp.Rating > 0 {
		e.setOption("UCI_RatingAdv", ownRating-opp.Rating)
	}
}

func (e *uciEngine) NewGame(variant string) error {
	e.StopPondering()
	e.syncThreads()
	if _, ok := e.opts["uci_variant"]; ok {
		e.setOption("UCI_Variant", uciVariantName(variant))
	} else if variant != "" && variant != "standard" && variant != "fromPosition" && variant != "chess960" {
		return fmt.Errorf("engine %s does not support variant %s", e.name, variant)
	}
	if _, ok := e.opts["uci_chess960"]; ok {
		e.setOption("UCI_Chess960", variant == "chess960")
	}
	e.mu.Lock()
	e.telem.Book, e.telem.BookMoves = nil, 0
	e.mu.Unlock()
	_ = e.p.send("ucinewgame")
	return e.isReady(30 * time.Second)
}

func positionCommand(fen string, moves []string) string {
	var b strings.Builder
	if isStartpos(fen) {
		b.WriteString("position startpos")
	} else {
		b.WriteString("position fen " + fen)
	}
	if len(moves) > 0 {
		b.WriteString(" moves ")
		b.WriteString(strings.Join(moves, " "))
	}
	return b.String()
}

func goCommand(l Limits, ponder bool, searchMoves []string) string {
	parts := []string{"go"}
	if ponder {
		parts = append(parts, "ponder")
	}
	if l.WTime > 0 || l.BTime > 0 {
		parts = append(parts,
			"wtime", strconv.FormatInt(max64(l.WTime, 1), 10),
			"btime", strconv.FormatInt(max64(l.BTime, 1), 10),
			"winc", strconv.FormatInt(l.WInc, 10),
			"binc", strconv.FormatInt(l.BInc, 10))
	}
	if l.MoveTime > 0 {
		parts = append(parts, "movetime", strconv.FormatInt(l.MoveTime, 10))
	}
	if l.Depth > 0 {
		parts = append(parts, "depth", strconv.Itoa(l.Depth))
	}
	if l.Nodes > 0 {
		parts = append(parts, "nodes", strconv.FormatInt(l.Nodes, 10))
	}
	if len(parts) == 1 || (ponder && len(parts) == 2) {
		parts = append(parts, "movetime", "1000")
	}
	if len(searchMoves) > 0 {
		parts = append(parts, "searchmoves")
		parts = append(parts, searchMoves...)
	}
	return strings.Join(parts, " ")
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (e *uciEngine) Search(ctx context.Context, req SearchRequest) (*Result, error) {
	e.smu.Lock()
	defer func() {
		e.smu.Unlock()
		// A thread count asked for just after this search's last chance to
		// apply it would otherwise wait for the next move.
		if e.threadsWant.Load() != e.threadsSet.Load() {
			go e.syncThreads()
		}
	}()
	if !e.p.alive() {
		return nil, ErrEngineDied
	}
	// A book move reported from here on belongs to this search.
	e.mu.Lock()
	e.telem.Book = nil
	e.mu.Unlock()
	key := positionCommand(req.InitialFEN, req.Moves)

	ponderHit := false
	// Our clock runs from here: the ponder search below is given what is left of it.
	start := req.ClockStart
	if start.IsZero() || time.Since(start) < 0 {
		start = time.Now()
	}
	if e.pondering && e.ponderKey == key && len(req.SearchMoves) == 0 {
		// Opponent played the expected move: convert the ponder search.
		e.pondering = false
		e.ponderNow.Store(false)
		e.mu.Lock()
		iters, st := e.iters, e.searchTel
		e.mu.Unlock()
		e.resetInfo()
		e.mu.Lock()
		e.iters, e.searchTel = iters, st
		e.mu.Unlock()
		ponderHit = true
		_ = e.p.send("ponderhit")
	} else {
		if e.pondering {
			e.stopPonderLocked()
		}
		e.syncThreadsLocked()
		e.resetInfo()
		_ = e.p.send(key)
		_ = e.p.send(goCommand(liveLimits(req, time.Since(start).Milliseconds()), false, req.SearchMoves))
	}
	line, restarted, err := e.waitSearch(ctx, req, key, start)
	if err != nil {
		return nil, err
	}
	if restarted {
		ponderHit = false // the move came from a search of its own
	}
	res := e.parseBestmove(line)
	if res.Move == "" || res.Move == "(none)" || res.Move == "0000" {
		return nil, errors.New("engine returned no move")
	}
	res.PonderHit = ponderHit
	e.mu.Lock()
	res.Iterations = append([]Iteration(nil), e.iters...)
	if e.telem.Enabled || e.telem.Book != nil || e.telem.Time != nil || len(e.telem.Root) > 0 {
		t := e.telem.copy()
		// Esper sends its time manager on some lines only: keep the last.
		if t.Time == nil && e.searchTel.lastTime != nil {
			tb := *e.searchTel.lastTime
			t.Time = &tb
		}
		res.Telemetry = &t
	}
	res.TimeManager = append([]TMSample(nil), e.searchTel.tm...)
	res.TelemetryLast = e.searchTel.last
	e.mu.Unlock()
	// The engine is idle between its move and the ponder search: the one
	// moment in a run of ponder hits when its thread count can change.
	e.syncThreadsLocked()

	if req.Ponder && res.PonderMove != "" {
		moves := append(append([]string{}, req.Moves...), res.Move, res.PonderMove)
		e.ponderKey = positionCommand(req.InitialFEN, moves)
		e.pondering = true
		e.ponderNow.Store(true)
		// Stats shown from here on belong to the ponder search.
		e.resetInfo()
		l := ponderLimits(req, time.Since(start).Milliseconds())
		e.ponderGo = goCommand(l, true, nil)
		_ = e.p.send(e.ponderKey)
		_ = e.p.send(e.ponderGo)
	}
	return res, nil
}

// ponderLimits is the clock to ponder with after a search that took spent ms
// of our clock: what lichess will show once our move is in. What the search
// spent and the move's lag (req.Lag) come off and the increment goes on.
// After ponderhit the engine keeps these clocks, so they must be the ones it
// will really have, or it plans with time it does not have: that includes
// the increment it is shown, which every later move's lag eats into (see
// liveLimits).
func ponderLimits(req SearchRequest, spent int64) Limits {
	inc := req.Limits.BInc
	if req.WhiteToMove {
		inc = req.Limits.WInc
	}
	l := liveLimits(req, spent)
	if req.WhiteToMove {
		l.WTime += inc
	} else {
		l.BTime += inc
	}
	return l
}

// minRestartClock is the least time on our clock, in ms, with which a search
// is interrupted to give up threads. With less, it is over soon anyway, and
// starting again costs time the game may not have.
const minRestartClock = 10_000

// waitSearch waits for the running search's move. If the engine must give up
// threads meanwhile (another game has started), the search is stopped and
// started again with the new count and what is left of the clock: a long
// think would otherwise keep its threads until it ends, and a bullet game
// beside it could be over by then, played on cores they both use. The engine
// keeps its hash table, so it is soon back where it was. It does not know
// that it has already thought about this move, though, and would plan a whole
// think again (Esper took up to three times as long), so what it gets is
// limited: see restartTime. restarted says that this happened. The caller
// holds smu.
func (e *uciEngine) waitSearch(ctx context.Context, req SearchRequest, key string, start time.Time) (line string, restarted bool, err error) {
	// The move of a search we stop for good.
	stop := func() (string, bool, error) {
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		line, err := e.waitBestmove(stopped)
		return line, restarted, err
	}
	var timeUp <-chan time.Time
	for {
		select {
		case l := <-e.bestmove:
			return l, restarted, nil
		default:
		}
		select {
		case l := <-e.bestmove:
			return l, restarted, nil
		case <-e.fewerThreads:
			l := liveLimits(req, time.Since(start).Milliseconds())
			if !e.tooManyThreads() || !restartable(l, req.WhiteToMove) {
				continue
			}
			// Its move stands if the search is to end here.
			if line, _, err := stop(); err != nil || ctx.Err() != nil {
				return line, restarted, err
			}
			e.syncThreadsLocked()
			e.resetInfo()
			l = liveLimits(req, time.Since(start).Milliseconds())
			_ = e.p.send(key)
			_ = e.p.send(goCommand(l, false, req.SearchMoves))
			restarted = true
			timer := time.NewTimer(restartTime(l, req.WhiteToMove))
			defer timer.Stop()
			timeUp = timer.C
			e.log("search restarted with fewer threads")
		case <-e.p.done:
			return "", restarted, ErrEngineDied
		case <-timeUp:
			return stop()
		case <-ctx.Done():
			return stop()
		}
	}
}

// restartTime is how long a restarted search may take: about what a move
// gets on that clock.
func restartTime(l Limits, white bool) time.Duration {
	ours, inc := l.BTime, l.BInc
	if white {
		ours, inc = l.WTime, l.WInc
	}
	return time.Duration(min(ours/40+inc, ours/2)) * time.Millisecond
}

// restartable reports whether a search with these limits may be stopped and
// started again: it must run on the clock alone (a fixed time, depth or node
// count would start over) with enough of it left.
func restartable(l Limits, white bool) bool {
	ours := l.BTime
	if white {
		ours = l.WTime
	}
	return ours >= minRestartClock && l.MoveTime == 0 && l.Depth == 0 && l.Nodes == 0
}

// waitBestmove waits for bestmove; on ctx cancellation it stops the engine
// and still returns whatever move the engine reports.
func (e *uciEngine) waitBestmove(ctx context.Context) (string, error) {
	select {
	case l := <-e.bestmove:
		return l, nil
	case <-e.p.done:
		return "", ErrEngineDied
	case <-ctx.Done():
		_ = e.p.send("stop")
		select {
		case l := <-e.bestmove:
			return l, nil
		case <-e.p.done:
			return "", ErrEngineDied
		case <-time.After(10 * time.Second):
			// Its bestmove may still come, and would be taken for the next
			// search's: this engine cannot be used again.
			e.p.kill(0)
			return "", fmt.Errorf("engine ignored stop: %w", ErrEngineDied)
		}
	}
}

func (e *uciEngine) parseBestmove(line string) *Result {
	f := strings.Fields(line)
	r := &Result{}
	if len(f) >= 2 {
		r.Move = f[1]
	}
	if len(f) >= 4 && f[2] == "ponder" {
		r.PonderMove = f[3]
	}
	r.Info = e.LastInfo()
	r.Info.Source = "engine"
	return r
}

func (e *uciEngine) stopPonderLocked() {
	_ = e.p.send("stop")
	select {
	case <-e.bestmove:
	case <-e.p.done:
	case <-time.After(10 * time.Second):
		// As in waitBestmove: a late bestmove would answer the next search.
		e.log("engine did not answer stop while pondering; killing it")
		e.p.kill(0)
	}
	e.pondering = false
	e.ponderNow.Store(false)
}

func (e *uciEngine) StopPondering() {
	e.smu.Lock()
	defer e.smu.Unlock()
	if e.pondering {
		e.stopPonderLocked()
	}
}

func (e *uciEngine) resetInfo() {
	e.mu.Lock()
	e.info = Info{}
	e.iters = nil
	e.searchTel = searchTelemetry{}
	e.telem.ThreadDepths, e.telem.Root, e.telem.Time = nil, nil, nil
	e.mu.Unlock()
}

// Telemetry is what the engine has reported beyond standard UCI info.
func (e *uciEngine) Telemetry() Telemetry {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.telem.copy()
}

// ShowsWDL says the engine sends win/draw/loss estimates with its scores.
func (e *uciEngine) ShowsWDL() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.showWDL
}

func (e *uciEngine) LastInfo() Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.info
	i.PV = append([]string(nil), i.PV...)
	return i
}

func (e *uciEngine) parseInfo(line string) {
	f := strings.Fields(line)
	var in Info
	hasScore := false
	multipv := 1
	for i := 1; i < len(f); i++ {
		next := func() string {
			if i+1 < len(f) {
				i++
				return f[i]
			}
			return ""
		}
		switch f[i] {
		case "depth":
			in.Depth, _ = strconv.Atoi(next())
		case "seldepth":
			in.SelDepth, _ = strconv.Atoi(next())
		case "nodes":
			in.Nodes, _ = strconv.ParseInt(next(), 10, 64)
		case "nps":
			in.NPS, _ = strconv.ParseInt(next(), 10, 64)
		case "time":
			in.TimeMs, _ = strconv.ParseInt(next(), 10, 64)
		case "tbhits":
			in.TBHits, _ = strconv.ParseInt(next(), 10, 64)
		case "hashfull":
			in.HashFull, _ = strconv.Atoi(next())
		case "multipv":
			multipv, _ = strconv.Atoi(next())
		case "score":
			s := &Score{}
			switch next() {
			case "cp":
				s.CP, _ = strconv.Atoi(next())
			case "mate":
				s.IsMate = true
				s.Mate, _ = strconv.Atoi(next())
			}
			if i+1 < len(f) && (f[i+1] == "lowerbound" || f[i+1] == "upperbound") {
				i++
				s.Bound = f[i]
			}
			in.Score = s
			hasScore = true
		case "wdl":
			var w [3]int
			ok := true
			for j := range w {
				n, err := strconv.Atoi(next())
				ok = ok && err == nil
				w[j] = n
			}
			if ok {
				in.WDL = &w
			}
		case "pv":
			in.PV = append([]string(nil), f[i+1:]...)
			i = len(f)
		case "string":
			i = len(f)
		}
	}
	if multipv != 1 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if in.Depth > 0 {
		e.info.Depth = in.Depth
	}
	if in.SelDepth > 0 {
		e.info.SelDepth = in.SelDepth
	}
	if in.Nodes > 0 {
		e.info.Nodes = in.Nodes
	}
	if in.NPS > 0 {
		e.info.NPS = in.NPS
	}
	if in.TimeMs > 0 {
		e.info.TimeMs = in.TimeMs
	}
	if in.TBHits > 0 {
		e.info.TBHits = in.TBHits
	}
	if in.HashFull > 0 {
		e.info.HashFull = in.HashFull
	}
	if hasScore && in.Score.Bound == "" {
		e.info.Score, e.info.WDL = in.Score, in.WDL
	} else if hasScore && e.info.Score == nil {
		e.info.Score, e.info.WDL = in.Score, in.WDL
	}
	if in.WDL != nil && e.info.WDL == nil {
		e.info.WDL = in.WDL
	}
	if len(in.PV) > 0 {
		e.info.PV = in.PV
	}
	// Search history: the last line with a score and a PV at each depth.
	if hasScore && len(in.PV) > 0 && in.Depth > 0 {
		it := Iteration{Depth: in.Depth, SelDepth: in.SelDepth, Score: in.Score.String(), Bound: in.Score.Bound,
			Nodes: in.Nodes, TimeMs: in.TimeMs, PV: in.PV[:min(len(in.PV), 8)]}
		if n := len(e.iters); n > 0 && e.iters[n-1].Depth == in.Depth {
			e.iters[n-1] = it
		} else if n < 128 {
			e.iters = append(e.iters, it)
		}
	}
}

func (e *uciEngine) Quit() {
	e.StopPondering()
	_ = e.p.send("quit")
	e.p.kill(3 * time.Second)
}

// parseUCIOption parses "option name X type spin default 1 min 0 max 9 var a var b".
func parseUCIOption(line string) (Option, bool) {
	f := strings.Fields(line)
	var o Option
	i := 1
	if i >= len(f) || f[i] != "name" {
		return o, false
	}
	i++
	start := i
	for i < len(f) && f[i] != "type" {
		i++
	}
	o.Name = strings.Join(f[start:i], " ")
	isKW := func(s string) bool { return s == "type" || s == "default" || s == "min" || s == "max" || s == "var" }
	for i < len(f) {
		kw := f[i]
		i++
		start := i
		for i < len(f) && !isKW(f[i]) {
			i++
		}
		val := strings.Join(f[start:i], " ")
		switch kw {
		case "type":
			o.Type = val
		case "default":
			if val == "<empty>" {
				val = ""
			}
			o.Default = val
		case "min":
			o.Min = val
		case "max":
			o.Max = val
		case "var":
			o.Vars = append(o.Vars, val)
		}
	}
	return o, o.Name != ""
}
