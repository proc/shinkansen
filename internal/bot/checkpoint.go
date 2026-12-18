package bot

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"shinkansen/internal/lichess"
)

// Checkpoints keep a game's trace on disk while it is played, so that a
// loss report still covers the whole game when shinkansen restarts, crashes
// or is stopped in the middle of it:
//
//   - a runner that resumes a game picks up the trace of the earlier runs;
//   - at start, checkpoints of games no longer being played are looked up on
//     lichess, and the lost ones get a report.
//
// A checkpoint is deleted once its game is over and reported.

// CheckpointStore is implemented by stores that keep game checkpoints.
type CheckpointStore interface {
	SaveCheckpoint(botID, gameID string, data []byte) error
	LoadCheckpoint(botID, gameID string) ([]byte, error)
	DeleteCheckpoint(botID, gameID string) error
	ListCheckpoints(botID string) ([]string, error)
}

// RunInfo is one stretch of the game followed by one runner.
type RunInfo struct {
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
	FromPly   int       `json:"from_ply"`         // plies on the board when it joined
	ToPly     int       `json:"to_ply,omitempty"` // and when it stopped
	End       string    `json:"end,omitempty"`    // game over, crashed, bot stopped...
	Panic     string    `json:"panic,omitempty"`
}

type gameCheckpoint struct {
	GameID     string            `json:"game_id"`
	Color      string            `json:"color"`
	Full       *lichess.GameFull `json:"full"`
	FromPly    int               `json:"from_ply"`
	Plies      []PlyTrace        `json:"plies"`
	Pending    *PlyTrace         `json:"pending,omitempty"`
	Log        []GameLogLine     `json:"log"`
	LogDropped int               `json:"log_dropped,omitempty"`
	Counters   GameCounters      `json:"counters"`
	Runs       []RunInfo         `json:"runs"`
	UpdatedAt  time.Time         `json:"updated_at"`
	// Greeted: the hello messages have been sent (or were not due), so a
	// later runner of this game must not send them again.
	Greeted bool `json:"greeted,omitempty"`
}

const checkpointEvery = 5 * time.Second

func (g *gameRunner) checkpointStore() CheckpointStore {
	cs, _ := g.b.lossSaver.(CheckpointStore)
	return cs
}

// snapshotCheckpoint copies the trace. Run goroutine only.
func (g *gameRunner) snapshotCheckpoint(current *RunInfo) *gameCheckpoint {
	t := &g.trace
	cp := &gameCheckpoint{
		GameID: g.id, Color: g.me, Full: g.full, FromPly: max(t.fromPly, 0),
		Plies: append([]PlyTrace(nil), t.plies...), UpdatedAt: time.Now(),
		Runs: append([]RunInfo(nil), t.runs...), Greeted: g.greeted,
	}
	if t.pending != nil {
		p := *t.pending
		cp.Pending = &p
	}
	cp.Runs = append(cp.Runs, *current)
	t.logMu.Lock()
	cp.Log = append([]GameLogLine(nil), t.log...)
	cp.LogDropped = t.logDropped
	cp.Counters = t.ctr
	t.logMu.Unlock()
	return cp
}

// checkpointGreeted reports whether an earlier runner of this game, in this
// process or one before a restart, already greeted it.
func (g *gameRunner) checkpointGreeted() bool {
	cs := g.checkpointStore()
	if cs == nil {
		return false
	}
	data, err := cs.LoadCheckpoint(g.b.id, g.id)
	if err != nil {
		return false
	}
	var cp struct {
		GameID  string `json:"game_id"`
		Greeted bool   `json:"greeted"`
	}
	return json.Unmarshal(data, &cp) == nil && cp.GameID == g.id && cp.Greeted
}

// markGreeted records that the game has been greeted and reports whether it
// already had been by an earlier runner.
func (b *Bot) markGreeted(gameID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.greetedGames[gameID] {
		return true
	}
	if b.greetedGames == nil {
		b.greetedGames = map[string]bool{}
	}
	b.greetedGames[gameID] = true
	return false
}

func (b *Bot) forgetGreeted(gameID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.greetedGames, gameID)
}

// currentRun describes this runner's stretch so far.
func (g *gameRunner) currentRun() RunInfo {
	return RunInfo{StartedAt: g.trace.runStart, FromPly: g.trace.runFrom, ToPly: len(g.state.MoveList())}
}

// checkpoint saves the trace, at most every checkpointEvery unless force
// (then synchronously). Run goroutine only.
func (g *gameRunner) checkpoint(force bool, run *RunInfo) {
	cs := g.checkpointStore()
	if cs == nil || g.full == nil || g.over {
		return
	}
	if !force && time.Since(g.trace.ckLast) < checkpointEvery {
		return
	}
	if run == nil {
		r := g.currentRun()
		run = &r
	}
	cp := g.snapshotCheckpoint(run)
	g.trace.ckLast = time.Now()
	write := func() {
		data, err := json.Marshal(cp)
		if err != nil {
			return
		}
		g.ckMu.Lock()
		defer g.ckMu.Unlock()
		if g.ckClosed {
			return
		}
		if err := cs.SaveCheckpoint(g.b.id, g.id, data); err != nil {
			g.logf("debug", "saving game checkpoint: %v", err)
		}
	}
	if force {
		write()
		return
	}
	if g.ckBusy.CompareAndSwap(false, true) {
		go func() {
			defer g.ckBusy.Store(false)
			write()
		}()
	}
}

// dropCheckpoint deletes the game's checkpoint and stops further writes.
func (g *gameRunner) dropCheckpoint() {
	cs := g.checkpointStore()
	if cs == nil {
		return
	}
	g.ckMu.Lock()
	defer g.ckMu.Unlock()
	g.ckClosed = true
	_ = cs.DeleteCheckpoint(g.b.id, g.id)
}

// resumeCheckpoint takes over the trace of earlier runs of this game, for
// the plies before fromPly. Run goroutine only, at the first state.
func (g *gameRunner) resumeCheckpoint(fromPly int) {
	cs := g.checkpointStore()
	if cs == nil {
		return
	}
	data, err := cs.LoadCheckpoint(g.b.id, g.id)
	if err != nil {
		return
	}
	var cp gameCheckpoint
	if json.Unmarshal(data, &cp) != nil || cp.GameID != g.id {
		return
	}
	g.applyCheckpoint(&cp, fromPly)
	g.logf("info", "Loss report trace: resumed %d traced plies from %d earlier run(s)", len(g.trace.plies), len(cp.Runs))
}

// applyCheckpoint puts a checkpoint's trace before this runner's own: plies
// before beforePly, the log, counters and runs.
func (g *gameRunner) applyCheckpoint(cp *gameCheckpoint, beforePly int) {
	t := &g.trace
	var plies []PlyTrace
	for _, p := range cp.Plies {
		if p.Ply < beforePly {
			plies = append(plies, p)
		}
	}
	t.plies = append(plies, t.plies...)
	if cp.Pending != nil && cp.Pending.Ply < beforePly {
		// A move the earlier run chose but that never reached the board:
		// keep it as an error on the record.
		p := *cp.Pending
		p.Error = strings.TrimPrefix(p.Error+"; ", "; ") + "chosen by an earlier run that stopped before the move was confirmed"
		t.notes = append(t.notes, "an earlier run stopped while choosing or sending its move at ply "+itoa(p.Ply)+": "+p.Error)
		t.plies = append(t.plies, p)
		sort.SliceStable(t.plies, func(i, j int) bool { return t.plies[i].Ply < t.plies[j].Ply })
	}
	t.fromPly = cp.FromPly // the earliest traced ply
	t.runs = append(append([]RunInfo(nil), cp.Runs...), t.runs...)
	t.logMu.Lock()
	t.log = append(append([]GameLogLine(nil), cp.Log...), t.log...)
	t.logDropped += cp.LogDropped
	c := cp.Counters
	t.ctr.EngineRestarts += c.EngineRestarts
	t.ctr.EngineReloads += c.EngineReloads
	t.ctr.StreamReconnects += c.StreamReconnects
	t.ctr.MoveErrors += c.MoveErrors
	t.ctr.RejectedMoves += c.RejectedMoves
	t.ctr.Takebacks += c.Takebacks
	t.ctr.Warnings += c.Warnings
	t.ctr.Errors += c.Errors
	t.logMu.Unlock()
	for _, r := range cp.Runs {
		if r.Panic != "" && t.earlierPanic == "" {
			t.earlierPanic = r.Panic
		}
	}
}

// sweepCheckpoints reports games that were lost while no runner followed
// them: checkpoints of games lichess no longer lists as being played.
func (b *Bot) sweepCheckpoints(ctx context.Context, playing map[string]bool) {
	cs, _ := b.lossSaver.(CheckpointStore)
	if cs == nil {
		return
	}
	ids, err := cs.ListCheckpoints(b.id)
	if err != nil {
		return
	}
	for _, id := range ids {
		b.mu.Lock()
		_, running := b.games[id]
		b.mu.Unlock()
		if running || playing[id] {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		b.reportOrphan(ctx, cs, id)
	}
}

func (b *Bot) reportOrphan(ctx context.Context, cs CheckpointStore, id string) {
	data, err := cs.LoadCheckpoint(b.id, id)
	if err != nil {
		return
	}
	var cp gameCheckpoint
	if json.Unmarshal(data, &cp) != nil || cp.Full == nil {
		_ = cs.DeleteCheckpoint(b.id, id)
		return
	}
	exp, err := b.client.ExportGameJSON(ctx, id)
	if err != nil {
		var he *lichess.HTTPError
		if (errors.As(err, &he) && he.Status == 404) || time.Since(cp.UpdatedAt) > 7*24*time.Hour {
			_ = cs.DeleteCheckpoint(b.id, id)
		}
		b.logf("debug", "checking unfinished game %s: %v", id, err)
		return
	}
	var meta struct {
		Status string `json:"status"`
		Winner string `json:"winner"`
	}
	_ = json.Unmarshal(exp, &meta)
	if meta.Status == "" || meta.Status == "started" || meta.Status == "created" {
		return // not over: a runner will pick it up
	}
	// A loss gets its loss report; a win or a draw is only for the game log.
	result := "loss"
	switch {
	case meta.Status == "aborted" || meta.Status == "noStart":
		result = "aborted"
	case meta.Winner == "":
		result = "draw"
	case meta.Winner == cp.Color:
		result = "win"
	}
	g := newGameRunner(b, id)
	if result == "aborted" || (result != "loss" && g.gameLogSaver() == nil) {
		_ = cs.DeleteCheckpoint(b.id, id)
		return
	}
	g.full, g.me = cp.Full, cp.Color
	if cp.Full.CreatedAt > 0 {
		g.view_.StartedAt = time.UnixMilli(cp.Full.CreatedAt)
	}
	g.trace.fromPly = cp.FromPly
	g.trace.runStart = time.Time{}
	g.applyCheckpoint(&cp, 1<<30)
	// The moves are known up to the last traced ply when the trace starts
	// at the first move; lichess_export has the full game either way.
	var moves []string
	for i, p := range g.trace.plies {
		if p.Ply != i {
			moves = nil
			break
		}
		moves = append(moves, p.Move)
	}
	g.state = lichess.GameState{Moves: strings.Join(moves, " "), Status: meta.Status, Winner: meta.Winner}
	g.rebuildBoard()
	g.trace.lichess = exp
	g.trace.notes = append(g.trace.notes, "shinkansen was not following the game when it ended (stopped, crashed or restarted): "+
		"the trace ends at the last ply a runner saw; lichess_export has the whole game with lichess's clocks")
	g.trace.skipCurrentRun = true
	g.over = true
	g.writeReport(&g.state, result, "", "")
	_ = cs.DeleteCheckpoint(b.id, id)
}
