package web

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shinkansen/internal/bot"
	"shinkansen/internal/schedule"
	"shinkansen/internal/store"
)

func TestSchedulesAPI(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetPassword("admin", "correct-horse"); err != nil {
		t.Fatal(err)
	}
	ws := New(bot.NewManager(st), st, false)
	if ws.Schedules, err = schedule.New(st, nil); err != nil { // not running: nothing is sent
		t.Fatal(err)
	}
	srv := httptest.NewServer(ws.Handler())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}

	if code, _ := call(t, c, "GET", srv.URL+"/api/schedules", "", false); code != 401 {
		t.Fatalf("unauthenticated: %d", code)
	}
	call(t, c, "POST", srv.URL+"/api/login", `{"username":"admin","password":"correct-horse"}`, true)

	if code, out := call(t, c, "PUT", srv.URL+"/api/schedules/token", `{"token":" lip_secret9876 "}`, true); code != 200 || out["token_hint"] != "****9876" {
		t.Fatalf("token: %d %v", code, out)
	}
	if fi, err := os.Stat(filepath.Join(dir, "schedules.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("schedules.json: %v %v", fi, err)
	}
	body := `{"enabled":true,"kind":"arena","repeat":"weekly","weekdays":[5],"time":"18:00","timezone":"Europe/Paris","lead_hours":24,"name":"Friday","limit":180,"increment":0,"minutes":60,"rated":true}`
	code, out := call(t, c, "POST", srv.URL+"/api/schedules", body, true)
	if code != 200 || out["id"] == "" {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	if code, _ := call(t, c, "PUT", srv.URL+"/api/schedules/"+id, strings.Replace(body, `[5]`, `[]`, 1), true); code != 400 {
		t.Fatalf("invalid edit: %d", code)
	}
	_, out = call(t, c, "GET", srv.URL+"/api/schedules", "", false)
	list := out["schedules"].([]any)
	if len(list) != 1 || len(list[0].(map[string]any)["next"].([]any)) != 3 || out["token_hint"] != "****9876" {
		t.Fatalf("list: %v", out)
	}
	if code, _ := call(t, c, "DELETE", srv.URL+"/api/schedules/"+id, "", true); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := call(t, c, "DELETE", srv.URL+"/api/schedules/"+id, "", true); code != 404 {
		t.Fatalf("delete again: %d", code)
	}
}
