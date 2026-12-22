package schedule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"shinkansen/internal/lichess"
)

const (
	tick = 30 * time.Second
	// minNotice: a start closer than this is missed, not created late.
	minNotice = 2 * time.Minute
	// maxAhead bounds the tournaments created ahead for one schedule.
	maxAhead = 7
	keepPast = 10
	maxRetry = 30 * time.Minute
	// verifyEvery is how often lichess is asked whether the tournaments
	// still to come exist; verifySoon, how soon after the last time when
	// someone is looking at the schedules.
	verifyEvery = 5 * time.Minute
	verifySoon  = 30 * time.Second
)

// ErrNotFound is returned for a schedule that does not exist.
var ErrNotFound = errors.New("no such schedule")

// Tournament is one that a schedule created.
type Tournament struct {
	Start time.Time `json:"start"`
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	URL   string    `json:"url"`
	// Gone: it was deleted on lichess. The record stays, so that it is not
	// created again for the same start, unless the schedule asks for that
	// (recreate_deleted): then the new one takes this record's place.
	Gone bool `json:"gone,omitempty"`
}

// Entry is a schedule with what became of it.
type Entry struct {
	Schedule
	Created []Tournament `json:"created"`
	Error   string       `json:"error,omitempty"`
	RetryAt time.Time    `json:"retry_at,omitzero"`
	Fails   int          `json:"fails,omitempty"`
	// Pending is the start of a tournament whose creation was begun and
	// whose outcome is not known (a crash, a timeout). Lichess is asked
	// whether it exists before another is created.
	Pending time.Time `json:"pending,omitzero"`
}

// State is everything the scheduler persists, the token included.
type State struct {
	URL       string   `json:"url,omitempty"` // lichess, unless set
	Token     string   `json:"token"`
	Schedules []*Entry `json:"schedules"`
}

type Persister interface {
	LoadSchedules() (State, error)
	SaveSchedules(State) error
}

// Scheduler creates the tournaments that are due.
type Scheduler struct {
	store    Persister
	onChange func()
	now      func() time.Time
	wake     chan struct{}

	runMu sync.Mutex // one pass at a time

	mu         sync.Mutex
	state      State
	client     *lichess.Client
	lastVerify time.Time
	looking    bool // the panel asked for the schedules since
}

// New loads the saved schedules. onChange (may be nil) is called after
// anything the panel shows has changed.
func New(store Persister, onChange func()) (*Scheduler, error) {
	st, err := store.LoadSchedules()
	if err != nil {
		return nil, err
	}
	if onChange == nil {
		onChange = func() {}
	}
	s := &Scheduler{store: store, onChange: onChange, now: time.Now, wake: make(chan struct{}, 1), state: st}
	s.client = lichess.New(s.baseURL(), st.Token)
	s.client.SetLabel("scheduler")
	return s, nil
}

func (s *Scheduler) baseURL() string {
	if s.state.URL != "" {
		return strings.TrimSuffix(s.state.URL, "/") + "/"
	}
	return "https://lichess.org/"
}

// Run creates tournaments as they come due, until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		s.pass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

func (s *Scheduler) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Token returns the saved token.
func (s *Scheduler) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Token
}

// SetToken saves the token and retries whatever was failing.
func (s *Scheduler) SetToken(tok string) error {
	s.mu.Lock()
	old := s.state.Token
	s.state.Token = strings.TrimSpace(tok)
	if err := s.store.SaveSchedules(s.state); err != nil {
		s.state.Token = old
		s.mu.Unlock()
		return err
	}
	s.client = lichess.New(s.baseURL(), s.state.Token)
	s.client.SetLabel("scheduler")
	for _, e := range s.state.Schedules {
		e.Error, e.RetryAt, e.Fails = "", time.Time{}, 0
	}
	s.mu.Unlock()
	s.onChange()
	s.poke()
	return nil
}

// Account returns the token's account and the teams it is in.
func (s *Scheduler) Account(ctx context.Context) (*lichess.User, []lichess.Team, error) {
	s.mu.Lock()
	c, tok := s.client, s.state.Token
	s.mu.Unlock()
	if tok == "" {
		return nil, nil, errors.New("no lichess token set")
	}
	u, err := c.Account(ctx)
	if err != nil {
		return nil, nil, err
	}
	teams, err := c.UserTeams(ctx, u.Username)
	return u, teams, err
}

// View is an entry as the panel shows it.
type View struct {
	Entry
	Next []time.Time `json:"next"`
}

func (s *Scheduler) List() []View {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.looking && s.now().Sub(s.lastVerify) >= verifySoon {
		s.looking = true
		s.poke() // drop what was deleted on lichess meanwhile
	}
	out := []View{}
	for _, e := range s.state.Schedules {
		v := View{Entry: *e, Next: []time.Time{}}
		v.Created = append([]Tournament{}, e.Created...)
		if e.Enabled {
			v.Next = append(v.Next, e.Starts(s.now(), time.Time{}, 3)...)
		}
		out = append(out, v)
	}
	return out
}

func (s *Scheduler) find(id string) (int, *Entry) {
	for i, e := range s.state.Schedules {
		if e.ID == id {
			return i, e
		}
	}
	return -1, nil
}

// Put creates a schedule (empty ID) or replaces the one with its ID. What
// was already created on lichess stays as it is.
func (s *Scheduler) Put(sc Schedule) (string, error) {
	if err := sc.Normalize(); err != nil {
		return "", err
	}
	if sc.Enabled && len(sc.Starts(s.now().Add(minNotice), time.Time{}, 1)) == 0 {
		return "", errors.New("that date has passed or is too close")
	}
	s.mu.Lock()
	old := slices.Clone(s.state.Schedules)
	if sc.ID == "" {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		sc.ID = hex.EncodeToString(b)
		s.state.Schedules = append(s.state.Schedules, &Entry{Schedule: sc})
	} else {
		i, e := s.find(sc.ID)
		if e == nil {
			s.mu.Unlock()
			return "", ErrNotFound
		}
		s.state.Schedules[i] = &Entry{Schedule: sc, Created: e.Created, Pending: e.Pending}
	}
	return sc.ID, s.commit(old)
}

func (s *Scheduler) Delete(id string) error {
	s.mu.Lock()
	old := slices.Clone(s.state.Schedules)
	i, e := s.find(id)
	if e == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	s.state.Schedules = slices.Delete(slices.Clone(old), i, i+1)
	return s.commit(old)
}

// commit saves a change to the schedules, or undoes it. It unlocks s.mu.
func (s *Scheduler) commit(old []*Entry) error {
	if err := s.store.SaveSchedules(s.state); err != nil {
		s.state.Schedules = old
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	s.onChange()
	s.poke()
	return nil
}

// job is one tournament to create.
type job struct {
	sc     Schedule
	start  time.Time
	check  bool // it may exist already
	client *lichess.Client
	base   string
}

// pass creates every tournament that is due, and those to create again
// because they were found deleted on lichess.
func (s *Scheduler) pass(ctx context.Context) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	s.createDue(ctx)
	if s.verify(ctx) {
		s.createDue(ctx)
	}
}

func (s *Scheduler) createDue(ctx context.Context) {
	s.mu.Lock()
	ids := make([]string, 0, len(s.state.Schedules))
	for _, e := range s.state.Schedules {
		ids = append(ids, e.ID)
	}
	s.mu.Unlock()
	for _, id := range ids {
		for ctx.Err() == nil {
			j, ok := s.begin(id)
			if !ok {
				break
			}
			t, err := j.run(ctx)
			s.finish(j, t, err)
			if err != nil {
				break
			}
		}
	}
}

// verify asks lichess, now and then, whether the tournaments still to come
// exist, and marks those deleted there as gone: they are no longer listed
// as on lichess, and are created again only if their schedule says so. It
// reports whether it found any.
func (s *Scheduler) verify(ctx context.Context) bool {
	type created struct {
		schedule, id string
		swiss        bool
	}
	s.mu.Lock()
	now := s.now()
	since := now.Sub(s.lastVerify)
	if s.state.Token == "" || since < verifySoon || since < verifyEvery && !s.looking {
		s.mu.Unlock()
		return false
	}
	s.lastVerify, s.looking = now, false
	var check []created
	for _, e := range s.state.Schedules {
		for _, t := range e.Created {
			if !t.Gone && t.ID != "" && t.Start.After(now) {
				check = append(check, created{e.ID, t.ID, e.Kind == Swiss})
			}
		}
	}
	client := s.client
	s.mu.Unlock()

	gone := map[string]bool{}
	for _, c := range check {
		exists, err := client.TournamentExists(ctx, c.swiss, c.id)
		if err != nil { // rate limited, offline: ask again next time
			log.Printf("scheduler: checking that %s still exists: %v", c.id, err)
			break
		}
		if !exists {
			gone[c.schedule+"/"+c.id] = true
		}
	}
	if len(gone) == 0 {
		return false
	}
	s.mu.Lock()
	for _, e := range s.state.Schedules {
		for i, t := range e.Created {
			if gone[e.ID+"/"+t.ID] {
				e.Created[i].Gone = true
				what := "it will not be created again"
				if e.RecreateDeleted {
					what = "creating it again"
				}
				log.Printf("scheduler: %s for %s was deleted on lichess; %s", e.label(), t.Start.Format(time.RFC1123), what)
			}
		}
	}
	if err := s.store.SaveSchedules(s.state); err != nil {
		log.Printf("scheduler: saving: %v", err)
	}
	s.mu.Unlock()
	s.onChange()
	return true
}

// begin picks the schedule's next due tournament and notes on disk that its
// creation is under way.
func (s *Scheduler) begin(id string) (job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, e := s.find(id)
	now := s.now()
	if e == nil || !e.Enabled || s.state.Token == "" || now.Before(e.RetryAt) {
		return job{}, false
	}
	for _, t := range e.Starts(now.Add(minNotice), now.Add(time.Duration(e.LeadHours)*time.Hour), maxAhead) {
		// One deleted on lichess still counts as made, unless the schedule
		// has them created again.
		if slices.ContainsFunc(e.Created, func(c Tournament) bool { return c.Start.Equal(t) && !(c.Gone && e.RecreateDeleted) }) {
			continue
		}
		j := job{sc: e.Schedule, start: t, check: e.Pending.Equal(t), client: s.client, base: s.baseURL()}
		c := e.ClockFor(t)
		if len(e.Clocks) > 0 { // this tournament's pick
			j.sc.Limit, j.sc.Increment = c.Limit, c.Increment
			j.sc.Berserk = e.Berserk && berserkOK(c)
		}
		if name, err := e.NameFor(t, c); err == nil { // Normalize saw to it
			j.sc.Name = name
		}
		e.Pending = t
		if err := s.store.SaveSchedules(s.state); err != nil {
			// Without the note a crash could create it twice.
			log.Printf("scheduler: not creating %s: saving: %v", e.label(), err)
			e.Error, e.RetryAt = "could not save: "+err.Error(), now.Add(time.Minute)
			return job{}, false
		}
		return j, true
	}
	return job{}, false
}

func (s *Scheduler) finish(j job, t Tournament, err error) {
	s.mu.Lock()
	_, e := s.find(j.sc.ID)
	switch {
	case err == nil:
		log.Printf("scheduler: created %s for %s: %s", j.sc.label(), j.start.Format(time.RFC1123), t.URL)
	default:
		log.Printf("scheduler: creating %s for %s: %v", j.sc.label(), j.start.Format(time.RFC1123), err)
	}
	if e == nil { // deleted meanwhile
		s.mu.Unlock()
		return
	}
	if err == nil {
		e.Error, e.RetryAt, e.Fails, e.Pending = "", time.Time{}, 0, time.Time{}
		// The new one replaces the record of a deleted one it stands in for.
		kept := slices.DeleteFunc(e.Created, func(c Tournament) bool { return c.Gone && c.Start.Equal(t.Start) })
		e.Created = prune(append(kept, t), s.now())
	} else {
		e.Fails++
		wait := min(time.Minute<<min(e.Fails-1, 5), maxRetry)
		var he *lichess.HTTPError
		if errors.As(err, &he) && he.Status >= 400 && he.Status < 500 {
			wait = max(maxRetry, he.RetryAfter) // asking again soon will not help
		}
		if refused(err) && !j.check {
			e.Pending = time.Time{}
		}
		e.Error, e.RetryAt = err.Error(), s.now().Add(wait)
	}
	if err := s.store.SaveSchedules(s.state); err != nil {
		log.Printf("scheduler: saving: %v", err)
	}
	s.mu.Unlock()
	s.onChange()
}

// refused reports whether err means that lichess created nothing, as
// opposed to a timeout or a gateway error, after which it may have.
func refused(err error) bool {
	var he *lichess.HTTPError
	return errors.Is(err, lichess.ErrRateLimited) || errors.As(err, &he) && he.Status >= 400 && he.Status < 500
}

// prune keeps the tournaments still to come and the latest past ones.
func prune(ts []Tournament, now time.Time) []Tournament {
	slices.SortFunc(ts, func(a, b Tournament) int { return a.Start.Compare(b.Start) })
	past := 0
	for past < len(ts) && ts[past].Start.Before(now) {
		past++
	}
	return slices.Clone(ts[max(past-keepPast, 0):])
}

func (s *Schedule) label() string {
	if s.Name == "" {
		return s.Kind
	}
	return fmt.Sprintf("%s %q", s.Kind, s.Name)
}

func (j job) run(ctx context.Context) (Tournament, error) {
	if j.check {
		c, err := j.existing(ctx)
		if err != nil {
			return Tournament{}, fmt.Errorf("checking whether it was already created: %w", err)
		}
		if c.ID != "" {
			return j.result(c), nil
		}
	}
	sc := j.sc
	cond := lichess.Conditions{MinRating: sc.MinRating, MaxRating: sc.MaxRating, MinRatedGames: sc.MinRatedGames}
	var c lichess.Created
	var err error
	if sc.Kind == Swiss {
		c, err = j.client.CreateSwiss(ctx, lichess.NewSwiss{
			Team: sc.Team, Name: sc.Name, Description: sc.Description, Limit: sc.Limit, Increment: sc.Increment,
			Rounds: sc.Rounds, RoundInterval: sc.RoundInterval, Start: j.start, Variant: sc.Variant, Rated: sc.Rated, Conditions: cond,
		})
	} else {
		c, err = j.client.CreateArena(ctx, lichess.NewArena{
			Team: sc.Team, Name: sc.Name, Description: sc.Description, Limit: sc.Limit, Increment: sc.Increment,
			Minutes: sc.Minutes, Start: j.start, Variant: sc.Variant, Rated: sc.Rated, Berserk: sc.Berserk,
			BotsAllowed: sc.BotsAllowed, Conditions: cond,
		})
	}
	if err != nil {
		return Tournament{}, err
	}
	return j.result(c), nil
}

func (j job) result(c lichess.Created) Tournament {
	path := "tournament/"
	if j.sc.Kind == Swiss {
		path = "swiss/"
	}
	return Tournament{Start: j.start, ID: c.ID, Name: c.Name, URL: j.base + path + c.ID}
}

// existing looks for the job's tournament on lichess: same start, clock and
// name (arenas get " Arena" added to theirs).
func (j job) existing(ctx context.Context) (lichess.Created, error) {
	same := func(start time.Time, limit, inc int, name string) bool {
		return start.Sub(j.start).Abs() < time.Minute && limit == j.sc.Limit && inc == j.sc.Increment &&
			strings.HasPrefix(strings.ToLower(name), strings.ToLower(j.sc.Name))
	}
	if j.sc.Kind == Swiss {
		list, err := j.client.TeamSwisses(ctx, j.sc.Team, 50)
		for _, t := range list {
			if same(t.StartsAt, t.Clock.Limit, t.Clock.Increment, t.Name) {
				return lichess.Created{ID: t.ID, Name: t.Name}, nil
			}
		}
		return lichess.Created{}, err
	}
	u, err := j.client.Account(ctx)
	if err != nil {
		return lichess.Created{}, err
	}
	list, err := j.client.CreatedArenas(ctx, u.Username, 50)
	for _, t := range list {
		if same(t.Starts(), t.Clock.Limit, t.Clock.Increment, t.FullName) {
			return lichess.Created{ID: t.ID, Name: t.FullName}, nil
		}
	}
	return lichess.Created{}, err
}
