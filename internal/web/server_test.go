package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"shinkansen/internal/bot"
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
