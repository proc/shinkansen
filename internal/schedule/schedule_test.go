package schedule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func arena() Schedule {
	return Schedule{Enabled: true, Kind: Arena, Repeat: Daily, Time: "18:00", Timezone: "UTC", LeadHours: 24,
		Name: "Evening Blitz", Limit: 180, Increment: 2, Minutes: 60, Rated: true, Berserk: true, BotsAllowed: true}
}

func swiss() Schedule {
	s := arena()
	s.Kind, s.Team, s.Rounds, s.RoundInterval = Swiss, "https://lichess.org/team/My-Team", 7, 60
	return s
}

func TestStarts(t *testing.T) {
	// Wednesday 16 December 2026, 19:00 UTC: today's 18:00 has passed.
	from := time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		set  func(*Schedule)
		from time.Time
		want string
	}{
		{"daily", func(s *Schedule) {}, from, "2026-12-17T18:00:00Z 2026-12-18T18:00:00Z 2026-12-19T18:00:00Z"},
		{"weekly", func(s *Schedule) { s.Repeat, s.Weekdays = Weekly, []int{6, 1} }, from,
			"2026-12-19T18:00:00Z 2026-12-21T18:00:00Z 2026-12-26T18:00:00Z"},
		{"monthly, last day of shorter months", func(s *Schedule) { s.Repeat, s.MonthDay = Monthly, 31 },
			time.Date(2027, 1, 31, 19, 0, 0, 0, time.UTC), "2027-02-28T18:00:00Z 2027-03-31T18:00:00Z 2027-04-30T18:00:00Z"},
		{"once", func(s *Schedule) { s.Repeat, s.Date = Once, "2026-12-25" }, from, "2026-12-25T18:00:00Z"},
		{"once, passed", func(s *Schedule) { s.Repeat, s.Date = Once, "2026-12-16" }, from, ""},
		// 18:00 in New York is 23:00 UTC in winter and 22:00 in summer.
		{"daylight saving", func(s *Schedule) { s.Timezone = "America/New_York" },
			time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC), "2027-03-13T23:00:00Z 2027-03-14T22:00:00Z 2027-03-15T22:00:00Z"},
		// Already tomorrow in Auckland.
		{"far zone", func(s *Schedule) { s.Timezone = "Pacific/Auckland" }, from,
			"2026-12-17T05:00:00Z 2026-12-18T05:00:00Z 2026-12-19T05:00:00Z"},
	} {
		s := arena()
		tc.set(&s)
		if err := s.Normalize(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var got []string
		for _, x := range s.Starts(tc.from, time.Time{}, 3) {
			got = append(got, x.UTC().Format(time.RFC3339))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: got %v, want %s", tc.name, got, tc.want)
		}
	}
	s := arena()
	if got := s.Starts(from, from.Add(30*time.Hour), 9); len(got) != 1 {
		t.Errorf("until not respected: %v", got)
	}
}

func TestNormalize(t *testing.T) {
	s := swiss()
	if err := s.Normalize(); err != nil || s.Team != "my-team" || s.BotsAllowed {
		t.Fatalf("swiss: %v %+v", err, s)
	}
	for name, set := range map[string]func(*Schedule){
		"no team for a swiss": func(s *Schedule) { s.Kind, s.Rounds = Swiss, 5 },
		"no weekdays":         func(s *Schedule) { s.Repeat = Weekly },
		"bad weekday":         func(s *Schedule) { s.Repeat, s.Weekdays = Weekly, []int{7} },
		"bad date":            func(s *Schedule) { s.Repeat, s.Date = Once, "2026-02-30" },
		"bad time":            func(s *Schedule) { s.Time = "25:00" },
		"bad zone":            func(s *Schedule) { s.Timezone = "Mars/Base" },
		"clock":               func(s *Schedule) { s.Limit = 200 },
		"no clock":            func(s *Schedule) { s.Limit, s.Increment = 0, 0 },
		"length":              func(s *Schedule) { s.Minutes = 61 },
		"too short for clock": func(s *Schedule) { s.Limit, s.Minutes = 3600, 60 },
		"name":                func(s *Schedule) { s.Name = strings.Repeat("x", 31) },
		"ratings":             func(s *Schedule) { s.MinRating, s.MaxRating = 2000, 1500 },
		"lead":                func(s *Schedule) { s.LeadHours = 0 },
		"unknown variable":    func(s *Schedule) { s.Name = "Blitz {dat}" },
		"stray brace":         func(s *Schedule) { s.Name = "Blitz {date" },
		"long once filled in": func(s *Schedule) { s.Name = "Evening {speed} {weekday} {date}" },
		"bad random clock":    func(s *Schedule) { s.Clocks = []Clock{{180, 0}, {200, 0}} },
		"random too slow":     func(s *Schedule) { s.Clocks = []Clock{{180, 0}, {3600, 0}} },
		"random no clock":     func(s *Schedule) { s.Clocks = []Clock{{0, 0}} },
	} {
		s := arena()
		set(&s)
		if s.Normalize() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRandomClocks(t *testing.T) {
	s := arena()
	s.ID = "abc"
	s.Clocks = []Clock{{60, 0}, {180, 0}, {180, 0}, {180, 2}, {300, 3}}
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if len(s.Clocks) != 4 || s.Limit != 60 || s.Increment != 0 || !s.Berserk {
		t.Fatalf("normalized: %+v", s)
	}
	if got := s.Clocks[3].String(); got != "5+3" {
		t.Errorf("clock text %q", got)
	}
	// One start always gets the same clock; over many starts, all of them.
	start := time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)
	seen := map[Clock]int{}
	for i := range 200 {
		at := start.AddDate(0, 0, i)
		c := s.ClockFor(at)
		if c != s.ClockFor(at) || !slices.Contains(s.Clocks, c) {
			t.Fatalf("pick for %s: %v", at, c)
		}
		seen[c]++
	}
	if len(seen) != 4 {
		t.Errorf("200 picks used %d of 4 clocks: %v", len(seen), seen)
	}
	// No list: the schedule's one clock.
	s.Clocks = nil
	if c := s.ClockFor(start); c != (Clock{60, 0}) {
		t.Errorf("fixed clock: %v", c)
	}
}

func TestNameVariables(t *testing.T) {
	s := arena()
	s.Variant, s.Timezone = "chess960", "America/Los_Angeles"
	// 02:00 UTC on 1 January is still 31 December, 18:00, in Los Angeles.
	start := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"Blitz {date}":              "Blitz 12-31-26",
		"{speed} {clock} {date}":    "Blitz 3+2 12-31-26",
		"{Weekday} { month } {day}": "Thursday December 31",
		"{variant} {time} {year}":   "Chess960 18:00 2026",
		"Plain":                     "Plain",
	} {
		s.Name = name
		if err := s.Normalize(); err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		if got, err := s.NameFor(start, s.ClockFor(start)); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", name, got, err, want)
		}
	}
	// A template longer than 30 characters is fine if what it gives fits.
	s.Name = "{speed} {clock} {variant} {date}"
	if err := s.Normalize(); err != nil {
		t.Error(err)
	}
	for c, want := range map[Clock]string{{15, 0}: "UltraBullet", {60, 0}: "Bullet", {180, 2}: "Blitz", {600, 0}: "Rapid", {1800, 20}: "Classical"} {
		if got := speedName(c); got != want {
			t.Errorf("speed of %s: %s, want %s", c, got, want)
		}
	}
}

func TestSchedulerNamesEachTournament(t *testing.T) {
	f := newFake(t)
	sc := arena()
	sc.Name, sc.LeadHours = "{speed} {clock} {date}", 48
	sc.Clocks = []Clock{{60, 0}, {180, 2}, {300, 0}}
	s, m, now := setup(t, f, sc)
	ctx := context.Background()
	s.pass(ctx)
	open(t, m, now).pass(ctx)
	if len(f.forms) != 2 {
		t.Fatalf("created %d, want 2", len(f.forms))
	}
	e := s.List()[0]
	for i, date := range []string{"12-17-26", "12-18-26"} {
		ms, _ := strconv.ParseInt(f.forms[i].Get("startDate"), 10, 64)
		c := e.ClockFor(time.UnixMilli(ms))
		if got, want := f.forms[i].Get("name"), speedName(c)+" "+c.String()+" "+date; got != want {
			t.Errorf("tournament %d named %q, want %q", i, got, want)
		}
	}
	if e.Name != "{speed} {clock} {date}" {
		t.Errorf("the schedule's own name changed: %q", e.Name)
	}
}

func TestSchedulerPicksAClock(t *testing.T) {
	f := newFake(t)
	sc := arena()
	sc.LeadHours = 168
	sc.Clocks = []Clock{{60, 0}, {60, 3}, {180, 2}, {300, 0}}
	s, m, now := setup(t, f, sc)
	ctx := context.Background()
	s.pass(ctx)
	open(t, m, now).pass(ctx) // a restart creates nothing more
	if len(f.forms) != 7 {
		t.Fatalf("created %d, want 7", len(f.forms))
	}
	e := s.List()[0]
	used := map[string]bool{}
	for i, form := range f.forms {
		ms, _ := strconv.ParseInt(form.Get("startDate"), 10, 64)
		c := e.ClockFor(time.UnixMilli(ms))
		if got := form.Get("clockTime") + "+" + form.Get("clockIncrement"); got != c.String() {
			t.Errorf("tournament %d: clock %s, want %s", i, got, c)
		}
		// Berserk only where lichess allows it: not 1+3.
		if got, want := form.Get("berserkable"), strconv.FormatBool(c != Clock{60, 3}); got != want {
			t.Errorf("tournament %d (%s): berserkable %s", i, c, got)
		}
		used[c.String()] = true
	}
	if len(used) < 2 {
		t.Errorf("7 tournaments all got the same clock: %v", used)
	}
}

// memStore keeps the state as its JSON, as the real store does.
type memStore struct {
	data []byte
	fail bool
}

func (m *memStore) LoadSchedules() (st State, err error) {
	if m.data != nil {
		err = json.Unmarshal(m.data, &st)
	}
	return
}

func (m *memStore) SaveSchedules(st State) (err error) {
	if m.fail {
		return errors.New("disk full")
	}
	m.data, err = json.Marshal(st)
	return
}

// fakeLichess creates tournaments, or fails as told.
type fakeLichess struct {
	*httptest.Server
	posts []string // path and form of each creation
	forms []url.Values
	fail  func(w http.ResponseWriter) // replaces a creation's answer
	lost  bool                        // with fail: created all the same
	// ids deleted on lichess since; looks counts the times one was asked for
	deleted map[string]bool
	looks   int
}

func newFake(t *testing.T) *fakeLichess {
	f := &fakeLichess{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lip_test" {
			http.Error(w, `{"error":"No such token"}`, 401)
			return
		}
		_ = r.ParseForm()
		switch {
		case r.Method == "POST" && (r.URL.Path == "/api/tournament" || strings.HasPrefix(r.URL.Path, "/api/swiss/new/")):
			if f.fail != nil {
				if f.lost {
					f.posts, f.forms = append(f.posts, r.URL.Path), append(f.forms, r.PostForm)
				}
				f.fail(w)
				return
			}
			f.posts, f.forms = append(f.posts, r.URL.Path), append(f.forms, r.PostForm)
			fmt.Fprintf(w, `{"id":"t%d","fullName":"X Arena","name":"X","startsAt":"2026-12-17T18:00:00Z"}`, len(f.posts))
		case r.Method == "GET" && (strings.HasPrefix(r.URL.Path, "/api/tournament/t") || strings.HasPrefix(r.URL.Path, "/api/swiss/t")):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			n, _ := strconv.Atoi(id[1:])
			f.looks++
			if n < 1 || n > len(f.posts) || f.deleted[id] {
				http.NotFound(w, r)
				return
			}
			fmt.Fprintf(w, `{"id":%q}`, id)
		case r.URL.Path == "/api/account":
			fmt.Fprint(w, `{"id":"boss","username":"Boss"}`)
		case r.URL.Path == "/api/user/Boss/tournament/created":
			for i, p := range f.forms {
				fmt.Fprintf(w, `{"id":"t%d","fullName":"%s Arena","startsAt":%s,"clock":{"limit":180,"increment":2}}`+"\n", i+1, p.Get("name"), p.Get("startDate"))
			}
		case r.URL.Path == "/api/team/my-team/swiss":
			for i, p := range f.forms {
				fmt.Fprintf(w, `{"id":"t%d","name":"%s","startsAt":"2026-12-17T18:00:00Z","clock":{"limit":180,"increment":2}}`+"\n", i+1, p.Get("name"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func setup(t *testing.T, f *fakeLichess, sc Schedule) (*Scheduler, *memStore, *time.Time) {
	t.Helper()
	m := &memStore{}
	if err := m.SaveSchedules(State{URL: f.URL, Token: "lip_test"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC)
	s := open(t, m, &now)
	if _, err := s.Put(sc); err != nil {
		t.Fatal(err)
	}
	return s, m, &now
}

func open(t *testing.T, m *memStore, now *time.Time) *Scheduler {
	t.Helper()
	s, err := New(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return *now }
	return s
}

func TestCreatesEachTournamentOnce(t *testing.T) {
	f := newFake(t)
	s, m, now := setup(t, f, arena())
	ctx := context.Background()
	s.pass(ctx)
	s.pass(ctx)
	open(t, m, now).pass(ctx) // a restart
	if len(f.posts) != 1 {
		t.Fatalf("created %d, want 1", len(f.posts))
	}
	want := map[string]string{"clockTime": "3", "clockIncrement": "2", "minutes": "60", "startDate": "1797530400000",
		"name": "Evening Blitz", "rated": "true", "berserkable": "true", "conditions.bots": "true", "variant": "standard"}
	for k, v := range want {
		if got := f.forms[0].Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if f.forms[0].Has("conditions.minRating.rating") || f.forms[0].Has("conditions.teamMember.teamId") {
		t.Errorf("unset conditions sent: %v", f.forms[0])
	}
	if v := s.List()[0]; len(v.Created) != 1 || v.Created[0].URL != f.URL+"/tournament/t1" || v.Error != "" {
		t.Fatalf("entry: %+v", v)
	}
	*now = now.Add(24 * time.Hour)
	s.pass(ctx)
	if len(f.posts) != 2 {
		t.Fatalf("next day: created %d, want 2", len(f.posts))
	}
}

func TestDeletedOnLichessIsDroppedNotRecreated(t *testing.T) {
	f := newFake(t)
	sc := arena()
	sc.LeadHours = 48
	s, m, now := setup(t, f, sc)
	ctx := context.Background()
	s.pass(ctx)
	if len(f.posts) != 2 {
		t.Fatalf("created %d, want 2", len(f.posts))
	}
	gone := func() (n int) {
		for _, c := range s.List()[0].Created {
			if c.Gone {
				n++
			}
		}
		return
	}
	if gone() != 0 {
		t.Fatal("marked gone while still on lichess")
	}

	// Deleted on lichess. Nothing is asked again so soon…
	f.deleted = map[string]bool{"t1": true}
	looks := f.looks
	s.pass(ctx)
	if f.looks != looks || gone() != 0 {
		t.Fatalf("checked again at once: %d looks", f.looks-looks)
	}
	// …but it is, once the panel has asked for the schedules a while later.
	*now = now.Add(time.Minute)
	s.List()
	s.pass(ctx)
	v := s.List()[0]
	if len(v.Created) != 2 || !v.Created[0].Gone || v.Created[1].Gone {
		t.Fatalf("created: %+v", v.Created)
	}
	// It is not created again, now or after a restart.
	*now = now.Add(10 * time.Minute)
	s.pass(ctx)
	open(t, m, now).pass(ctx)
	if len(f.posts) != 2 {
		t.Fatalf("created again: %d posts", len(f.posts))
	}
	// Unasked, lichess is looked at only every few minutes; the one that
	// is gone, not at all.
	looks = f.looks
	*now = now.Add(time.Minute)
	s.pass(ctx)
	if f.looks != looks {
		t.Errorf("looked again after a minute, unasked")
	}
	*now = now.Add(verifyEvery)
	s.pass(ctx)
	if f.looks != looks+1 {
		t.Errorf("looks after %s: %d, want 1", verifyEvery, f.looks-looks)
	}
}

// With recreate_deleted, a tournament deleted on lichess is made again, once.
func TestDeletedOnLichessIsRecreatedIfAsked(t *testing.T) {
	f := newFake(t)
	sc := arena()
	sc.LeadHours, sc.RecreateDeleted = 48, true
	s, m, now := setup(t, f, sc)
	ctx := context.Background()
	s.pass(ctx)
	f.deleted = map[string]bool{"t1": true}
	*now = now.Add(10 * time.Minute)
	s.pass(ctx)
	if len(f.posts) != 3 || f.forms[2].Get("startDate") != f.forms[0].Get("startDate") {
		t.Fatalf("posts %d, starts %v", len(f.posts), f.forms)
	}
	v := s.List()[0]
	if len(v.Created) != 2 || v.Created[0].ID != "t3" || v.Created[0].Gone || v.Created[1].ID != "t2" {
		t.Fatalf("created: %+v", v.Created)
	}
	*now = now.Add(10 * time.Minute)
	s.pass(ctx)
	open(t, m, now).pass(ctx)
	if len(f.posts) != 3 {
		t.Fatalf("created yet again: %d posts", len(f.posts))
	}

	// Turned on later, it also brings back one skipped before.
	sc = s.List()[0].Schedule
	sc.RecreateDeleted = false
	if _, err := s.Put(sc); err != nil {
		t.Fatal(err)
	}
	f.deleted["t2"] = true
	*now = now.Add(10 * time.Minute)
	s.pass(ctx)
	if len(f.posts) != 3 {
		t.Fatalf("recreated with the option off: %d posts", len(f.posts))
	}
	sc.RecreateDeleted = true
	if _, err := s.Put(sc); err != nil {
		t.Fatal(err)
	}
	s.pass(ctx)
	if len(f.posts) != 4 || f.forms[3].Get("startDate") != f.forms[1].Get("startDate") {
		t.Fatalf("option turned on: %d posts", len(f.posts))
	}
}

// An error is not a deletion.
func TestUnreachableLichessDeletesNothing(t *testing.T) {
	f := newFake(t)
	s, _, now := setup(t, f, arena())
	ctx := context.Background()
	s.pass(ctx)
	f.Close()
	*now = now.Add(time.Hour)
	s.pass(ctx)
	if c := s.List()[0].Created; len(c) != 1 || c[0].Gone {
		t.Fatalf("created: %+v", c)
	}
}

func TestSwiss(t *testing.T) {
	f := newFake(t)
	s, _, _ := setup(t, f, swiss())
	s.pass(context.Background())
	if len(f.posts) != 1 || f.posts[0] != "/api/swiss/new/my-team" {
		t.Fatalf("posts: %v", f.posts)
	}
	for k, v := range map[string]string{"clock.limit": "180", "clock.increment": "2", "nbRounds": "7", "roundInterval": "60", "startsAt": "1797530400000"} {
		if got := f.forms[0].Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if u := s.List()[0].Created[0].URL; u != f.URL+"/swiss/t1" {
		t.Error(u)
	}
}

func TestRefusalIsShownAndRetriedLater(t *testing.T) {
	f := newFake(t)
	f.fail = func(w http.ResponseWriter) { http.Error(w, `{"error":"nope"}`, 400) }
	s, _, now := setup(t, f, arena())
	s.pass(context.Background())
	if v := s.List()[0]; !strings.Contains(v.Error, "nope") || !v.Pending.IsZero() || !v.RetryAt.Equal(now.Add(maxRetry)) {
		t.Fatalf("after refusal: %+v", v)
	}
	f.fail = nil
	s.pass(context.Background())
	if len(f.posts) != 0 {
		t.Fatal("retried before its time")
	}
	*now = now.Add(maxRetry)
	s.pass(context.Background())
	if v := s.List()[0]; len(f.posts) != 1 || v.Error != "" || v.Fails != 0 {
		t.Fatalf("after retry: %+v", v)
	}
}

// A creation that went through but whose answer was lost must not be
// repeated, across a restart too.
func TestLostAnswerIsNotDuplicated(t *testing.T) {
	for _, sc := range []Schedule{arena(), swiss()} {
		f := newFake(t)
		f.lost = true
		f.fail = func(w http.ResponseWriter) { http.Error(w, "bad gateway", 502) }
		s, m, now := setup(t, f, sc)
		s.pass(context.Background())
		f.fail = nil
		*now = now.Add(time.Hour)
		s = open(t, m, now)
		s.pass(context.Background())
		if v := s.List()[0]; len(f.posts) != 1 || len(v.Created) != 1 || v.Created[0].ID != "t1" {
			t.Fatalf("%s: %d created, entry %+v", sc.Kind, len(f.posts), v)
		}
	}
}

func TestNothingIsCreatedUnlessSaved(t *testing.T) {
	f := newFake(t)
	s, m, _ := setup(t, f, arena())
	m.fail = true
	s.pass(context.Background())
	if len(f.posts) != 0 {
		t.Fatal("created without a record of it")
	}
}

func TestDisabledPassedAndEdited(t *testing.T) {
	f := newFake(t)
	sc := arena()
	sc.Enabled = false
	s, _, _ := setup(t, f, sc)
	s.pass(context.Background())
	if len(f.posts) != 0 {
		t.Fatal("a disabled schedule created a tournament")
	}
	past := arena()
	past.Repeat, past.Date = Once, "2026-12-01"
	if _, err := s.Put(past); err == nil {
		t.Fatal("accepted a date that has passed")
	}
	sc = s.List()[0].Schedule
	sc.Enabled = true
	if _, err := s.Put(sc); err != nil {
		t.Fatal(err)
	}
	s.pass(context.Background())
	sc.Name = "Renamed"
	if _, err := s.Put(sc); err != nil {
		t.Fatal(err)
	}
	s.pass(context.Background())
	if len(f.posts) != 1 {
		t.Fatalf("created %d, want 1: an edit must not repeat what exists", len(f.posts))
	}
	sc.ID = "missing"
	if _, err := s.Put(sc); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
