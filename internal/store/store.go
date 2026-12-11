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

// LoadHistory returns records newest first.
func (s *Store) LoadHistory(id string) ([]bot.GameRecord, error) {
	f, err := os.Open(s.histPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []bot.GameRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r bot.GameRecord
		if json.Unmarshal(sc.Bytes(), &r) == nil {
			out = append(out, r)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, sc.Err()
}

// Session is a logged-in browser session; tokens are stored hashed.
type Session struct {
	User    string    `json:"user"`
	Expires time.Time `json:"expires"`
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
