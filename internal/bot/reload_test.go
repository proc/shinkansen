package bot

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/notnil/chess"

	"shinkansen/internal/config"
	"shinkansen/internal/engine"
)

// Reloading the engine mid-game interrupts a stuck search and the game goes
// on with the engine the config now names.
func TestReloadEngineMidSearch(t *testing.T) {
	engine.RegisterHomemade("TestHang", func(ctx context.Context, _ *chess.Game, _ engine.SearchRequest, _ map[string]any) (*engine.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	f := &fakeLichess{
		t: t, accepted: make(chan string, 1), declined: map[string]string{}, botMoves: make(chan string, 1),
		board: chess.NewGame(chess.UseNotation(chess.UCINotation{})), plies: 16,
	}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()

	cfg := config.Default()
	cfg.Name, cfg.Token, cfg.URL = "test", "test-token", srv.URL+"/"
	cfg.Engine = config.EngineConfig{Protocol: "homemade", Name: "TestHang"}
	b := New("test", cfg, NewHub())
	finished := make(chan GameRecord, 1)
	b.OnGameFinished = func(r GameRecord) { finished <- r }
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { b.Stop(false); b.Wait() }()

	// Wait for the hanging engine to be thinking about the first move.
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := b.Snapshot()
		if len(s.Games) == 1 && s.Games[0].Thinking && s.Games[0].Engine == "TestHang" {
			if g := s.Games[0]; g.Rating != 1500 || g.OpponentRating != 1600 {
				t.Errorf("ratings: ours %d, opponent's %d", g.Rating, g.OpponentRating)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("game never started thinking")
		}
		time.Sleep(20 * time.Millisecond)
	}

	cfg2 := *b.Config()
	cfg2.Engine = config.EngineConfig{Protocol: "homemade", Name: "MaterialSearch", HomemadeOptions: map[string]any{"depth": 2}}
	b.SetConfig(&cfg2)
	if err := b.GameAction(context.Background(), "g1", "reload-engine", ""); err != nil {
		t.Fatal(err)
	}

	select {
	case r := <-finished:
		if r.Result != "win" || r.Moves < 8 {
			t.Errorf("unexpected record %+v", r)
		}
	case <-time.After(30 * time.Second):
		for _, e := range b.Logs() {
			t.Log(e.Message)
		}
		t.Fatal("game did not finish after reload")
	}
	if err := b.GameAction(context.Background(), "nope", "reload-engine", ""); err == nil {
		t.Error("reloading an unknown game should fail")
	}
}
