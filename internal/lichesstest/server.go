// Package lichesstest is a fake lichess for tests: an HTTP server that speaks
// enough of the Bot API to play whole games against real bot code, with
// server-side clocks, scripted opponents, lichess's request allowance, and
// ways to break things on purpose (dropped streams, failing requests).
//
// It also has a scripted UCI engine (see FakeEngine) so that tests need no
// chess engine installed.
package lichesstest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/notnil/chess"
)

// Server is one fake lichess. Everything in it is guarded by mu.
type Server struct {
	URL string

	t   testing.TB
	srv *httptest.Server

	mu         sync.Mutex
	byToken    map[string]*Account
	byID       map[string]*Account
	games      map[string]*Game
	challenges map[string]*Challenge
	nextID     int
	requests   []Request
	faults     []*Fault
	unhandled  []string
	closed     bool

	// KeepAlive is how often streams send an empty line (lichess: 7 s).
	KeepAlive time.Duration

	bucket *bucket
}

// Request is one request the server received.
type Request struct {
	At      time.Time
	Account string // id of the account whose token it carried
	Method  string
	Path    string
	Held    time.Duration // how long the allowance held it back
	Status  int
}

// Fault makes matching requests fail.
type Fault struct {
	Method       string // empty: any
	PathContains string
	Status       int
	Body         string
	RetryAfter   int           // seconds, sent as a Retry-After header
	Delay        time.Duration // answer this late (also with Status 0: just slow)
	Times        int           // how many requests it applies to; 0: all
	used         int
}

// Throttle describes lichess's request allowance, shared by every account:
// Burst requests may come at once, after which one is taken every Every and
// the rest are held. The allowance refills at one request per Every.
type Throttle struct {
	Burst int
	Every time.Duration
}

type bucket struct {
	Throttle
	tokens float64
	at     time.Time
}

// New starts a fake lichess, closed when the test ends.
func New(t testing.TB) *Server {
	s := &Server{
		t:          t,
		byToken:    map[string]*Account{},
		byID:       map[string]*Account{},
		games:      map[string]*Game{},
		challenges: map[string]*Challenge{},
		KeepAlive:  time.Second,
	}
	s.srv = httptest.NewServer(s.handler())
	s.URL = s.srv.URL + "/"
	t.Cleanup(s.Close)
	return s
}

// Close ends every stream and stops the server.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	for _, g := range s.games {
		g.stopTimers()
		for _, sub := range g.subs {
			sub.drop()
		}
	}
	for _, a := range s.byID {
		for _, sub := range a.subs {
			sub.drop()
		}
	}
	s.mu.Unlock()
	s.srv.CloseClientConnections()
	s.srv.Close()
}

// SetThrottle turns the request allowance on (nil: off, the default).
func (s *Server) SetThrottle(th *Throttle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if th == nil {
		s.bucket = nil
		return
	}
	s.bucket = &bucket{Throttle: *th, tokens: float64(th.Burst), at: time.Now()}
}

// take is how long a request arriving now is held.
func (b *bucket) take(now time.Time) time.Duration {
	b.tokens = min(float64(b.Burst), b.tokens+float64(now.Sub(b.at))/float64(b.Every))
	b.at = now
	b.tokens--
	if b.tokens >= 0 {
		return 0
	}
	return time.Duration(-b.tokens * float64(b.Every))
}

// AddFault makes requests fail until it is used up.
func (s *Server) AddFault(f Fault) {
	s.mu.Lock()
	s.faults = append(s.faults, &f)
	s.mu.Unlock()
}

// Requests returns the requests received so far, in order of arrival.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Unhandled lists requests to endpoints the fake does not have.
func (s *Server) Unhandled() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.unhandled...)
}

func (s *Server) newID(prefix string) string {
	s.nextID++
	return fmt.Sprintf("%s%06d", prefix, s.nextID)
}

// ---- accounts ----

// Account is a lichess user: a bot under test (it has a token), or a
// scripted player the server moves for.
type Account struct {
	ID, Name, Title string
	Rating          int
	Token           string
	// Script moves for an account without a bot behind it.
	Script *Script

	s    *Server
	subs []*sub // event streams
	// eventOpens counts event stream connections.
	eventOpens int
}

// Script is how a scripted player behaves.
type Script struct {
	// Think is how long it takes over each move.
	Think time.Duration
	// Pick chooses its move (nil: DefaultPick).
	Pick func(pos *chess.Position, ply int) *chess.Move
	// Challenge is its answer to a challenge: "accept" (default), "decline"
	// or "ignore".
	Challenge string
}

// DefaultPick is the move scripted players and the fake engine play: a legal
// one that depends only on the position's move list length, so that both
// sides can predict each other.
func DefaultPick(pos *chess.Position, ply int) *chess.Move {
	vm := pos.ValidMoves()
	if len(vm) == 0 {
		return nil
	}
	return vm[(ply*7+3)%len(vm)]
}

// AddBot adds a BOT account with an API token.
func (s *Server) AddBot(name, token string) *Account {
	return s.addAccount(&Account{Name: name, Title: "BOT", Rating: 1500, Token: token})
}

// AddPlayer adds a scripted player. A nil script plays DefaultPick at once.
func (s *Server) AddPlayer(name string, rating int, script *Script) *Account {
	if script == nil {
		script = &Script{}
	}
	return s.addAccount(&Account{Name: name, Rating: rating, Script: script})
}

func (s *Server) addAccount(a *Account) *Account {
	a.ID, a.s = strings.ToLower(a.Name), s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[a.ID] = a
	if a.Token != "" {
		s.byToken[a.Token] = a
	}
	return a
}

func (a *Account) userJSON() map[string]any {
	perfs := map[string]any{}
	for _, p := range []string{"ultraBullet", "bullet", "blitz", "rapid", "classical", "correspondence", "chess960"} {
		perfs[p] = map[string]any{"rating": a.Rating, "games": 100}
	}
	m := map[string]any{"id": a.ID, "username": a.Name, "perfs": perfs, "count": map[string]any{"all": 100, "rated": 100}}
	if a.Title != "" {
		m["title"] = a.Title
	}
	return m
}

func (a *Account) playerJSON() map[string]any {
	m := map[string]any{"id": a.ID, "name": a.Name, "rating": a.Rating}
	if a.Title != "" {
		m["title"] = a.Title
	}
	return m
}

// SetThink changes how long a scripted player takes over its moves, from
// its next move on.
func (a *Account) SetThink(d time.Duration) {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	a.Script.Think = d
}

// EventStreamOpens is how many times the account's event stream was opened.
func (a *Account) EventStreamOpens() int {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	return a.eventOpens
}

// DropEventStream cuts the account's event stream, as a network fault would.
func (a *Account) DropEventStream() {
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	for _, sub := range a.subs {
		sub.drop()
	}
	a.subs = nil
}

// event sends an event to the account's event streams. Holds s.mu.
func (a *Account) event(v any) {
	line := mustJSON(v)
	for _, sub := range a.subs {
		sub.send(line)
	}
}

// ---- streams ----

// sub is one open stream.
type sub struct {
	ch      chan string
	gone    chan struct{} // closed to cut the connection
	once    sync.Once
	account *Account
	// end closes the stream cleanly once everything sent has been written.
	end chan struct{}
}

func newSub(a *Account) *sub {
	return &sub{ch: make(chan string, 4096), gone: make(chan struct{}), end: make(chan struct{}), account: a}
}

func (b *sub) send(line string) {
	select {
	case b.ch <- line:
	default:
		b.drop() // a reader this far behind is as good as gone
	}
}

func (b *sub) drop() { b.once.Do(func() { close(b.gone) }) }

// serve writes the stream until it ends, is dropped or the client leaves.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, b *sub) {
	fl := w.(http.Flusher)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(200)
	fl.Flush()
	keep := time.NewTicker(s.KeepAlive)
	defer keep.Stop()
	for {
		select {
		case line := <-b.ch:
			_, _ = w.Write([]byte(line + "\n"))
			fl.Flush()
		case <-b.end:
			for {
				select {
				case line := <-b.ch:
					_, _ = w.Write([]byte(line + "\n"))
					fl.Flush()
					continue
				default:
				}
				return
			}
		case <-b.gone:
			// Cut the connection without ending the chunked body, so the
			// client sees a broken stream and not a clean end.
			panic(http.ErrAbortHandler)
		case <-r.Context().Done():
			return
		case <-keep.C:
			_, _ = w.Write([]byte("\n"))
			fl.Flush()
		}
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// ---- HTTP ----

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int) { w.status = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Flush()            { w.ResponseWriter.(http.Flusher).Flush() }

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		var acct *Account
		var held, delay time.Duration
		var fault *Fault
		s.mu.Lock()
		if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			acct = s.byToken[tok]
		}
		api := strings.HasPrefix(r.URL.Path, "/api/")
		if api && s.bucket != nil {
			held = s.bucket.take(now)
		}
		for _, f := range s.faults {
			if (f.Times > 0 && f.used >= f.Times) || (f.Method != "" && f.Method != r.Method) ||
				!strings.Contains(r.URL.Path, f.PathContains) {
				continue
			}
			f.used++
			fault, delay = f, f.Delay
			break
		}
		idx := len(s.requests)
		rec := Request{At: now, Method: r.Method, Path: r.URL.RequestURI(), Held: held}
		if acct != nil {
			rec.Account = acct.ID
		}
		s.requests = append(s.requests, rec)
		s.mu.Unlock()

		if d := held + delay; d > 0 {
			select {
			case <-time.After(d):
			case <-r.Context().Done():
				return
			}
		}
		sw := &statusWriter{ResponseWriter: w, status: 200}
		defer func() {
			s.mu.Lock()
			if idx < len(s.requests) {
				s.requests[idx].Status = sw.status
			}
			s.mu.Unlock()
		}()
		if fault != nil && fault.Status != 0 {
			if fault.RetryAfter > 0 {
				sw.Header().Set("Retry-After", fmt.Sprint(fault.RetryAfter))
			}
			sw.WriteHeader(fault.Status)
			body := fault.Body
			if body == "" {
				body = `{"error":"injected fault"}`
			}
			_, _ = sw.Write([]byte(body))
			return
		}
		if api && acct == nil {
			sw.WriteHeader(401)
			_, _ = sw.Write([]byte(`{"error":"No such token"}`))
			return
		}
		mux.ServeHTTP(sw, r.WithContext(withAccount(r.Context(), acct)))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(mustJSON(v)))
}

func ok(w http.ResponseWriter) { writeJSON(w, 200, map[string]any{"ok": true}) }

func bad(w http.ResponseWriter, msg string) { writeJSON(w, 400, map[string]any{"error": msg}) }

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/account", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, account(r).userJSON())
	})
	mux.HandleFunc("POST /api/bot/account/upgrade", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		account(r).Title = "BOT"
		s.mu.Unlock()
		ok(w)
	})
	mux.HandleFunc("GET /api/account/playing", func(w http.ResponseWriter, r *http.Request) {
		a := account(r)
		s.mu.Lock()
		list := []any{}
		for _, g := range s.games {
			if !g.over() && g.colorOf(a) != "" {
				list = append(list, g.eventInfo(a))
			}
		}
		s.mu.Unlock()
		writeJSON(w, 200, map[string]any{"nowPlaying": list})
	})
	mux.HandleFunc("GET /api/stream/event", func(w http.ResponseWriter, r *http.Request) {
		a := account(r)
		b := newSub(a)
		s.mu.Lock()
		a.eventOpens++
		// Lichess sends what is pending again on every connection.
		for _, c := range s.challenges {
			if c.status == "created" && (c.Dest == a || c.Challenger == a) {
				b.send(mustJSON(map[string]any{"type": "challenge", "challenge": c.json()}))
			}
		}
		for _, g := range s.games {
			if !g.over() && g.colorOf(a) != "" {
				b.send(mustJSON(map[string]any{"type": "gameStart", "game": g.eventInfo(a)}))
			}
		}
		a.subs = append(a.subs, b)
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			for i, o := range a.subs {
				if o == b {
					a.subs = append(a.subs[:i], a.subs[i+1:]...)
					break
				}
			}
			s.mu.Unlock()
		}()
		s.serve(w, r, b)
	})
	mux.HandleFunc("GET /api/user/{name}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		u := s.byID[strings.ToLower(r.PathValue("name"))]
		s.mu.Unlock()
		if u == nil {
			writeJSON(w, 404, map[string]any{"error": "Not found"})
			return
		}
		writeJSON(w, 200, u.userJSON())
	})
	mux.HandleFunc("GET /api/users/status", func(w http.ResponseWriter, r *http.Request) {
		out := []any{}
		s.mu.Lock()
		for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if u := s.byID[strings.ToLower(id)]; u != nil {
				out = append(out, map[string]any{"id": u.ID, "name": u.Name, "online": true})
			}
		}
		s.mu.Unlock()
		writeJSON(w, 200, out)
	})
	mux.HandleFunc("GET /api/crosstable/{a}/{b}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"users":   map[string]any{strings.ToLower(r.PathValue("a")): 0, strings.ToLower(r.PathValue("b")): 0},
			"nbGames": 0,
		})
	})
	mux.HandleFunc("GET /api/games/user/{name}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
	})
	mux.HandleFunc("GET /api/bot/online", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		var lines []string
		for _, u := range s.byID {
			if u.Title == "BOT" {
				lines = append(lines, mustJSON(u.userJSON()))
			}
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
	})
	mux.HandleFunc("GET /api/team/of/{name}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, []any{})
	})
	mux.HandleFunc("GET /game/export/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		g := s.games[r.PathValue("id")]
		var body any
		var pgn string
		if g != nil {
			body = map[string]any{"id": g.ID, "status": g.status, "winner": g.winner, "moves": strings.Join(g.moves, " ")}
			pgn = fmt.Sprintf("[Event \"fake\"]\n[Site \"%s%s\"]\n\n*\n", s.URL, g.ID)
		}
		s.mu.Unlock()
		if g == nil {
			writeJSON(w, 404, map[string]any{"error": "Not found"})
			return
		}
		if strings.Contains(r.Header.Get("Accept"), "pgn") {
			_, _ = w.Write([]byte(pgn))
			return
		}
		writeJSON(w, 200, body)
	})
	s.challengeRoutes(mux)
	s.gameRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.unhandled = append(s.unhandled, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		writeJSON(w, 404, map[string]any{"error": "Not found"})
	})
}
