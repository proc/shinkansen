package bot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// onChat implements lichess-bot's conversation commands.
func (g *gameRunner) onChat(ctx context.Context, line *lichess.ChatLine) {
	g.addChat(line.Room, line.Username, line.Text)
	me := g.b.username()
	if strings.EqualFold(line.Username, me) || strings.EqualFold(line.Username, "lichess") {
		return
	}
	text := strings.TrimSpace(line.Text)
	if !strings.HasPrefix(text, "!") {
		return
	}
	cmd := strings.ToLower(strings.Fields(text[1:] + " ")[0])
	reply := func(msg string) {
		if err := g.b.client.Chat(ctx, g.id, line.Room, msg); err != nil {
			g.logf("warn", "chat: %v", err)
			return
		}
		g.addChat(line.Room, me, msg)
	}
	switch cmd {
	case "commands", "help":
		reply("Supported commands: !wait (wait a minute for my first move), !name, !howto, !eval, !queue")
	case "wait":
		if len(g.state.MoveList()) < 2 {
			g.abortDeadline = time.Now().Add(60 * time.Second)
			reply("Waiting 60 seconds...")
		} else {
			reply("Too late to wait!")
		}
	case "name":
		name := "engine"
		if g.eng != nil {
			name = g.eng.Name()
		}
		reply(fmt.Sprintf("%s running %s (shinkansen v%s)", me, name, Version))
	case "howto":
		reply("How to run: check out 'Lichess Bot API'")
	case "eval":
		if line.Room != "spectator" {
			reply("I don't tell that to my opponent, sorry.")
			return
		}
		reply(g.evalString())
	case "queue":
		g.b.mu.Lock()
		var names []string
		for _, q := range g.b.queue {
			names = append(names, q.c.ChallengerName())
		}
		g.b.mu.Unlock()
		if len(names) == 0 {
			reply("No challenges queued.")
		} else {
			reply("Challenge queue: " + strings.Join(names, ", "))
		}
	}
}

func (g *gameRunner) evalString() string {
	v := g.view()
	if v.Eval == "" && g.eng != nil {
		in := g.eng.LastInfo()
		if in.Score != nil {
			v.Eval, v.Depth, v.NPS = in.Score.String(), in.Depth, in.NPS
		}
	}
	if v.Eval == "" {
		return "No evaluation available yet."
	}
	parts := []string{"Eval: " + v.Eval}
	if v.Depth > 0 {
		parts = append(parts, fmt.Sprintf("Depth: %d", v.Depth))
	}
	if v.NPS > 0 {
		parts = append(parts, fmt.Sprintf("Speed: %dkn/s", v.NPS/1000))
	}
	if v.MoveSource != "" && v.MoveSource != "engine" {
		parts = append(parts, "Source: "+v.MoveSource)
	}
	return strings.Join(parts, ", ")
}

var unsafeFileChars = regexp.MustCompile(`[^\w .+()\-]`)

func (g *gameRunner) savePGN(cfg *config.Config) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	time.Sleep(2 * time.Second) // let lichess finalise the game record
	pgn, err := g.b.client.ExportPGN(ctx, g.id)
	if err != nil {
		g.logf("warn", "export PGN: %v", err)
		return
	}
	if err := os.MkdirAll(cfg.PGNDirectory, 0o755); err != nil {
		g.logf("warn", "pgn dir: %v", err)
		return
	}
	me := g.b.username()
	opp := g.opponent().Name
	var name string
	switch cfg.PGNFileGrouping {
	case "opponent":
		name = fmt.Sprintf("%s games vs. %s.pgn", me, opp)
	case "all":
		name = fmt.Sprintf("%s games.pgn", me)
	default:
		w, b := g.full.White.Name, g.full.Black.Name
		name = fmt.Sprintf("%s vs %s - %s.pgn", w, b, g.id)
	}
	name = unsafeFileChars.ReplaceAllString(name, "_")
	f, err := os.OpenFile(filepath.Join(cfg.PGNDirectory, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		g.logf("warn", "write PGN: %v", err)
		return
	}
	defer f.Close()
	_, _ = f.WriteString(strings.TrimSpace(pgn) + "\n\n")
	g.logf("info", "Saved PGN to %s", f.Name())
}
