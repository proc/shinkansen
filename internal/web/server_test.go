package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shinkansen/internal/bot"
	"shinkansen/internal/engine"
	"shinkansen/internal/store"
)

func newTestServer(t *testing.T, dir string) (*httptest.Server, *http.Client) {
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := st.LoadAuth(); a == nil {
		if err := st.SetPassword("admin", "correct-horse"); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(New(bot.NewManager(st), st, false).Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return srv, &http.Client{Jar: jar}
}

func call(t *testing.T, c *http.Client, method, url, body string, csrf bool) (int, map[string]any) {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if csrf {
		req.Header.Set(csrfHeader, "1")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestAuthCSRFAndTokenMasking(t *testing.T) {
	dir := t.TempDir()
	srv, c := newTestServer(t, dir)

	if code, _ := call(t, c, "GET", srv.URL+"/api/bots", "", false); code != 401 {
		t.Fatalf("unauthenticated list: %d", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"wrong"}`, true); code != 401 {
		t.Fatalf("bad password: %d", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, false); code != 403 {
		t.Fatalf("login without CSRF header: %d", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"x"}`, false); code != 403 {
		t.Fatalf("mutation without CSRF header: %d", code)
	}
	code, out := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"My Bot","token":"lip_secrettoken1234"}`, true)
	if code != 201 || out["id"] != "my-bot" {
		t.Fatalf("create: %d %v", code, out)
	}
	code, out = call(t, c, "GET", srv.URL+"/api/bots/my-bot/config", "", false)
	if code != 200 || strings.Contains(out["yaml"].(string), "secrettoken") || out["token_hint"] != "****1234" {
		t.Fatalf("token leaked or not masked: %v", out)
	}
	// Saving the masked config back must keep the real token.
	cfg, _ := json.Marshal(out["config"])
	if code, out := call(t, c, "PUT", srv.URL+"/api/bots/my-bot/config", string(cfg), true); code != 200 {
		t.Fatalf("put config: %d %v", code, out)
	}
	st, _ := store.Open(dir)
	saved, err := st.LoadBot("my-bot")
	if err != nil || saved.Token != "lip_secrettoken1234" {
		t.Fatalf("token after round-trip: %q %v", saved.Token, err)
	}

	// A new server process on the same data dir keeps the session.
	srv2, _ := newTestServer(t, dir)
	if code, _ := call(t, c, "GET", srv2.URL+"/api/me", "", false); code != 200 {
		// cookie jar is per-host; copy the cookie over
		u1, _ := http.NewRequest("GET", srv.URL, nil)
		u2, _ := http.NewRequest("GET", srv2.URL, nil)
		c.Jar.SetCookies(u2.URL, c.Jar.Cookies(u1.URL))
		if code, _ := call(t, c, "GET", srv2.URL+"/api/me", "", false); code != 200 {
			t.Fatalf("session not persisted: %d", code)
		}
	}
	if code, _ := call(t, c, "POST", srv2.URL+"/api/logout", `{}`, true); code != 200 {
		t.Fatal("logout")
	}
	if code, _ := call(t, c, "GET", srv2.URL+"/api/me", "", false); code != 401 {
		t.Fatalf("still logged in after logout: %d", code)
	}
}

func TestFSFallsBackToExistingFolder(t *testing.T) {
	dir := t.TempDir()
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatal("login")
	}
	// Missing file inside an existing folder opens that folder.
	code, out := call(t, c, "GET", srv.URL+"/api/fs?path="+dir+"/engines/stockfish", "", false)
	if code != 200 || out["path"] != dir {
		t.Fatalf("missing path: %d %v", code, out)
	}
	// A relative, nonexistent path still returns a listing.
	if code, out := call(t, c, "GET", srv.URL+"/api/fs?path=./nope/stockfish", "", false); code != 200 || out["entries"] == nil {
		t.Fatalf("relative missing path: %d %v", code, out)
	}
}

func TestBehindProxy(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(bot.NewManager(st), st, false)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	r.Header.Set("X-Forwarded-Proto", "https")

	if s.clientIP(r) != "127.0.0.1" || s.secureRequest(r) {
		t.Fatal("forwarded headers must be ignored unless TrustProxy is set")
	}
	s.TrustProxy = true
	if ip := s.clientIP(r); ip != "203.0.113.9" {
		t.Fatalf("clientIP = %s, want the proxy-added address", ip)
	}
	if !s.secureRequest(r) {
		t.Fatal("https via proxy should set Secure cookies")
	}
	// Headers from a non-loopback peer are never trusted.
	r.RemoteAddr = "198.51.100.7:5555"
	if s.clientIP(r) != "198.51.100.7" || s.secureRequest(r) {
		t.Fatal("trusted headers from a remote peer")
	}
}

func TestLogsOfNewBotIsEmptyArray(t *testing.T) {
	srv, c := newTestServer(t, t.TempDir())
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatal("login")
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"Quiet"}`, true); code != 201 {
		t.Fatal("create bot")
	}
	resp, err := c.Get(srv.URL + "/api/bots/quiet/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.TrimSpace(string(body)) != "[]" {
		t.Fatalf("logs of a new bot = %q, want []", body)
	}
}

func TestTVPageServesApp(t *testing.T) {
	srv, c := newTestServer(t, t.TempDir())
	resp, err := c.Get(srv.URL + "/tv")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "/static/app.js") {
		t.Fatalf("/tv: %d %q", resp.StatusCode, b)
	}
}

// The page links app.css and app.js with a hash of their content, so a
// browser never pairs files from different builds; the hashed files can be
// cached for good, everything else must be checked.
func TestStaticFilesVersioned(t *testing.T) {
	srv, c := newTestServer(t, t.TempDir())
	get := func(path string) (*http.Response, string) {
		t.Helper()
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	resp, page := get("/")
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("page Cache-Control = %q", cc)
	}
	for _, name := range []string{"app.css", "app.js", "theme.js"} {
		i := strings.Index(page, "/static/"+name+"?v=")
		if i < 0 {
			t.Fatalf("page links %s without a version: %s", name, page)
		}
		ref := page[i:]
		ref = ref[:strings.IndexByte(ref, '"')]
		resp, body := get(ref)
		if resp.StatusCode != 200 || body == "" {
			t.Fatalf("%s: %d", ref, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
			t.Errorf("%s Cache-Control = %q", ref, cc)
		}
	}
	if resp, _ := get("/static/app.css"); resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("unversioned app.css Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
}

func TestCloneBot(t *testing.T) {
	dir := t.TempDir()
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, out := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"Fish","token":"lip_original1234"}`, true); code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	st, _ := store.Open(dir)
	orig, _ := st.LoadBot("fish")
	orig.AutoStart = true
	orig.Engine.Name = "custom-engine"
	orig.Challenge.Concurrency = 7
	orig.Engine.UCIOptions = map[string]any{"Threads": 4}
	_, _ = call(t, c, "PUT", srv.URL+"/api/bots/fish/config", mustJSON(t, orig), true)

	// Default name, no token: settings copied, token and auto start dropped.
	code, out := call(t, c, "POST", srv.URL+"/api/bots/fish/clone", `{}`, true)
	if code != 201 || out["id"] != "fish-copy" || out["name"] != "Fish (copy)" {
		t.Fatalf("clone: %d %v", code, out)
	}
	cl, err := st.LoadBot("fish-copy")
	if err != nil {
		t.Fatal(err)
	}
	if cl.Token != "" || cl.AutoStart {
		t.Fatalf("token or auto start copied: %q %v", cl.Token, cl.AutoStart)
	}
	if cl.Engine.Name != "custom-engine" || cl.Challenge.Concurrency != 7 || fmt.Sprint(cl.Engine.UCIOptions["Threads"]) != "4" {
		t.Fatalf("settings not copied: %+v", cl)
	}

	// A second clone with a name and token gets its own id and keeps auto start.
	code, out = call(t, c, "POST", srv.URL+"/api/bots/fish/clone", `{"name":"Fish (copy)","token":"lip_second5678"}`, true)
	if code != 201 || out["id"] != "fish-copy-2" {
		t.Fatalf("second clone: %d %v", code, out)
	}
	cl2, _ := st.LoadBot("fish-copy-2")
	if cl2.Token != "lip_second5678" || !cl2.AutoStart {
		t.Fatalf("second clone: token %q auto start %v", cl2.Token, cl2.AutoStart)
	}
	// The original is untouched.
	if o, _ := st.LoadBot("fish"); o.Token != "lip_original1234" || o.Name != "Fish" {
		t.Fatalf("original changed: %+v", o)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/bots/nope/clone", `{}`, true); code != 404 {
		t.Fatalf("clone of missing bot: %d", code)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The event stream opens with the UI build, so pages can reload after a
// restart that changed the UI.
func TestEventsHelloCarriesUIVersion(t *testing.T) {
	srv, c := newTestServer(t, t.TempDir())
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatalf("login: %d", code)
	}
	resp, err := c.Get(srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	want := fmt.Sprintf("event: hello\ndata: {\"ui\":%q}\n\n", uiVersion())
	if got := string(buf[:n]); got != want {
		t.Fatalf("first event = %q, want %q", got, want)
	}
}

// Loss reports are listed per bot and for all bots, served by file, and
// trimmed on request for pasting into an agent.
func TestLossReportEndpoints(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rep := &bot.LossReport{GameID: "abcd1234", Result: "loss", Status: "outoftime", EndedAt: time.Now(),
		Plies:  []bot.PlyTrace{{Ply: 0, Side: "us", Move: "e2e4", TelemetryLast: json.RawMessage(`{"kind":"tick"}`)}},
		Log:    []bot.GameLogLine{{Level: "debug", Message: "engine: noise"}, {Level: "info", Message: "kept"}},
		Engine: bot.EngineReport{Options: []engine.Option{{Name: "Hash"}}}}
	if _, err := st.SaveLossReport("b1", rep); err != nil {
		t.Fatal(err)
	}
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, out := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"B1"}`, true); code != 201 || out["id"] != "b1" {
		t.Fatalf("create bot: %d %v", code, out)
	}
	for _, path := range []string{"/api/bots/b1/losses", "/api/losses"} {
		code, out := call(t, c, "GET", srv.URL+path, "", false)
		list, _ := out["reports"].([]any)
		if code != 200 || len(list) != 1 {
			t.Fatalf("%s: %d %v", path, code, out)
		}
		r := list[0].(map[string]any)
		if r["bot"] != "b1" || r["game_id"] != "abcd1234" || !strings.HasSuffix(r["file"].(string), "_abcd1234.json") || r["bytes"].(float64) == 0 || !filepath.IsAbs(r["path"].(string)) {
			t.Errorf("%s summary: %v", path, r)
		}
	}
	get := func(q string) (int, string) {
		resp, err := c.Get(srv.URL + "/api/bots/b1/losses/abcd1234" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	code, full := get("")
	if code != 200 || !strings.Contains(full, "telemetry_last") || !strings.Contains(full, "engine: noise") {
		t.Errorf("full report: %d", code)
	}
	code, compact := get("?compact=1")
	if code != 200 || strings.Contains(compact, "telemetry_last") || strings.Contains(compact, "engine: noise") || !strings.Contains(compact, "kept") || !strings.Contains(compact, "compact copy") {
		t.Errorf("compact report: %d %s", code, compact)
	}
	if code, _ := get("?file=../../auth.json"); code != 404 {
		t.Errorf("path traversal: %d", code)
	}
}

func TestStopAll(t *testing.T) {
	srv, c := newTestServer(t, t.TempDir())
	if code, _ := call(t, c, "POST", srv.URL+"/api/stop-all", `{}`, true); code != 401 {
		t.Fatalf("stop-all before login: %d, want 401", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatal("login")
	}
	for _, n := range []string{"A", "B"} {
		if code, _ := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"`+n+`"}`, true); code != 201 {
			t.Fatalf("create bot %s", n)
		}
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/stop-all", `{}`, false); code != 403 {
		t.Fatalf("stop-all without CSRF header: %d, want 403", code)
	}
	// Stopped bots stay stopped; both a graceful and a forced stop succeed.
	for _, body := range []string{`{}`, `{"force":true}`} {
		if code, out := call(t, c, "POST", srv.URL+"/api/stop-all", body, true); code != 200 || out["ok"] != true {
			t.Fatalf("stop-all %s: %d %v", body, code, out)
		}
	}
	for _, id := range []string{"a", "b"} {
		if code, out := call(t, c, "GET", srv.URL+"/api/bots/"+id, "", true); code != 200 || out["status"] != "stopped" {
			t.Fatalf("bot %s after stop-all: %d %v", id, code, out["status"])
		}
	}
}

// Analytics counts every bot's history, or the bots asked for, filtered.
func TestAnalyticsEndpoint(t *testing.T) {
	dir := t.TempDir()
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "GET", srv.URL+"/api/analytics", "", false); code != 401 {
		t.Fatalf("analytics before login: %d, want 401", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatal("login")
	}
	for _, n := range []string{"A", "B"} {
		if code, _ := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"`+n+`"}`, true); code != 201 {
			t.Fatalf("create bot %s", n)
		}
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, r := range []struct{ bot, result, speed string }{{"a", "win", "blitz"}, {"a", "loss", "bullet"}, {"b", "draw", "blitz"}} {
		if err := st.AppendHistory(r.bot, bot.GameRecord{ID: fmt.Sprintf("g%d", i), Opponent: "x", Color: "white", Result: r.result, Speed: r.speed, EndedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]float64{"": 3, "?bot=a": 2, "?speed=blitz": 2, "?bot=b&speed=bullet": 0} {
		code, out := call(t, c, "GET", srv.URL+"/api/analytics"+q, "", false)
		if code != 200 || out["games"] != want {
			t.Fatalf("analytics%s: %d games=%v, want %v", q, code, out["games"], want)
		}
	}
	resp, err := c.Get(srv.URL + "/analytics")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("analytics page: %v %v", err, resp)
	}
	resp.Body.Close()
}

// The history page lists every bot's games together, paged and filtered.
func TestAllHistoryEndpoint(t *testing.T) {
	dir := t.TempDir()
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "GET", srv.URL+"/api/history", "", false); code != 401 {
		t.Fatalf("history before login: %d, want 401", code)
	}
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatal("login")
	}
	for _, n := range []string{"A", "B"} {
		if code, _ := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"`+n+`"}`, true); code != 201 {
			t.Fatalf("create bot %s", n)
		}
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, r := range []struct{ bot, result string }{{"a", "win"}, {"b", "loss"}, {"a", "draw"}} {
		if err := st.AppendHistory(r.bot, bot.GameRecord{ID: fmt.Sprintf("g%d", i), Opponent: "x", Color: "white", Result: r.result, Speed: "blitz", EndedAt: now.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]string{
		"":                   "a:g2 b:g1 a:g0 /3",
		"?bot=a":             "a:g2 a:g0 /2",
		"?result=loss":       "b:g1 /1",
		"?limit=1&offset=1":  "b:g1 /3",
		"?limit=0&offset=-5": "a:g2 b:g1 a:g0 /3",
		"?q=nobody":          "/0",
	} {
		code, out := call(t, c, "GET", srv.URL+"/api/history"+q, "", false)
		got := ""
		list, _ := out["games"].([]any)
		for _, g := range list {
			m := g.(map[string]any)
			got += fmt.Sprintf("%v:%v ", m["bot"], m["id"])
		}
		if got += fmt.Sprintf("/%v", out["total"]); code != 200 || got != want {
			t.Errorf("history%s: %d %q, want %q", q, code, got, want)
		}
	}
	resp, err := c.Get(srv.URL + "/history")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("history page: %v %v", err, resp)
	}
	resp.Body.Close()
}

func TestGameLogEndpoints(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	pgn := "[Result \"1-0\"]\n\n1. e4 1-0\n"
	rep := &bot.LossReport{GameID: "abcd1234", Result: "win", Status: "mate", EndedAt: time.Now(), PGN: pgn,
		Log: []bot.GameLogLine{{Level: "debug", Message: "engine: noise"}, {Level: "info", Message: "kept"}}}
	if _, err := st.SaveGameReport("b1", rep); err != nil {
		t.Fatal(err)
	}
	srv, c := newTestServer(t, dir)
	if code, _ := call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, out := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"B1"}`, true); code != 201 || out["id"] != "b1" {
		t.Fatalf("create bot: %d %v", code, out)
	}
	if code, out := call(t, c, "GET", srv.URL+"/api/bots/b1/config", "", false); code != 200 || out["config"].(map[string]any)["log_games"] != true {
		t.Errorf("a new bot should log its games: %d %v", code, out["config"])
	}
	for _, path := range []string{"/api/bots/b1/gamelog", "/api/gamelog"} {
		code, out := call(t, c, "GET", srv.URL+path, "", false)
		list, _ := out["reports"].([]any)
		if code != 200 || len(list) != 1 || list[0].(map[string]any)["result"] != "win" {
			t.Fatalf("%s: %d %v", path, code, out)
		}
	}
	if code, out := call(t, c, "GET", srv.URL+"/api/bots/b1/losses", "", false); code != 200 || len(out["reports"].([]any)) != 0 {
		t.Errorf("a won game among the loss reports: %d %v", code, out)
	}
	get := func(path string) (int, string, http.Header) {
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}
	if code, body, _ := get("/api/bots/b1/gamelog/abcd1234?compact=1"); code != 200 || strings.Contains(body, "engine: noise") || !strings.Contains(body, "kept") {
		t.Errorf("compact game report: %d %s", code, body)
	}
	if code, _, _ := get("/api/bots/b1/gamelog/nosuchgame"); code != 404 {
		t.Errorf("missing game report: %d", code)
	}
	for _, path := range []string{"/api/bots/b1/games.pgn", "/api/games.pgn"} {
		code, body, h := get(path)
		if code != 200 || body != pgn+"\n" || !strings.Contains(h.Get("Content-Disposition"), ".pgn") {
			t.Errorf("%s: %d %q %v", path, code, body, h)
		}
	}
}
