// Package web serves the control panel: a login-protected JSON API and a
// single-page dashboard for managing bots.
package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/bot"
	"shinkansen/internal/config"
	"shinkansen/internal/engine"
	"shinkansen/internal/lichess"
	"shinkansen/internal/schedule"
	"shinkansen/internal/store"
)

//go:embed static
var staticFS embed.FS

const (
	sessionCookie = "shinkansen_session"
	sessionTTL    = 7 * 24 * time.Hour
	csrfHeader    = "X-Shinkansen"
)

type Server struct {
	players playerCache
	mgr     *bot.Manager
	store   *store.Store
	secure  bool // set Secure on cookies (TLS)

	// TrustProxy: requests arriving from a loopback address come through a
	// reverse proxy (Caddy) that sets X-Forwarded-For / X-Forwarded-Proto.
	TrustProxy bool

	// Schedules is the tournament scheduler; without one its API is absent.
	Schedules *schedule.Scheduler

	mu       sync.Mutex
	sessions map[string]store.Session // keyed by sha256(token)
	failures map[string]*loginFailures
}

type loginFailures struct {
	count int
	until time.Time
}

func New(mgr *bot.Manager, st *store.Store, secure bool) *Server {
	s := &Server{mgr: mgr, store: st, secure: secure, sessions: st.LoadSessions(), failures: map[string]*loginFailures{}}
	s.pruneSessionsLocked()
	return s
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// pruneSessionsLocked drops expired sessions and persists the rest so
// logins survive restarts. Callers hold s.mu (or run before serving).
func (s *Server) pruneSessionsLocked() {
	for k, v := range s.sessions {
		if time.Now().After(v.Expires) {
			delete(s.sessions, k)
		}
	}
	if err := s.store.SaveSessions(s.sessions); err != nil {
		log.Printf("web: saving sessions: %v", err)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(staticFS, "static")
	files := http.FileServer(http.FS(sub))
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The page links each file with a hash of its content (indexPage),
		// so a linked version never changes; anything else is checked.
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})))
	index := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(indexPage())
	}
	mux.HandleFunc("GET /{$}", index)
	mux.HandleFunc("GET /tv", index) // all live games at once; the page picks the view from the path
	mux.HandleFunc("GET /history", index)
	mux.HandleFunc("GET /analytics", index)
	mux.HandleFunc("GET /tournaments", index)

	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("POST /api/password", s.auth(s.handlePassword))
	mux.HandleFunc("GET /api/meta", s.auth(s.handleMeta))
	mux.HandleFunc("GET /api/settings", s.auth(s.handleGetSettings))
	mux.HandleFunc("GET /api/latency", s.auth(s.handleLatency))
	mux.HandleFunc("PUT /api/settings", s.auth(s.handlePutSettings))
	mux.HandleFunc("GET /api/events", s.auth(s.handleEvents))
	mux.HandleFunc("GET /api/fs", s.auth(s.handleFS))
	mux.HandleFunc("POST /api/engine/detect", s.auth(s.handleDetect))
	mux.HandleFunc("POST /api/engine/options", s.auth(s.handleEngineOptions))

	mux.HandleFunc("GET /api/bots", s.auth(s.handleListBots))
	mux.HandleFunc("POST /api/bots", s.auth(s.handleCreateBot))
	mux.HandleFunc("GET /api/bots/{id}", s.auth(s.withBot(s.handleGetBot)))
	mux.HandleFunc("DELETE /api/bots/{id}", s.auth(s.withBot(s.handleDeleteBot)))
	mux.HandleFunc("POST /api/bots/{id}/clone", s.auth(s.withBot(s.handleCloneBot)))
	mux.HandleFunc("GET /api/bots/{id}/config", s.auth(s.withBot(s.handleGetConfig)))
	mux.HandleFunc("PUT /api/bots/{id}/config", s.auth(s.withBot(s.handlePutConfig)))
	mux.HandleFunc("PUT /api/bots/{id}/yaml", s.auth(s.withBot(s.handlePutYAML)))
	mux.HandleFunc("PUT /api/bots/{id}/token", s.auth(s.withBot(s.handlePutToken)))
	mux.HandleFunc("POST /api/bots/{id}/start", s.auth(s.withBot(s.handleStart)))
	mux.HandleFunc("POST /api/bots/{id}/stop", s.auth(s.withBot(s.handleStop)))
	mux.HandleFunc("POST /api/stop-all", s.auth(s.handleStopAll))
	mux.HandleFunc("POST /api/bots/{id}/solo", s.auth(s.withBot(s.handleSolo)))
	mux.HandleFunc("GET /api/bots/{id}/logs", s.auth(s.withBot(s.handleLogs)))
	mux.HandleFunc("GET /api/bots/{id}/history", s.auth(s.withBot(s.handleHistory)))
	mux.HandleFunc("GET /api/losses", s.auth(s.handleAllLosses))
	mux.HandleFunc("GET /api/history", s.auth(s.handleAllHistory))
	mux.HandleFunc("GET /api/analytics", s.auth(s.handleAnalytics))
	mux.HandleFunc("GET /api/bots/{id}/losses", s.auth(s.withBot(s.handleLosses)))
	mux.HandleFunc("GET /api/bots/{id}/losses/{gid}", s.auth(s.withBot(s.handleLossReport)))
	mux.HandleFunc("GET /api/gamelog", s.auth(s.handleAllGameLogs))
	mux.HandleFunc("GET /api/games.pgn", s.auth(s.handleAllGamesPGN))
	mux.HandleFunc("GET /api/bots/{id}/gamelog", s.auth(s.withBot(s.handleGameLog)))
	mux.HandleFunc("GET /api/bots/{id}/gamelog/{gid}", s.auth(s.withBot(s.handleGameReport)))
	mux.HandleFunc("GET /api/bots/{id}/games.pgn", s.auth(s.withBot(s.handleGamesPGN)))
	mux.HandleFunc("GET /api/bots/{id}/player/{name}", s.auth(s.withBot(s.handlePlayer)))
	mux.HandleFunc("GET /api/bots/{id}/account", s.auth(s.withBot(s.handleAccount)))
	mux.HandleFunc("POST /api/bots/{id}/upgrade", s.auth(s.withBot(s.handleUpgrade)))
	mux.HandleFunc("POST /api/bots/{id}/engine/probe", s.auth(s.withBot(s.handleProbe)))
	mux.HandleFunc("POST /api/bots/{id}/challenges", s.auth(s.withBot(s.handleSendChallenge)))
	mux.HandleFunc("POST /api/bots/{id}/challenges/{cid}/{action}", s.auth(s.withBot(s.handleChallengeAction)))
	mux.HandleFunc("POST /api/bots/{id}/arenas/{aid}/leave", s.auth(s.withBot(s.handleLeaveArena)))
	mux.HandleFunc("POST /api/bots/{id}/arenas/{aid}/join", s.auth(s.withBot(s.handleJoinArena)))
	mux.HandleFunc("POST /api/bots/{id}/teams", s.auth(s.withBot(s.handleJoinTeam)))
	mux.HandleFunc("POST /api/bots/{id}/games/{gid}/{action}", s.auth(s.withBot(s.handleGameAction)))

	if s.Schedules != nil {
		mux.HandleFunc("GET /api/schedules", s.auth(s.handleSchedules))
		mux.HandleFunc("POST /api/schedules", s.auth(s.handlePutSchedule))
		mux.HandleFunc("PUT /api/schedules/{sid}", s.auth(s.handlePutSchedule))
		mux.HandleFunc("DELETE /api/schedules/{sid}", s.auth(s.handleDeleteSchedule))
		mux.HandleFunc("GET /api/schedules/account", s.auth(s.handleScheduleAccount))
		mux.HandleFunc("PUT /api/schedules/token", s.auth(s.handleScheduleToken))
	}

	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'")
		h.ServeHTTP(w, r)
	})
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	return dec.Decode(v)
}

func (s *Server) fromProxy(r *http.Request) bool {
	if !s.TrustProxy {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// clientIP is the address used for login rate limiting. Behind a trusted
// proxy it is the right-most X-Forwarded-For entry (the one the proxy added).
func (s *Server) clientIP(r *http.Request) string {
	if s.fromProxy(r) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) secureRequest(r *http.Request) bool {
	return s.secure || r.TLS != nil || (s.fromProxy(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- auth ----

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, errors.New("not logged in"))
			return
		}
		s.mu.Lock()
		sess, ok := s.sessions[hashToken(c.Value)]
		if ok && time.Now().After(sess.Expires) {
			s.pruneSessionsLocked()
			ok = false
		}
		s.mu.Unlock()
		if !ok {
			writeErr(w, http.StatusUnauthorized, errors.New("session expired"))
			return
		}
		// CSRF: state-changing requests must carry a custom header, which a
		// cross-site form or image cannot set.
		if r.Method != http.MethodGet && r.Header.Get(csrfHeader) != "1" {
			writeErr(w, http.StatusForbidden, errors.New("missing CSRF header"))
			return
		}
		next(w, r)
	}
}

func (s *Server) withBot(next func(http.ResponseWriter, *http.Request, *bot.Bot)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b := s.mgr.Get(r.PathValue("id"))
		if b == nil {
			writeErr(w, http.StatusNotFound, errors.New("no such bot"))
			return
		}
		next(w, r, b)
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(csrfHeader) != "1" {
		writeErr(w, http.StatusForbidden, errors.New("missing CSRF header"))
		return
	}
	ip := s.clientIP(r)
	s.mu.Lock()
	f := s.failures[ip]
	if f != nil && time.Now().Before(f.until) {
		wait := time.Until(f.until).Round(time.Second)
		s.mu.Unlock()
		writeErr(w, http.StatusTooManyRequests, fmt.Errorf("too many attempts; try again in %s", wait))
		return
	}
	s.mu.Unlock()

	var req struct{ Username, Password string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a, err := s.store.LoadAuth()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !a.Check(req.Username, req.Password) {
		s.mu.Lock()
		if f == nil {
			f = &loginFailures{}
			s.failures[ip] = f
		}
		f.count++
		if f.count >= 5 {
			f.until = time.Now().Add(time.Duration(f.count-4) * 30 * time.Second)
		}
		s.mu.Unlock()
		log.Printf("web: failed login for %q from %s", req.Username, ip)
		writeErr(w, http.StatusUnauthorized, errors.New("invalid username or password"))
		return
	}
	s.mu.Lock()
	delete(s.failures, ip)
	tok := randomToken()
	s.sessions[hashToken(tok)] = store.Session{User: a.Username, Expires: time.Now().Add(sessionTTL)}
	s.pruneSessionsLocked()
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true, Secure: s.secureRequest(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]string{"username": a.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		delete(s.sessions, hashToken(c.Value))
		s.pruneSessionsLocked()
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) currentUser(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[hashToken(c.Value)].User
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"username": s.currentUser(r)})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a, err := s.store.LoadAuth()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !a.Check(a.Username, req.Current) {
		writeErr(w, http.StatusForbidden, errors.New("current password is wrong"))
		return
	}
	if err := s.store.SetPassword(a.Username, req.New); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Drop other sessions.
	keep := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = hashToken(c.Value)
	}
	s.mu.Lock()
	for k := range s.sessions {
		if k != keep {
			delete(s.sessions, k)
		}
	}
	s.pruneSessionsLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// settingsView is the server-wide settings plus current usage.
func (s *Server) settingsView() map[string]any {
	used, limit := s.mgr.GameSlots()
	set := s.mgr.Settings()
	return map[string]any{
		"max_games": set.MaxGames, "games_in_use": used, "game_limit": limit,
		"share_threads": set.ShareThreads, "threads": set.Threads, "cpu_cores": runtime.NumCPU(),
		"solo": s.mgr.SoloBot(), "many_fast_games": set.ManyFastGames,
	}
}

// handleLatency returns recent move lag samples across all bots.
func (s *Server) handleLatency(w http.ResponseWriter, r *http.Request) {
	samples := s.mgr.LagSamples(200)
	if samples == nil {
		samples = []bot.LagSample{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": samples})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsView())
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var req bot.Settings
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.mgr.SetSettings(req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsView())
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":  bot.Version,
		"build":    bot.Build(),
		"homemade": engine.HomemadeNames(),
		"variants": []string{"standard", "chess960", "fromPosition", "crazyhouse", "antichess", "atomic", "horde", "kingOfTheHill", "racingKings", "threeCheck"},
		"speeds":   []string{"ultraBullet", "bullet", "blitz", "rapid", "classical", "correspondence"},
		"data_dir": s.store.Dir(),
	})
}

// ---- events (SSE) ----

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	// no-transform: proxies must not compress or buffer the stream.
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, unsub := s.mgr.Hub.Subscribe()
	defer unsub()
	// hello tells the page which UI build is serving, so a page that
	// reconnects after a restart reloads itself when the UI changed.
	_, _ = fmt.Fprintf(w, "event: hello\ndata: {\"ui\":%q}\n\n", uiVersion())
	fl.Flush()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			// A named event, not a comment: the page sees it and knows the
			// stream is alive (a stream a restart left half-open goes quiet).
			_, _ = fmt.Fprint(w, "event: ping\ndata: {}\n\n")
			fl.Flush()
		case e, ok := <-ch:
			if !ok {
				return
			}
			b, _ := json.Marshal(e)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}

// ---- bots ----

func (s *Server) handleListBots(w http.ResponseWriter, r *http.Request) {
	out := []bot.Snapshot{}
	for _, b := range s.mgr.List() {
		out = append(out, b.Snapshot())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateBot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Token string `json:"token"`
		YAML  string `json:"yaml"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var cfg *config.Config
	if strings.TrimSpace(req.YAML) != "" {
		c, err := config.Parse([]byte(req.YAML))
		if err != nil {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("config: %w", err))
			return
		}
		cfg = c
	} else {
		cfg = config.Default()
	}
	if req.Name != "" {
		cfg.Name = req.Name
	}
	if cfg.Name == "" {
		cfg.Name = "My bot"
	}
	if req.Token != "" {
		cfg.Token = strings.TrimSpace(req.Token)
	}
	b, err := s.mgr.Add(s.newBotID(cfg.Name), cfg, true)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, b.Snapshot())
}

// newBotID derives an unused bot id from a display name.
func (s *Server) newBotID(name string) string {
	id := store.NewID(name)
	for i := 2; s.mgr.Get(id) != nil; i++ {
		id = fmt.Sprintf("%s-%d", store.NewID(name), i)
	}
	return id
}

// handleCloneBot creates a new bot with the same configuration as b. The
// lichess token is not copied (a token belongs to one account, and two bots
// on one account would fight over its event stream): the request may give a
// new one. Game history stays with the original.
func (s *Server) handleCloneBot(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Name  string `json:"name"`
		Token string `json:"token"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg := b.Config()
	cfg.Name = strings.TrimSpace(req.Name)
	if cfg.Name == "" {
		cfg.Name = b.Config().Name + " (copy)"
	}
	cfg.Token = strings.TrimSpace(req.Token)
	if cfg.Token == "" {
		// Without a token it cannot connect, so do not try at launch.
		cfg.AutoStart = false
	}
	c, err := s.mgr.Add(s.newBotID(cfg.Name), cfg, true)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, c.Snapshot())
}

func (s *Server) handleGetBot(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	writeJSON(w, http.StatusOK, b.Snapshot())
}

func (s *Server) handleDeleteBot(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if err := s.mgr.Delete(b.ID()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func maskToken(t string) string {
	if t == "" {
		return ""
	}
	if len(t) <= 4 {
		return "****"
	}
	return "****" + t[len(t)-4:]
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	cfg := b.Config()
	masked := maskToken(cfg.Token)
	cfg.Token = masked
	y, _ := cfg.Marshal()
	writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "yaml": string(y), "token_hint": masked})
}

// keepToken restores the real token when the client sent back the mask.
func keepToken(newCfg, old *config.Config) {
	if newCfg.Token == "" || strings.HasPrefix(newCfg.Token, "****") {
		newCfg.Token = old.Token
	}
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	// The UI always sends the whole config, so decode into a blank one:
	// that way options removed from maps really disappear.
	cfg := &config.Config{}
	old := b.Config()
	if err := readJSON(r, cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	keepToken(cfg, old)
	if err := cfg.Validate(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.mgr.Update(b.ID(), cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePutYAML(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		YAML string `json:"yaml"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := config.Parse([]byte(req.YAML))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	keepToken(cfg, b.Config())
	if err := s.mgr.Update(b.ID(), cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePutToken(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cfg := b.Config()
	cfg.Token = strings.TrimSpace(req.Token)
	if err := s.mgr.Update(b.ID(), cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Verify the token right away so the UI can show who it belongs to.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	u, err := lichess.New(cfg.URL, cfg.Token).Account(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "verified": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "verified": true, "username": u.Username, "title": u.Title})
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if err := b.Start(); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Force bool `json:"force"`
	}
	_ = readJSON(r, &req)
	b.Stop(!req.Force)
	s.mgr.EndSolo(b.ID()) // a stopped bot is no longer solo
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleStopAll stops every bot at once, gracefully unless force is set,
// and ends solo mode. Each bot's stop can wait on lichess (leaving arenas),
// so they run side by side; the reply comes once every bot has begun
// stopping, not once they have all finished.
func (s *Server) handleStopAll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Force bool `json:"force"`
	}
	_ = readJSON(r, &req)
	var wg sync.WaitGroup
	for _, b := range s.mgr.List() {
		wg.Add(1)
		go func(b *bot.Bot) {
			defer wg.Done()
			b.Stop(!req.Force)
		}(b)
	}
	wg.Wait()
	if id := s.mgr.SoloBot(); id != "" {
		s.mgr.EndSolo(id)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleSolo gives the bot the whole machine, or ends solo mode if it
// already has it (see bot.Manager.Solo).
func (s *Server) handleSolo(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if err := s.mgr.Solo(b.ID()); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "solo": s.mgr.SoloBot()})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	writeJSON(w, http.StatusOK, b.Logs())
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	h, err := s.store.LoadHistory(b.ID())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if h == nil {
		h = []bot.GameRecord{}
	}
	if len(h) > 500 {
		h = h[:500]
	}
	writeJSON(w, http.StatusOK, h)
}

// gamesAsked loads the finished games a request asks for: of every bot, or of
// the bots ?bot= names (comma-separated ids). ?speed=, ?variant=,
// ?rated=rated|casual, ?color=white|black and ?days=N (the last N days) make
// the filter.
func (s *Server) gamesAsked(q url.Values) (map[string][]bot.GameRecord, bot.AnalyticsFilter, error) {
	want := map[string]bool{}
	for _, id := range strings.Split(q.Get("bot"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	f := bot.AnalyticsFilter{Speed: q.Get("speed"), Variant: q.Get("variant"), Rated: q.Get("rated"), Color: q.Get("color")}
	if d, err := strconv.Atoi(q.Get("days")); err == nil && d > 0 {
		f.Since = time.Now().AddDate(0, 0, -d)
	}
	hist := map[string][]bot.GameRecord{}
	for _, b := range s.mgr.List() {
		if len(want) > 0 && !want[b.ID()] {
			continue
		}
		h, err := s.store.LoadHistory(b.ID())
		if err != nil {
			return nil, f, err
		}
		hist[b.ID()] = h
	}
	return hist, f, nil
}

// handleAnalytics counts the games asked for (gamesAsked) every way the
// analytics page breaks them down (bot.Analyze).
func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	hist, f, err := s.gamesAsked(r.URL.Query())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, bot.Analyze(hist, f))
}

// handleAllHistory lists the games asked for (gamesAsked), newest first, a
// page at a time: ?limit= games (100 unless given, 500 at most) from
// ?offset= on. ?result= and ?q= (opponent, opening or game id) narrow them.
func (s *Server) handleAllHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hist, f, err := s.gamesAsked(q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 {
		limit = 100
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	writeJSON(w, http.StatusOK, bot.History(hist, bot.HistoryFilter{AnalyticsFilter: f, Result: q.Get("result"), Query: q.Get("q")}, max(0, offset), min(limit, 500)))
}

// handleLosses lists the bot's loss reports, newest first, with where
// they are on disk.
func (s *Server) handleLosses(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	l, err := s.store.LossSummaries(b.ID(), 500)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	dir := s.store.LossDir(b.ID())
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "reports": l})
}

// handleAllLosses lists every bot's loss reports, newest first.
func (s *Server) handleAllLosses(w http.ResponseWriter, r *http.Request) {
	all := []bot.LossSummary{}
	for _, b := range s.mgr.List() {
		l, err := s.store.LossSummaries(b.ID(), 1000)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		all = append(all, l...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].EndedAt.After(all[j].EndedAt) })
	dir := filepath.Join(s.store.Dir(), "losses")
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "reports": all})
}

// handleLossReport serves one loss report: the game's final report, or the
// file ?file= names (incomplete reports). ?compact=1 trims it for pasting
// into an agent (bot.LossReport.Compact); ?download=1 saves it.
func (s *Server) handleLossReport(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	gid := r.PathValue("gid")
	var data []byte
	var err error
	if f := r.URL.Query().Get("file"); f != "" {
		data, err = s.store.LoadLossReportFile(b.ID(), f)
	} else {
		data, err = s.store.LoadLossReport(b.ID(), gid)
	}
	s.serveReport(w, r, b, "loss", data, err)
}

// handleGameLog lists the reports in the bot's game log (every finished
// game while log_games is on), newest first.
func (s *Server) handleGameLog(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	l, err := s.store.GameSummaries(b.ID(), 500)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	dir := s.store.GameDir(b.ID())
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "reports": l})
}

// handleAllGameLogs lists every bot's game log, newest first.
func (s *Server) handleAllGameLogs(w http.ResponseWriter, r *http.Request) {
	all := []bot.LossSummary{}
	for _, b := range s.mgr.List() {
		l, err := s.store.GameSummaries(b.ID(), 1000)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		all = append(all, l...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].EndedAt.After(all[j].EndedAt) })
	dir := filepath.Join(s.store.Dir(), "games")
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "reports": all})
}

// handleGameReport serves one report from the game log, with the options
// of handleLossReport.
func (s *Server) handleGameReport(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	data, err := s.store.LoadGameReport(b.ID(), r.PathValue("gid"), r.URL.Query().Get("file"))
	s.serveReport(w, r, b, "game", data, err)
}

// handleGamesPGN downloads the bot's logged games as one PGN, oldest first.
func (s *Server) handleGamesPGN(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	data, err := s.store.GamesPGN(b.ID())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	servePGN(w, b.ID()+"-games.pgn", data)
}

// handleAllGamesPGN downloads every bot's logged games as one PGN.
func (s *Server) handleAllGamesPGN(w http.ResponseWriter, r *http.Request) {
	var all []byte
	for _, b := range s.mgr.List() {
		data, err := s.store.GamesPGN(b.ID())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		all = append(all, data...)
	}
	servePGN(w, "shinkansen-games.pgn", all)
}

func servePGN(w http.ResponseWriter, name string, data []byte) {
	w.Header().Set("Content-Type", "application/x-chess-pgn; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	_, _ = w.Write(data)
}

// serveReport writes a stored report (kind: loss or game) as the request
// asks: compact, as a download, or as it is.
func (s *Server) serveReport(w http.ResponseWriter, r *http.Request, b *bot.Bot, kind string, data []byte, err error) {
	gid := r.PathValue("gid")
	if errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, fmt.Errorf("no %s report for that game", kind))
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if r.URL.Query().Get("compact") != "" {
		var rep bot.LossReport
		if err := json.Unmarshal(data, &rep); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		rep.Compact()
		data, _ = json.MarshalIndent(&rep, "", "  ")
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s-%s.json"`, kind, b.ID(), gid))
	}
	_, _ = w.Write(data)
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if b.Config().Token == "" {
		writeErr(w, http.StatusBadRequest, errors.New("no token configured"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	u, err := b.Client().Account(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleUpgrade(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	_ = readJSON(r, &req)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	u, err := b.Client().Account(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if !strings.EqualFold(req.Confirm, u.Username) {
		writeErr(w, http.StatusBadRequest, errors.New("type the account name to confirm the upgrade"))
		return
	}
	if err := b.Client().UpgradeToBot(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleProbe(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	cfg := b.Config()
	// Allow probing an unsaved engine section.
	var req struct {
		Engine *config.EngineConfig `json:"engine"`
	}
	_ = readJSON(r, &req)
	ec := cfg.Engine
	if req.Engine != nil {
		ec = *req.Engine
	}
	var logs []string
	var lmu sync.Mutex
	e, err := engine.New(ec, func(f string, a ...any) {
		lmu.Lock()
		logs = append(logs, fmt.Sprintf(f, a...))
		lmu.Unlock()
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer e.Quit()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	res, serr := e.Search(ctx, engine.SearchRequest{WhiteToMove: true, Limits: engine.Limits{MoveTime: 500}})
	out := map[string]any{
		"name": e.Name(), "protocol": e.Protocol(), "options": e.Options(),
		"path": engine.ResolvePath(ec),
	}
	if serr != nil {
		out["test_error"] = serr.Error()
	} else {
		out["test_move"] = res.Move
		out["test_info"] = res.Info
	}
	lmu.Lock()
	out["log"] = logs
	lmu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSendChallenge(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req lichess.ChallengeRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Username == "" {
		writeErr(w, http.StatusBadRequest, errors.New("username required"))
		return
	}
	c, err := b.SendChallenge(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleChallengeAction(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	id, action := r.PathValue("cid"), r.PathValue("action")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = readJSON(r, &req)
	var err error
	switch action {
	case "accept":
		err = b.AcceptChallenge(r.Context(), id)
	case "decline":
		err = b.DeclineChallenge(r.Context(), id, req.Reason)
	case "cancel":
		err = b.CancelChallenge(r.Context(), id)
	default:
		err = fmt.Errorf("unknown action %q", action)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLeaveArena(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if err := b.LeaveArena(r.Context(), r.PathValue("aid")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleJoinArena(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	if err := b.JoinArena(r.Context(), r.PathValue("aid")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleJoinTeam has the bot's account join a lichess team.
func (s *Server) handleJoinTeam(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Team     string `json:"team"`
		Message  string `json:"message"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id, note, err := b.JoinTeam(r.Context(), req.Team, req.Message, req.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"team": id, "note": note})
}

func (s *Server) handleGameAction(w http.ResponseWriter, r *http.Request, b *bot.Bot) {
	var req struct {
		Text string `json:"text"`
		Room string `json:"room"`
	}
	_ = readJSON(r, &req)
	text := req.Text
	if req.Room == "spectator" {
		text = "spectator:" + text
	}
	if err := b.GameAction(r.Context(), r.PathValue("gid"), r.PathValue("action"), text); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// indexPage is index.html with each static file it links stamped with a
// hash of the file's content (/static/app.css?v=…). Without it a browser
// can keep a file from an older build next to newer ones after an upgrade
// (new app.js, old app.css).
var indexPage = sync.OnceValue(func() []byte {
	page, _ := staticFS.ReadFile("static/index.html")
	out := string(page)
	for _, name := range []string{"app.css", "app.js", "theme.js", "favicon.svg"} {
		b, err := staticFS.ReadFile("static/" + name)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(b)
		ref := "/static/" + name
		out = strings.ReplaceAll(out, `"`+ref+`"`, `"`+ref+"?v="+hex.EncodeToString(sum[:6])+`"`)
	}
	return []byte(out)
})

// uiVersion fingerprints the page and every file it links.
var uiVersion = sync.OnceValue(func() string {
	sum := sha256.Sum256(indexPage())
	return hex.EncodeToString(sum[:8])
})
