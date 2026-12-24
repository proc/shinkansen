package lichesstest

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
)

// EngineOpts scripts the fake UCI engine.
type EngineOpts struct {
	// Delay is how long it thinks before each move.
	Delay time.Duration
	// Ponder makes it name a ponder move with every move (DefaultPick, which
	// scripted opponents play too: every ponder is a hit). PonderMiss makes
	// it name a move the opponent will not play.
	Ponder, PonderMiss bool
	// DieAt makes the process exit without a move at its Nth search (1 is
	// the first; 0: never). HangAt makes it never answer that search, not
	// even after stop. IllegalAt makes it answer that search with a move
	// that is not legal.
	DieAt, HangAt, IllegalAt int
	// StaleAt makes it answer its Nth stop of a ponder search late, by
	// StaleDelay, the way a slow engine does.
	StaleAt    int
	StaleDelay time.Duration
}

// fakeFlag is the command-line flag that turns a test binary into the engine.
const fakeFlag = "--fake-uci="

// RunFakeEngineIfAsked turns the process into the fake UCI engine when it
// was started as one. Every test package that uses FakeEngine calls it first
// thing in TestMain: the engine is the test binary itself.
func RunFakeEngineIfAsked() {
	for _, a := range os.Args[1:] {
		if v, ok := strings.CutPrefix(a, fakeFlag); ok {
			runFakeUCI(v)
			os.Exit(0)
		}
	}
}

// FakeEngine is the configuration of a fake UCI engine and the file it logs
// its conversation to (see EngineLog).
func FakeEngine(t testing.TB, o EngineOpts) (config.EngineConfig, string) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "engine.log")
	v := url.Values{"log": {log}}
	set := func(k string, n int64) {
		if n != 0 {
			v.Set(k, strconv.FormatInt(n, 10))
		}
	}
	set("delay", o.Delay.Milliseconds())
	set("die", int64(o.DieAt))
	set("hang", int64(o.HangAt))
	set("illegal", int64(o.IllegalAt))
	set("stale", int64(o.StaleAt))
	set("staledelay", o.StaleDelay.Milliseconds())
	if o.Ponder {
		v.Set("ponder", "1")
	}
	if o.PonderMiss {
		v.Set("pondermiss", "1")
	}
	return config.EngineConfig{
		Protocol: "uci", Name: exe, WorkingDir: filepath.Dir(log), Ponder: o.Ponder || o.PonderMiss,
		EngineOptions: map[string]any{"fake-uci": v.Encode()},
	}, log
}

// EngineLog reads a fake engine's log: "< line" for what it was sent,
// "> line" for what it answered, and "! text" where the bot broke the UCI
// protocol (see Violations).
func EngineLog(t testing.TB, path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading engine log: %v", err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// Violations are the protocol violations in an engine log.
func Violations(log []string) []string {
	var out []string
	for _, l := range log {
		if strings.HasPrefix(l, "! ") {
			out = append(out, l)
		}
	}
	return out
}

// Sent are the lines of an engine log the bot sent that start with prefix.
func Sent(log []string, prefix string) []string {
	var out []string
	for _, l := range log {
		if s, ok := strings.CutPrefix(l, "< "); ok && strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	return out
}

type fakeUCI struct {
	opt     url.Values
	logMu   sync.Mutex
	logFile *os.File
	out     *bufio.Writer

	game      *chess.Game
	ply       int
	searching bool
	ponder    bool // the running search is a ponder search
	searches  int  // searches that were not ponder searches
	stops     int  // stops of ponder searches
	hung      bool
}

func (e *fakeUCI) n(k string) int {
	n, _ := strconv.Atoi(e.opt.Get(k))
	return n
}

func (e *fakeUCI) log(prefix, line string) {
	if e.logFile == nil {
		return
	}
	e.logMu.Lock()
	fmt.Fprintf(e.logFile, "%s %s\n", prefix, line)
	e.logMu.Unlock()
}

func (e *fakeUCI) say(line string) {
	e.log(">", line)
	fmt.Fprintln(e.out, line)
	e.out.Flush()
}

func (e *fakeUCI) setPosition(f []string) {
	opts := []func(*chess.Game){chess.UseNotation(chess.UCINotation{})}
	i := 1
	if len(f) > 1 && f[1] == "fen" {
		j := 2
		for j < len(f) && f[j] != "moves" {
			j++
		}
		if fen, err := chess.FEN(strings.Join(f[2:j], " ")); err == nil {
			opts = append(opts, fen)
		} else {
			e.log("!", "bad FEN: "+strings.Join(f[2:j], " "))
		}
		i = j
	} else {
		i = 2
	}
	e.game, e.ply = chess.NewGame(opts...), 0
	if i < len(f) && f[i] == "moves" {
		for _, m := range f[i+1:] {
			if err := e.game.MoveStr(m); err != nil {
				e.log("!", "illegal move in position command: "+m)
				return
			}
			e.ply++
		}
	}
}

// bestmove is the answer to the search of the current position.
func (e *fakeUCI) bestmove(illegal bool) string {
	pos := e.game.Position()
	m := DefaultPick(pos, e.ply)
	if m == nil {
		return "bestmove 0000"
	}
	enc := chess.UCINotation{}
	move := enc.Encode(pos, m)
	if illegal {
		return "bestmove a1a1"
	}
	out := "bestmove " + move
	if e.opt.Get("ponder") != "" || e.opt.Get("pondermiss") != "" {
		next := pos.Update(m)
		if vm := next.ValidMoves(); len(vm) > 0 {
			reply := DefaultPick(next, e.ply+1)
			if e.opt.Get("pondermiss") != "" {
				reply = vm[((e.ply+1)*7+4)%len(vm)]
			}
			out += " ponder " + enc.Encode(next, reply)
		}
	}
	e.say(fmt.Sprintf("info depth 5 seldepth 7 score cp 12 nodes 1000 nps 100000 time 10 pv %s", move))
	return out
}

func runFakeUCI(arg string) {
	e := &fakeUCI{out: bufio.NewWriter(os.Stdout), game: chess.NewGame(chess.UseNotation(chess.UCINotation{}))}
	e.opt, _ = url.ParseQuery(arg)
	if p := e.opt.Get("log"); p != "" {
		e.logFile, _ = os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	delay := time.Duration(e.n("delay")) * time.Millisecond
	var answer <-chan time.Time // fires when the running search is done
	var illegal bool
	finish := func() {
		e.searching, e.ponder, answer = false, false, nil
		e.say(e.bestmove(illegal))
		illegal = false
	}
	for {
		select {
		case <-answer:
			finish()
		case line, ok := <-lines:
			if !ok {
				return
			}
			e.log("<", line)
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			switch f[0] {
			case "uci":
				e.say("id name FakeFish 1.0")
				e.say("id author lichesstest")
				e.say("option name Threads type spin default 1 min 1 max 64")
				e.say("option name Hash type spin default 16 min 1 max 1024")
				e.say("option name Ponder type check default false")
				e.say("uciok")
			case "isready":
				e.say("readyok")
			case "ucinewgame", "setoption", "position":
				if e.searching {
					e.log("!", f[0]+" while searching: "+line)
				}
				if f[0] == "position" {
					e.setPosition(f)
				}
			case "go":
				if e.searching {
					e.log("!", "go while searching: "+line)
					continue
				}
				e.searching = true
				if len(f) > 1 && f[1] == "ponder" {
					e.ponder = true
					continue // until ponderhit or stop
				}
				e.searches++
				switch e.searches {
				case e.n("die"):
					e.log(">", "(exiting without a move)")
					os.Exit(1)
				case e.n("hang"):
					e.hung = true
					continue
				case e.n("illegal"):
					illegal = true
				}
				answer = time.After(delay)
			case "ponderhit":
				if !e.searching || !e.ponder {
					e.log("!", "ponderhit without a ponder search")
					continue
				}
				e.ponder = false
				e.searches++
				switch e.searches {
				case e.n("die"):
					e.log(">", "(exiting without a move)")
					os.Exit(1)
				case e.n("hang"):
					e.hung = true
					continue
				case e.n("illegal"):
					illegal = true
				}
				answer = time.After(delay)
			case "stop":
				if !e.searching || e.hung {
					continue
				}
				if e.ponder {
					e.stops++
					if e.stops == e.n("stale") {
						// A slow engine: the answer to this stop comes late.
						e.ponder = false
						answer = time.After(time.Duration(e.n("staledelay")) * time.Millisecond)
						continue
					}
				}
				finish()
			case "quit":
				return
			}
		}
	}
}
