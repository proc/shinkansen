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

// fakeXBoard speaks just enough XBoard and logs every command it receives.
const fakeXBoard = `#!/bin/sh
log="$(dirname "$0")/log"
while read -r line; do
  echo "$line" >> "$log"
  case "$line" in
    protover*) echo "feature myname=\"Fake\" usermove=0 san=0 done=1" ;;
    go) echo "move e2e4" ;;
    quit) exit 0 ;;
  esac
done
`

// A node limit is "nps N" with one second a move, and no clock: with nps set
// an engine reads its clock in nodes, so a clock sent beside it would be
// taken for a budget of minutes times N nodes.
func TestXBoardNodeLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fake"), []byte(fakeXBoard), 0o755); err != nil {
		t.Fatal(err)
	}
	e, err := New(config.EngineConfig{Protocol: "xboard", Dir: dir, Name: "fake"}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Quit()
	sent := func() []string {
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	search := func(l Limits) []string {
		t.Helper()
		before := len(sent())
		res, err := e.Search(ctx, SearchRequest{WhiteToMove: true, Limits: l})
		if err != nil || res.Move != "e2e4" {
			t.Fatalf("search: %+v, %v", res, err)
		}
		return waitSent(t, sent, "go")[before:]
	}
	got := strings.Join(search(Limits{Nodes: 5000, WTime: 60000, BTime: 60000, InitialMs: 60000}), "|")
	if !strings.Contains(got, "nps 5000|st 1|") {
		t.Errorf("node limit sent as %q, want nps 5000 then st 1", got)
	}
	for _, bad := range []string{"level", "time ", "otim"} {
		if strings.Contains(got, bad) {
			t.Errorf("a clock (%s) was sent with the node limit: %q", bad, got)
		}
	}
	got = strings.Join(search(Limits{WTime: 60000, BTime: 60000, InitialMs: 60000}), "|")
	if strings.Contains(got, "nps") || !strings.Contains(got, "level 0 1:00 0") {
		t.Errorf("clock search sent %q, want a level and no nps", got)
	}
}
