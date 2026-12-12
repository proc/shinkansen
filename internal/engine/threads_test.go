package engine

import (
	"context"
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

func startFakeUCI(t *testing.T, opts map[string]any) (*uciEngine, func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fake"), []byte(fakeUCI), 0o755); err != nil {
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
