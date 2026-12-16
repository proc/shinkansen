package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPlayerProfile(t *testing.T) {
	var asked atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/user/Rival", func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"id":"rival","username":"Rival","title":"BOT","perfs":{"blitz":{"games":12,"rating":2893}},"createdAt":1582579972726,"playTime":{"total":540000},"count":{"all":1152,"rated":840}}`))
	})
	mux.HandleFunc("GET /api/users/status", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ids") != "Rival" {
			t.Errorf("status of %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"id":"rival","name":"Rival","online":true}]`))
	})
	site := httptest.NewServer(mux)
	defer site.Close()

	srv, c := newTestServer(t, t.TempDir())
	if code, _ := call(t, c, "GET", srv.URL+"/api/bots/x/player/Rival", "", false); code != 401 {
		t.Fatalf("without login: %d", code)
	}
	call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true)
	if code, out := call(t, c, "POST", srv.URL+"/api/bots", `{"name":"x"}`, true); code != 201 {
		t.Fatalf("create: %v", out)
	}
	_, out := call(t, c, "GET", srv.URL+"/api/bots/x/config", "", false)
	cfg := out["config"].(map[string]any)
	cfg["url"] = site.URL + "/"
	body, _ := json.Marshal(cfg)
	if code, out := call(t, c, "PUT", srv.URL+"/api/bots/x/config", string(body), true); code != 200 {
		t.Fatalf("config: %v", out)
	}

	for _, name := range []string{"Rival", "rival"} { // the second from the cache
		code, p := call(t, c, "GET", srv.URL+"/api/bots/x/player/"+name, "", false)
		if code != 200 || p["username"] != "Rival" || p["online"] != true || p["count"].(map[string]any)["rated"] != 840.0 {
			t.Fatalf("%s: %d %v", name, code, p)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("lichess asked %d times, want once", n)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/api/bots/x/player/nobody", "", false); code != 404 {
		t.Errorf("unknown player: %d", code)
	}
	if code, _ := call(t, c, "GET", srv.URL+"/api/bots/x/player/a%2Fb", "", false); code != 400 {
		t.Errorf("bad name: %d", code)
	}
}
