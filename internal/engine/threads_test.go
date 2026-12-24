package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"shinkansen/internal/config"
)

// fakeUCI is a shell script that speaks just enough UCI and writes every
// command it receives to a file named log beside it. A ponder search runs
// until stop; any other search answers at once.
const fakeUCI = `#!/bin/sh
log="$(dirname "$0")/log"
while read -r line; do
  echo "$line" >> "$log"
  case "$line" in
    uci) echo "id name Fake"; echo "option name Threads type spin default 1 min 1 max 8"; echo "option name Ponder type check default false"; echo "uciok" ;;
    isready) echo "readyok" ;;
    "go ponder"*) ;;
    go*) echo "bestmove e2e4 ponder e7e5" ;;
    stop) echo "bestmove e2e4" ;;
    quit) exit 0 ;;
  esac
done
`

// fakeUCIScript is the script startFakeUCI runs.
var fakeUCIScript = fakeUCI

func startFakeUCI(t *testing.T, opts map[string]any) (*uciEngine, func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fake"), []byte(fakeUCIScript), 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := New(config.EngineConfig{Protocol: "uci", Dir: dir, Name: "fake", Ponder: true, UCIOptions: opts}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Quit)
	sent := func() []string {
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return e.(*uciEngine), sent
}

// waitSent waits until the engine has received the commands in want, in
// that order (other commands may come between them), and returns all it got.
func waitSent(t *testing.T, sent func() []string, want ...string) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := sent()
		i := 0
		for _, l := range got {
			if i < len(want) && strings.HasPrefix(l, want[i]) {
				i++
			}
		}
		if i == len(want) {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("engine got\n  %s\nwant, in order,\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSetThreadsIdle(t *testing.T) {
	e, sent := startFakeUCI(t, map[string]any{"Threads": 2})
	if !e.SetThreads(6) {
		t.Fatal("engine with a Threads option should accept SetThreads")
	}
	if e.Threads() != 2 {
		t.Fatalf("Threads() = %d before any change, want the configured 2", e.Threads())
	}
	waitSent(t, sent, "setoption name Threads value 2", "setoption name Threads value 6")
	if e.syncThreads(); e.Threads() != 6 {
		t.Fatalf("Threads() = %d, want 6", e.Threads())
	}
	// Above the option's maximum: clamped.
	e.SetThreads(64)
	waitSent(t, sent, "setoption name Threads value 6", "setoption name Threads value 8")
	// 0 restores the configured value.
	e.SetThreads(0)
	waitSent(t, sent, "setoption name Threads value 8", "setoption name Threads value 2")
	if e.syncThreads(); e.Threads() != 2 {
		t.Fatalf("Threads() = %d after restoring, want 2", e.Threads())
	}
}

// While the engine ponders, a new thread count stops the ponder search, sets
// the option and starts the same ponder search again; the next ponder hit
// still converts it.
func TestSetThreadsWhilePondering(t *testing.T) {
	e, sent := startFakeUCI(t, nil)
	req := SearchRequest{Limits: Limits{WTime: 60000, BTime: 60000}, WhiteToMove: true, Ponder: true}
	res, err := e.Search(context.Background(), req)
	if err != nil || res.Move != "e2e4" {
		t.Fatalf("search: %v %+v", err, res)
	}
	if !e.Pondering() {
		t.Fatal("engine should be pondering")
	}
	e.SetThreads(3)
	waitSent(t, sent, "go ponder", "stop", "setoption name Threads value 3", "position startpos moves e2e4 e7e5", "go ponder")
	deadline := time.Now().Add(5 * time.Second)
	for !e.Pondering() {
		if time.Now().After(deadline) {
			t.Fatal("ponder search was not restarted")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The expected reply arrives: a ponder hit, not a fresh search. The fake
	// engine only answers a ponder search on stop, so end it through ctx.
	req.Moves = []string{"e2e4", "e7e5"}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := e.Search(ctx, req); err != nil {
		t.Fatal(err)
	}
	waitSent(t, sent, "setoption name Threads value 3", "go ponder", "ponderhit")
}

func TestSetThreadsUnsupported(t *testing.T) {
	e, _ := startFakeUCI(t, nil)
	delete(e.opts, "threads")
	if e.SetThreads(4) {
		t.Fatal("engine without a Threads option should refuse SetThreads")
	}
}

// startThinkingUCI starts a fakeUCI whose searches on the clock run until
// stop too, and whose fixed-time searches take half a second.
func startThinkingUCI(t *testing.T) (*uciEngine, func() []string) {
	t.Helper()
	old := fakeUCIScript
	fakeUCIScript = strings.Replace(fakeUCI, `    go*) echo`, `    "go movetime"*) sleep 0.5; echo "bestmove d2d4" ;;
    "go wtime"*) ;;
    go*) echo`, 1)
	t.Cleanup(func() { fakeUCIScript = old })
	return startFakeUCI(t, map[string]any{"Threads": 2})
}

type searched struct {
	res *Result
	err error
}

func goSearch(ctx context.Context, e *uciEngine, req SearchRequest) chan searched {
	done := make(chan searched, 1)
	go func() {
		res, err := e.Search(ctx, req)
		done <- searched{res, err}
	}()
	return done
}

func countSent(lines []string, prefix string) int {
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

// Threads are taken from a search for a move at once: it is stopped and
// started again on the same position with what is left of the clock. Handing
// threads back waits for the move.
func TestSetFewerThreadsWhileSearching(t *testing.T) {
	e, sent := startThinkingUCI(t)
	e.SetThreads(8)
	waitSent(t, sent, "setoption name Threads value 8")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := SearchRequest{Moves: []string{"e2e4"}, Limits: Limits{WTime: 60000, BTime: 60000}, Lag: 40, ClockStart: time.Now()}
	done := goSearch(ctx, e, req)
	waitSent(t, sent, "position startpos moves e2e4", "go wtime")
	time.Sleep(300 * time.Millisecond)

	e.SetThreads(4)
	got := waitSent(t, sent, "go wtime", "stop", "setoption name Threads value 4", "position startpos moves e2e4", "go wtime")
	var w, b int64
	last := got[len(got)-1]
	if _, err := fmt.Sscanf(last, "go wtime %d btime %d", &w, &b); err != nil {
		t.Fatalf("%q: %v", last, err)
	}
	if w != 60000 || b > 59660 || b < 55000 {
		t.Errorf("restarted with %q: want our clock less the 300 ms searched and the lag", last)
	}
	if e.Threads() != 4 {
		t.Errorf("Threads() = %d, want 4", e.Threads())
	}
	select {
	case r := <-done:
		t.Fatalf("Search returned the stopped search's move: %+v %v", r.res, r.err)
	default:
	}

	// More threads: not before the search is over.
	e.SetThreads(8)
	time.Sleep(200 * time.Millisecond)
	if n := countSent(sent(), "stop"); n != 1 {
		t.Fatalf("%d stops, want 1: a search is not interrupted to give it threads", n)
	}
	cancel()
	if r := <-done; r.err != nil || r.res.Move != "e2e4" {
		t.Fatalf("search: %+v %v", r.res, r.err)
	}
	waitSent(t, sent, "setoption name Threads value 4", "stop", "setoption name Threads value 8")
}

// A search that a ponder hit began gives up its threads as well.
func TestSetFewerThreadsAfterPonderHit(t *testing.T) {
	e, sent := startThinkingUCI(t)
	e.SetThreads(8)
	waitSent(t, sent, "setoption name Threads value 8")
	req := SearchRequest{Limits: Limits{WTime: 60000, BTime: 60000}, WhiteToMove: true, Ponder: true}
	e.smu.Lock() // as Search leaves it after a move
	e.ponderKey, e.ponderGo = "position startpos moves e2e4 e7e5", "go ponder wtime 60000 btime 60000"
	_ = e.p.send(e.ponderKey)
	_ = e.p.send(e.ponderGo)
	e.pondering = true
	e.ponderNow.Store(true)
	e.smu.Unlock()
	req.Moves = []string{"e2e4", "e7e5"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := goSearch(ctx, e, req)
	waitSent(t, sent, "go ponder", "ponderhit")
	e.SetThreads(4)
	waitSent(t, sent, "ponderhit", "stop", "setoption name Threads value 4", "position startpos moves e2e4 e7e5", "go wtime")
	cancel()
	if r := <-done; r.err != nil || r.res.PonderHit {
		t.Fatalf("search: %+v %v, want a move that is no ponder hit", r.res, r.err)
	}
}

// A search that is short of time or runs for a fixed time is left alone; its
// threads go when it has moved.
func TestSetFewerThreadsLeavesShortSearches(t *testing.T) {
	for name, l := range map[string]Limits{
		"little time": {WTime: 9000, BTime: 60000},
		"fixed time":  {MoveTime: 500},
	} {
		t.Run(name, func(t *testing.T) {
			e, sent := startThinkingUCI(t)
			e.SetThreads(8)
			waitSent(t, sent, "setoption name Threads value 8")
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			done := goSearch(ctx, e, SearchRequest{Limits: l, WhiteToMove: true})
			waitSent(t, sent, "go ")
			e.SetThreads(4)
			if r := <-done; r.err != nil {
				t.Fatal(r.err)
			}
			got := waitSent(t, sent, "go ", "setoption name Threads value 4")
			if n := countSent(got, "go "); n != 1 {
				t.Errorf("%d searches, want 1:\n  %s", n, strings.Join(got, "\n  "))
			}
		})
	}
}

// A restarted search does not get a whole new think: it is stopped once it
// has had about a move's worth of the clock.
func TestRestartedSearchIsLimited(t *testing.T) {
	e, sent := startThinkingUCI(t)
	e.SetThreads(8)
	waitSent(t, sent, "setoption name Threads value 8")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := goSearch(ctx, e, SearchRequest{Limits: Limits{WTime: 20000, BTime: 20000}, WhiteToMove: true})
	waitSent(t, sent, "go wtime")
	e.SetThreads(4)
	waitSent(t, sent, "setoption name Threads value 4", "go wtime")
	start := time.Now()
	if r := <-done; r.err != nil || r.res.Move != "e2e4" {
		t.Fatalf("search: %+v %v", r.res, r.err)
	}
	if d := time.Since(start); d < 200*time.Millisecond || d > 3*time.Second {
		t.Errorf("restarted search ran %v, want about 0.5 s of a 20 s clock", d)
	}
	for _, c := range []struct {
		l    Limits
		want time.Duration
	}{
		{Limits{WTime: 120000}, 3 * time.Second},
		{Limits{WTime: 120000, WInc: 2000}, 5 * time.Second},
		{Limits{WTime: 12000, WInc: 30000}, 6 * time.Second}, // never over half the clock
	} {
		if got := restartTime(c.l, true); got != c.want {
			t.Errorf("restartTime(%+v) = %v, want %v", c.l, got, c.want)
		}
	}
}
