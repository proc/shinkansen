package bot

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"shinkansen/internal/config"
	"shinkansen/internal/lichess"
)

// chatLimit is the longest message lichess accepts in game chat.
const chatLimit = 140

// chatCommand is one "!name" command players and spectators can type.
type chatCommand struct {
	names []string // the first is shown in !help
	help  string
	// spectators: answer only in the spectator room (things the opponent
	// should not learn mid-game).
	spectators bool
	run        func(g *gameRunner, args []string) string
}

// chatCommands lists the commands in the order !help shows them.
var chatCommands = []chatCommand{
	{names: []string{"help", "commands"}, help: "this list, or !help <command>"}, // answered by chatReply
	{names: []string{"wait"}, help: "wait a minute for my first move", run: (*gameRunner).cmdWait},
	{names: []string{"name", "engine"}, help: "what I'm running", run: (*gameRunner).cmdName},
	{names: []string{"eval"}, help: "my evaluation (spectators)", spectators: true, run: func(g *gameRunner, _ []string) string { return g.evalString() }},
	{names: []string{"pv", "plan"}, help: "the line I expect (spectators)", spectators: true, run: (*gameRunner).cmdPV},
	{names: []string{"opening"}, help: "the opening we're in", run: (*gameRunner).cmdOpening},
	{names: []string{"clock", "time"}, help: "both clocks", run: (*gameRunner).cmdClock},
	{names: []string{"move"}, help: "move number and who's to play", run: (*gameRunner).cmdMove},
	{names: []string{"ratings", "rating"}, help: "both ratings", run: (*gameRunner).cmdRatings},
	{names: []string{"record", "stats", "score"}, help: "my results since I started", run: (*gameRunner).cmdRecord},
	{names: []string{"h2h", "vs"}, help: "our recent games against each other", run: (*gameRunner).cmdH2H},
	{names: []string{"uptime"}, help: "how long I've been running", run: (*gameRunner).cmdUptime},
	{names: []string{"lag", "ping"}, help: "my connection to lichess", run: (*gameRunner).cmdLag},
	{names: []string{"queue"}, help: "challenges waiting", run: (*gameRunner).cmdQueue},
	{names: []string{"fortune", "wisdom"}, help: "a chess fortune cookie", run: func(*gameRunner, []string) string { return chatFortunes[rand.IntN(len(chatFortunes))] }},
	{names: []string{"coin", "flip"}, help: "heads or tails", run: func(*gameRunner, []string) string { return [...]string{"Heads!", "Tails!"}[rand.IntN(2)] }},
	{names: []string{"gg"}, help: "good game", run: func(*gameRunner, []string) string { return "gg! Thanks for the game." }},
	{names: []string{"howto"}, help: "how to run a bot", run: func(*gameRunner, []string) string {
		return "How to run: check out 'Lichess Bot API'. I run on shinkansen."
	}},
}

var chatFortunes = []string{
	"A knight on the rim is a knight with nothing to do.",
	"The pawn you didn't take will not come back to apologise.",
	"Every endgame begins with a trade you thought was harmless.",
	"Your clock is a piece too. Don't hang it.",
	"Castle early, worry later. Or worry early and castle anyway.",
	"Two bishops walk into an open position. The bar is never the same.",
	"Fortune favours the side with the passed pawn.",
	"A threat you see is a move you don't have to make.",
	"Look for checks, captures and threats. Then look again.",
	"The rook belongs on the open file, and so do your hopes.",
	"Somewhere, a queen is being traded for two rooks and regretting it.",
	"Lucky numbers: 1. e4, 1. d4, and a draw by repetition.",
	"You will soon meet a tall, dark knight fork.",
	"Patience: the pawn moves one square at a time and still becomes a queen.",
}

func lookupChatCommand(name string) *chatCommand {
	for i := range chatCommands {
		for _, n := range chatCommands[i].names {
			if n == name {
				return &chatCommands[i]
			}
		}
	}
	return nil
}

// helpText lists every command; chatChunks splits it to fit the chat.
func helpText() string {
	names := make([]string, len(chatCommands))
	for i, c := range chatCommands {
		names[i] = "!" + c.names[0]
	}
	return "Commands: " + strings.Join(names, ", ") + ". Try !help <command> for details."
}

// chatChunks splits msg into messages of at most chatLimit bytes, breaking
// between words.
func chatChunks(msg string) []string {
	var out []string
	cur := ""
	for _, w := range strings.Fields(msg) {
		if len(w) > chatLimit {
			w = w[:chatLimit]
		}
		if cur != "" && len(cur)+1+len(w) > chatLimit {
			out = append(out, cur)
			cur = ""
		}
		if cur != "" {
			cur += " "
		}
		cur += w
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// onChat implements lichess-bot's conversation commands, and a few more.
func (g *gameRunner) onChat(ctx context.Context, line *lichess.ChatLine) {
	me := g.b.username()
	if strings.EqualFold(line.Username, me) {
		// Our own message coming back: shown already when we sent it, unless
		// it was posted from elsewhere (lichess's site, another program).
		if !g.takeEcho(line.Room, line.Text) {
			g.addChat(line.Room, line.Username, line.Text)
		}
		return
	}
	g.addChat(line.Room, line.Username, line.Text)
	if strings.EqualFold(line.Username, "lichess") {
		return
	}
	msg := g.chatReply(line.Room, line.Text)
	for _, m := range chatChunks(msg) {
		if err := g.b.client.Chat(ctx, g.id, line.Room, m); err != nil {
			g.logf("warn", "chat: %v", err)
			return
		}
		g.sentChat(line.Room, m)
	}
}

// chatReply answers one chat line: "" when it is no command of ours.
func (g *gameRunner) chatReply(room, text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "!") {
		return ""
	}
	f := strings.Fields(strings.ToLower(text[1:]))
	if len(f) == 0 {
		return ""
	}
	c := lookupChatCommand(f[0])
	if c == nil {
		return ""
	}
	args := f[1:]
	if c.names[0] == "help" {
		if len(args) == 0 {
			return helpText()
		}
		h := lookupChatCommand(strings.TrimPrefix(args[0], "!"))
		if h == nil {
			return fmt.Sprintf("I don't know !%s. Type !help for the list.", strings.TrimPrefix(args[0], "!"))
		}
		alias := ""
		if len(h.names) > 1 {
			alias = " (also !" + strings.Join(h.names[1:], ", !") + ")"
		}
		return fmt.Sprintf("!%s: %s%s", h.names[0], h.help, alias)
	}
	if c.spectators && room != "spectator" {
		return "I don't tell that to my opponent, sorry. Spectators can ask."
	}
	return c.run(g, args)
}

func (g *gameRunner) cmdWait([]string) string {
	if len(g.state.MoveList()) < 2 {
		g.abortDeadline = time.Now().Add(60 * time.Second)
		return "Waiting 60 seconds..."
	}
	return "Too late to wait!"
}

func (g *gameRunner) cmdName([]string) string {
	name := "engine"
	if g.eng != nil {
		name = g.eng.Name()
	}
	return fmt.Sprintf("%s running %s (shinkansen v%s)", g.b.username(), name, Version)
}

func (g *gameRunner) cmdPV([]string) string {
	if g.eng == nil {
		return "No line yet."
	}
	in := g.eng.LastInfo()
	if len(in.PV) == 0 {
		return "No line yet."
	}
	pv := in.PV
	if len(pv) > 10 {
		pv = pv[:10]
	}
	s := "I expect: " + strings.Join(pv, " ")
	if in.Score != nil {
		s += " (" + in.Score.String() + ")"
	}
	return s
}

func (g *gameRunner) cmdOpening([]string) string {
	v := g.view()
	if v.Opening != "" {
		return "We're in the " + v.Opening + "."
	}
	if len(v.Moves) == 0 {
		return "No moves yet. Anything could happen!"
	}
	return "I can't name this one. We're on our own now."
}

// clocks returns both sides' time left in ms, counting down the side to move.
func (g *gameRunner) clocks(v GameView) (w, b int64) {
	w, b = v.WTime, v.BTime
	if v.Status == "started" && len(v.Moves) >= 2 {
		if len(v.Moves)%2 == 0 {
			w -= v.ClockAge
		} else {
			b -= v.ClockAge
		}
	}
	return max(w, 0), max(b, 0)
}

func fmtChatClock(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	if d >= time.Hour {
		return fmt.Sprintf("%d:%02d:%02d", int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60)
	}
	if d < 10*time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func (g *gameRunner) cmdClock([]string) string {
	v := g.view()
	if g.full != nil && g.full.Speed == "correspondence" {
		return "It's correspondence: take your time."
	}
	w, b := g.clocks(v)
	return fmt.Sprintf("White %s, Black %s.", fmtChatClock(w), fmtChatClock(b))
}

func (g *gameRunner) cmdMove([]string) string {
	n := len(g.view().Moves)
	side := "White"
	if n%2 == 1 {
		side = "Black"
	}
	who := "your"
	if (side == "White") == (g.me == "white") {
		who = "my"
	}
	return fmt.Sprintf("Move %d, %s to play (%s turn).", n/2+1, side, who)
}

func playerLabel(p lichess.Player) string {
	name := p.Name
	if p.Title != "" && !strings.HasPrefix(name, p.Title+" ") {
		name = p.Title + " " + name
	}
	if p.AILevel > 0 {
		return fmt.Sprintf("%s (level %d)", name, p.AILevel)
	}
	r := fmt.Sprint(p.Rating)
	if p.Provisional {
		r += "?"
	}
	return fmt.Sprintf("%s (%s)", name, r)
}

func (g *gameRunner) cmdRatings([]string) string {
	if g.full == nil {
		return "No game yet."
	}
	return fmt.Sprintf("White: %s, Black: %s.", playerLabel(g.full.White), playerLabel(g.full.Black))
}

func fmtRecord(w, l, d int) string {
	return fmt.Sprintf("%d win%s, %d loss%s, %d draw%s", w, pluralS(w, "s"), l, pluralS(l, "es"), d, pluralS(d, "s"))
}

func pluralS(n int, many string) string {
	if n == 1 {
		return ""
	}
	return many
}

func (g *gameRunner) cmdRecord([]string) string {
	g.b.mu.Lock()
	st := g.b.stats
	g.b.mu.Unlock()
	total := st.Wins + st.Losses + st.Draws
	if total == 0 {
		return "This is my first game since I started. No pressure!"
	}
	pct := (float64(st.Wins) + float64(st.Draws)/2) / float64(total) * 100
	return fmt.Sprintf("Since I started: %s (%.0f%%).", fmtRecord(st.Wins, st.Losses, st.Draws), pct)
}

func (g *gameRunner) cmdH2H([]string) string {
	if g.full == nil {
		return "No game yet."
	}
	opp := g.opponent()
	g.b.mu.Lock()
	recent := append([]GameRecord(nil), g.b.recent...)
	g.b.mu.Unlock()
	var w, l, d int
	for _, r := range recent {
		if r.ID == g.id || !(strings.EqualFold(r.Opponent, opp.Name) || strings.EqualFold(r.Opponent, opp.ID) || strings.EqualFold(r.Opponent, opp.PlainName())) {
			continue
		}
		switch r.Result {
		case "win":
			w++
		case "loss":
			l++
		case "draw":
			d++
		}
	}
	if w+l+d == 0 {
		return fmt.Sprintf("I don't remember playing %s recently. Nice to meet you!", opp.PlainName())
	}
	return fmt.Sprintf("Recently vs %s: %s (my side).", opp.PlainName(), fmtRecord(w, l, d))
}

func fmtUptime(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%d days %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

func (g *gameRunner) cmdUptime([]string) string {
	g.b.mu.Lock()
	at := g.b.startedAt
	st := g.b.stats
	g.b.mu.Unlock()
	if at.IsZero() {
		return "I'm not sure when I woke up."
	}
	games := st.Wins + st.Losses + st.Draws + st.Aborted
	return fmt.Sprintf("Up for %s, %d game%s played.", fmtUptime(time.Since(at)), games, pluralS(games, "s"))
}

func (g *gameRunner) cmdLag([]string) string {
	s := g.b.LagSamples()
	if len(s) > 20 {
		s = s[len(s)-20:]
	}
	if len(s) == 0 {
		return "Pong! No moves timed yet."
	}
	lag := make([]int64, len(s))
	send := make([]int64, len(s))
	for i, x := range s {
		lag[i], send[i] = x.LagMs, x.SendMs
	}
	slices.Sort(lag)
	slices.Sort(send)
	return fmt.Sprintf("Pong! Over my last %d moves: %dms clock lag, %dms to send a move (medians).", len(s), lag[len(lag)/2], send[len(send)/2])
}

func (g *gameRunner) cmdQueue([]string) string {
	g.b.mu.Lock()
	var names []string
	for _, q := range g.b.queue {
		names = append(names, q.c.ChallengerName())
	}
	g.b.mu.Unlock()
	if len(names) == 0 {
		return "No challenges queued."
	}
	return "Challenge queue: " + strings.Join(names, ", ")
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
