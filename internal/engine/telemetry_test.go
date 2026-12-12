package engine

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"shinkansen/internal/config"
)

func TestTelemetryJSON(t *testing.T) {
	for line, want := range map[string]string{
		`info string esper telemetry {"v":3}`:    `{"v":3}`,
		`info string Esper telemetry {"kind":1}`: `{"kind":1}`,
		`info string book move e4`:               "",
		`info string a b telemetry {"v":3}`:      "",
		`info depth 3`:                           "",
	} {
		if got := telemetryJSON(line); got != want {
			t.Errorf("telemetryJSON(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestSyzygyPieces(t *testing.T) {
	for line, want := range map[string]int{
		"info string Syzygy tablebases loaded: up to 6 pieces":                          6,
		"info string no Syzygy tablebases found in /tb":                                 0,
		"info string Found 510 WDL and 510 DTZ tablebase files (up to 5-man).":          5,
		"info string Found 1510 WDL and 1510 DTZ Syzygy tablebase files (up to 7-man).": 7,
	} {
		n, ok := syzygyPieces(line)
		if !ok || n != want {
			t.Errorf("syzygyPieces(%q) = %d, %v; want %d", line, n, ok, want)
		}
	}
	if _, ok := syzygyPieces("info string loaded network: x"); ok {
		t.Error("unrelated info string read as tablebases")
	}
}

func TestApplyTelemetry(t *testing.T) {
	var tel Telemetry
	if !applyTelemetry(&tel, `{"v":3,"kind":"book","move":"e2e4","source":"prep","book":"Esper book"}`) {
		t.Fatal("book line not reported as a book move")
	}
	if tel.Book == nil || tel.Book.Move != "e2e4" || tel.Book.Source != "prep" || tel.Book.Book != "Esper book" {
		t.Fatalf("book = %+v", tel.Book)
	}
	applyTelemetry(&tel, `{"v":2,"kind":"tick","t":300,"threads":[12,11],"act":[],"best":"d2d4",`+
		`"root":[{"m":"d2d4","e":0.6123,"s":"cp 31"},{"m":"c2c4","e":0.2,"s":"mate -4"},{"m":"g1f3","e":0.01,"s":null}],`+
		`"tm":{"soft":900,"hard":2700,"target":1100,"falling":1.0,"reduction":1.0,"instability":1.0,"effort":0.5,"bmc":0.0}}`)
	if len(tel.ThreadDepths) != 2 || tel.ThreadDepths[0] != 12 {
		t.Errorf("thread depths = %v", tel.ThreadDepths)
	}
	if len(tel.Root) != 3 || tel.Root[0].Move != "d2d4" || tel.Root[0].Score.String() != "+0.31" ||
		tel.Root[1].Score.String() != "#-4" || tel.Root[2].Score != nil {
		t.Errorf("root = %+v", tel.Root)
	}
	if tel.Time == nil || tel.Time.Soft != 900 || tel.Time.Hard != 2700 || tel.Time.Target != 1100 {
		t.Errorf("time = %+v", tel.Time)
	}
	applyTelemetry(&tel, `{"v":2,"kind":"iter","threads":[13,12],"root":[],"tm":null}`)
	if tel.Time != nil || len(tel.Root) != 0 || tel.Book == nil {
		t.Errorf("after iter without time manager: %+v", tel)
	}
}

// fakeTelemetryUCI has a Telemetry option and answers go with a book move
// and its telemetry line once Telemetry is on.
const fakeTelemetryUCI = `#!/bin/sh
telem=false
while read -r line; do
  case "$line" in
    uci) echo "id name Fake"; echo "option name Telemetry type check default false"; echo "option name SyzygyPath type string default <empty>"; echo "uciok" ;;
    "setoption name Telemetry value true") telem=true ;;
    "setoption name SyzygyPath"*) echo "info string Syzygy tablebases loaded: up to 6 pieces" ;;
    isready) echo "readyok" ;;
    go*)
      if [ "$telem" = true ]; then echo 'info string esper telemetry {"v":3,"kind":"book","move":"e2e4","source":"book","book":"gm2600"}'; fi
      echo "bestmove e2e4" ;;
    quit) exit 0 ;;
  esac
done
`

func startFakeTelemetry(t *testing.T, opts map[string]any) *uciEngine {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fake"), []byte(fakeTelemetryUCI), 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := New(config.EngineConfig{Protocol: "uci", Dir: dir, Name: "fake", UCIOptions: opts}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Quit)
	return e.(*uciEngine)
}

func TestTelemetryEnabled(t *testing.T) {
	e := startFakeTelemetry(t, map[string]any{"SyzygyPath": "/tb"})
	if err := e.NewGame("standard"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Search(context.Background(), SearchRequest{Limits: Limits{MoveTime: 100}}); err != nil {
		t.Fatal(err)
	}
	// The telemetry line comes before bestmove, so it is in by now.
	tel := e.Telemetry()
	if !tel.Enabled || tel.SyzygyPieces != 6 || tel.BookMoves != 1 || tel.Book == nil || tel.Book.Book != "gm2600" {
		t.Fatalf("telemetry = %+v", tel)
	}
	if err := e.NewGame("standard"); err != nil {
		t.Fatal(err)
	}
	if tel := e.Telemetry(); tel.Book != nil || tel.BookMoves != 0 || tel.SyzygyPieces != 6 {
		t.Fatalf("after a new game: %+v", tel)
	}
}

func TestTelemetryConfiguredOff(t *testing.T) {
	e := startFakeTelemetry(t, map[string]any{"Telemetry": false})
	if _, err := e.Search(context.Background(), SearchRequest{Limits: Limits{MoveTime: 100}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if tel := e.Telemetry(); tel.Enabled || tel.Book != nil {
		t.Fatalf("telemetry configured off but got %+v", tel)
	}
}
