// Package store persists bot configs, game history and the admin login
// under a data directory.
package store

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"shinkansen/internal/bot"
	"shinkansen/internal/config"
	"shinkansen/internal/schedule"
)

type Store struct {
	dir string
	mu  sync.Mutex
}

type Auth struct {
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "bots"), 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) Dir() string { return s.dir }

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func ValidID(id string) bool { return idRe.MatchString(id) }

// NewID derives a filesystem-safe id from a display name.
func NewID(name string) string {
	id := strings.ToLower(regexp.MustCompile(`[^a-zA-Z0-9]+`).ReplaceAllString(name, "-"))
	id = strings.Trim(id, "-")
	if len(id) > 40 {
		id = id[:40]
	}
	if id == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		id = "bot-" + hex.EncodeToString(b)
	}
	return id
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- auth ----

func (s *Store) LoadAuth() (*Auth, error) {
	b, err := os.ReadFile(filepath.Join(s.dir, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var a Auth
	return &a, json.Unmarshal(b, &a)
}

func (s *Store) SetPassword(username, password string) error {
	if len(password) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(Auth{Username: username, PasswordHash: string(h)}, "", "  ")
	return writeFileAtomic(filepath.Join(s.dir, "auth.json"), b, 0o600)
}

func (a *Auth) Check(username, password string) bool {
	if a == nil {
		return false
	}
	okUser := strings.EqualFold(username, a.Username)
	okPass := bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) == nil
	return okUser && okPass
}

// ---- bots ----

func (s *Store) botPath(id string) string { return filepath.Join(s.dir, "bots", id+".yml") }
func (s *Store) histPath(id string) string {
	return filepath.Join(s.dir, "bots", id+".history.jsonl")
}

func (s *Store) ListBotIDs() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "bots"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".yml") {
			ids = append(ids, strings.TrimSuffix(n, ".yml"))
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *Store) LoadBot(id string) (*config.Config, error) {
	b, err := os.ReadFile(s.botPath(id))
	if err != nil {
		return nil, err
	}
	c, err := config.Parse(b)
	if err != nil {
		// Keep invalid configs loadable so they can be fixed in the UI.
		if c != nil {
			return c, fmt.Errorf("%s: %w", id, err)
		}
		return nil, err
	}
	return c, nil
}

func (s *Store) SaveBot(id string, c *config.Config) error {
	b, err := c.Marshal()
	if err != nil {
		return err
	}
	return writeFileAtomic(s.botPath(id), b, 0o600)
}

func (s *Store) DeleteBot(id string) error {
	_ = os.Remove(s.histPath(id))
	_ = os.Remove(s.challengesPath(id))
	_ = os.RemoveAll(s.lossDir(id))
	_ = os.RemoveAll(s.gameDir(id))
	return os.Remove(s.botPath(id))
}

func (s *Store) AppendHistory(id string, r bot.GameRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(s.histPath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	b, _ := json.Marshal(r)
	_, err = f.Write(append(b, '\n'))
	return err
}

// LoadHistory returns records newest first, one per game.
func (s *Store) LoadHistory(id string) ([]bot.GameRecord, error) {
	f, err := os.Open(s.histPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// A game's record can be appended again with more to it (its rating
	// change, known a moment after the game): the latest wins, in the
	// place of the first.
	var out []bot.GameRecord
	at := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r bot.GameRecord
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		if i, ok := at[r.ID]; ok && r.ID != "" {
			out[i] = r
			continue
		}
		at[r.ID] = len(out)
		out = append(out, r)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, sc.Err()
}

// ---- loss reports ----
//
// Each lost game is written to losses/<bot>/<ended>_<game>.json, a file an
// agent or a person can read on its own, and summarised as one line in
// losses/<bot>/index.jsonl.

func (s *Store) lossDir(id string) string { return filepath.Join(s.dir, "losses", id) }

var gameIDRe = regexp.MustCompile(`^[A-Za-z0-9]{1,16}$`)

func (s *Store) SaveLossReport(id string, r *bot.LossReport) (string, error) {
	path, _, err := s.saveReport(s.lossDir(id), id, r)
	return path, err
}

// saveReport writes a report into dir and indexes it. fresh is false when
// the report was there already and has been rewritten.
func (s *Store) saveReport(dir, id string, r *bot.LossReport) (path string, fresh bool, err error) {
	if !ValidID(id) || !gameIDRe.MatchString(r.GameID) {
		return "", false, fmt.Errorf("bad bot or game id")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", false, err
	}
	name := r.EndedAt.UTC().Format("20060102-150405") + "_" + r.GameID + ".json"
	if r.Result == "incomplete" {
		name = r.EndedAt.UTC().Format("20060102-150405") + "_" + r.GameID + "_incomplete.json"
	}
	path = filepath.Join(dir, name)
	_, statErr := os.Stat(path)
	if err := writeFileAtomic(path, b, 0o600); err != nil {
		return "", false, err
	}
	if statErr == nil {
		return path, false, nil // rewritten (lichess export added): already indexed
	}
	sum := r.Summarize()
	sum.File = name
	line, _ := json.Marshal(sum)
	s.mu.Lock()
	defer s.mu.Unlock()
	return path, true, appendFile(filepath.Join(dir, "index.jsonl"), append(line, '\n'))
}

func appendFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---- game log ----
//
// With log_games on, every finished game (wins and draws too) leaves the
// same report in games/<bot>/, indexed the same way, and its PGN is added
// to games/<bot>/games.pgn.

func (s *Store) gameDir(id string) string { return filepath.Join(s.dir, "games", id) }

// GameDir is where a bot's game log is written.
func (s *Store) GameDir(id string) string { return s.gameDir(id) }

func (s *Store) SaveGameReport(id string, r *bot.LossReport) (string, error) {
	dir := s.gameDir(id)
	path, fresh, err := s.saveReport(dir, id, r)
	if err != nil || !fresh || r.PGN == "" {
		return path, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return path, appendFile(filepath.Join(dir, "games.pgn"), []byte(r.PGN+"\n"))
}

// GamesPGN is the PGN of every game in the bot's log, oldest first; empty
// when there is none.
func (s *Store) GamesPGN(id string) ([]byte, error) {
	if !ValidID(id) {
		return nil, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(filepath.Join(s.gameDir(id), "games.pgn"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// LoadGameReport returns the raw report of a logged game, by game id or,
// with file, by the file name a listing gave.
func (s *Store) LoadGameReport(id, gameID, file string) ([]byte, error) {
	if !ValidID(id) {
		return nil, os.ErrNotExist
	}
	if file != "" {
		return s.loadReportFile(s.gameDir(id), id, file)
	}
	return s.loadReport(s.gameDir(id), gameID)
}

// GameSummaries is LossSummaries for the game log.
func (s *Store) GameSummaries(id string, limit int) ([]bot.LossSummary, error) {
	return s.summaries(s.gameDir(id), id, limit)
}

// ---- game checkpoints (in-progress traces) ----

func (s *Store) checkpointPath(id, gameID string) (string, error) {
	if !ValidID(id) || !gameIDRe.MatchString(gameID) {
		return "", fmt.Errorf("bad bot or game id")
	}
	return filepath.Join(s.lossDir(id), "inprogress", gameID+".json"), nil
}

func (s *Store) SaveCheckpoint(id, gameID string, data []byte) error {
	p, err := s.checkpointPath(id, gameID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(p, data, 0o600)
}

func (s *Store) LoadCheckpoint(id, gameID string) ([]byte, error) {
	p, err := s.checkpointPath(id, gameID)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (s *Store) DeleteCheckpoint(id, gameID string) error {
	p, err := s.checkpointPath(id, gameID)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) ListCheckpoints(id string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.lossDir(id), "inprogress"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok && gameIDRe.MatchString(n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// LossReportFiles returns the bot's report file names, newest first.
func (s *Store) LossReportFiles(id string) ([]string, error) { return reportFiles(s.lossDir(id)) }

func reportFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".json") && !e.IsDir() {
			out = append(out, n)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

var lossFileRe = regexp.MustCompile(`^\d{8}-\d{6}_[A-Za-z0-9]{1,16}(_incomplete)?\.json$`)

// LoadLossReportFile returns a report by its file name (as listed).
func (s *Store) LoadLossReportFile(id, file string) ([]byte, error) {
	return s.loadReportFile(s.lossDir(id), id, file)
}

func (s *Store) loadReportFile(dir, id, file string) ([]byte, error) {
	if !ValidID(id) || !lossFileRe.MatchString(file) {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(dir, file))
}

// LoadLossReport returns the raw report for a game.
func (s *Store) LoadLossReport(id, gameID string) ([]byte, error) {
	return s.loadReport(s.lossDir(id), gameID)
}

func (s *Store) loadReport(dir, gameID string) ([]byte, error) {
	if !gameIDRe.MatchString(gameID) {
		return nil, os.ErrNotExist
	}
	files, err := reportFiles(dir)
	if err != nil {
		return nil, err
	}
	// The final report covers the whole game; an incomplete one only a run.
	for _, suffix := range []string{"_" + gameID + ".json", "_" + gameID + "_incomplete.json"} {
		for _, f := range files {
			if strings.HasSuffix(f, suffix) {
				return os.ReadFile(filepath.Join(dir, f))
			}
		}
	}
	return nil, os.ErrNotExist
}

// LossSummaries returns a summary of each report, newest first, from the
// index (reports can be megabytes; the index is a line each). Reports the
// index does not know are read in full.
func (s *Store) LossSummaries(id string, limit int) ([]bot.LossSummary, error) {
	return s.summaries(s.lossDir(id), id, limit)
}

func (s *Store) summaries(dir, id string, limit int) ([]bot.LossSummary, error) {
	files, err := reportFiles(dir)
	if err != nil {
		return nil, err
	}
	indexed := map[string]bot.LossSummary{}
	if f, err := os.Open(filepath.Join(dir, "index.jsonl")); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			var l bot.LossSummary
			if json.Unmarshal(sc.Bytes(), &l) == nil && l.File != "" {
				indexed[l.File] = l
			}
		}
		f.Close()
	}
	out := []bot.LossSummary{}
	for _, f := range files {
		if len(out) >= limit {
			break
		}
		l, ok := indexed[f]
		if !ok {
			b, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				continue
			}
			var r bot.LossReport
			if json.Unmarshal(b, &r) != nil {
				continue
			}
			l = r.Summarize()
		}
		l.Bot, l.File, l.Path = id, f, filepath.Join(dir, f)
		if abs, err := filepath.Abs(l.Path); err == nil {
			l.Path = abs
		}
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil {
			l.Bytes = fi.Size()
		}
		out = append(out, l)
	}
	return out, nil
}

// LossDir is where a bot's loss reports are written.
func (s *Store) LossDir(id string) string { return s.lossDir(id) }

// Session is a logged-in browser session; tokens are stored hashed.
type Session struct {
	User    string    `json:"user"`
	Expires time.Time `json:"expires"`
}

// ---- challenge counts ----

func (s *Store) challengesPath(id string) string {
	return filepath.Join(s.dir, "bots", id+".challenges.json")
}

func (s *Store) SaveChallengeStats(id string, v bot.ChallengeStats) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.challengesPath(id), b, 0o600)
}

func (s *Store) LoadChallengeStats(id string) (bot.ChallengeStats, error) {
	var out bot.ChallengeStats
	b, err := os.ReadFile(s.challengesPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

// ---- server settings ----

func (s *Store) LoadSettings() (bot.Settings, error) {
	var out bot.Settings
	b, err := os.ReadFile(filepath.Join(s.dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

func (s *Store) SaveSettings(v bot.Settings) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.dir, "settings.json"), b, 0o600)
}

// ---- tournament schedules (with their lichess token) ----

func (s *Store) schedulesPath() string { return filepath.Join(s.dir, "schedules.json") }

func (s *Store) LoadSchedules() (schedule.State, error) {
	var out schedule.State
	b, err := os.ReadFile(s.schedulesPath())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(b, &out)
}

func (s *Store) SaveSchedules(v schedule.State) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.schedulesPath(), b, 0o600)
}

func (s *Store) LoadSessions() map[string]Session {
	out := map[string]Session{}
	b, err := os.ReadFile(filepath.Join(s.dir, "sessions.json"))
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (s *Store) SaveSessions(m map[string]Session) error {
	b, _ := json.Marshal(m)
	return writeFileAtomic(filepath.Join(s.dir, "sessions.json"), b, 0o600)
}
