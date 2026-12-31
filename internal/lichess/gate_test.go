package lichess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLimit is a server that takes a burst of requests and then one every
// 300 ms, holding the rest, whichever client they come from.
type fakeLimit struct {
	mu    sync.Mutex
	burst int
	next  time.Time // when the allowance is full again
	took  []string  // request paths in the order they were let in
}

func (f *fakeLimit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	time.Sleep(10 * time.Millisecond)
	f.mu.Lock()
	now := time.Now()
	if f.next.Before(now) {
		f.next = now
	}
	f.next = f.next.Add(gateGrid)
	hold := f.next.Sub(now) - time.Duration(f.burst)*gateGrid
	f.took = append(f.took, r.URL.Path)
	f.mu.Unlock()
	time.Sleep(max(hold, 0) + 10*time.Millisecond)
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func fakeLichess(t *testing.T, burst int) (*fakeLimit, func() *Client) {
	f := &fakeLimit{burst: burst}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, func() *Client { return New(srv.URL, "tok") }
}

func sendMove(t *testing.T, c *Client, game string, clock time.Duration) (waited, sent time.Duration) {
	t.Helper()
	turn, err := c.MoveTurn(context.Background(), Turn{Clock: clock, Spacing: gateSpacing})
	if err != nil {
		t.Error(err)
		return
	}
	start := time.Now()
	if err := c.MakeMove(turn.With(context.Background()), game, "e2e4", false); err != nil {
		t.Error(err)
	}
	return turn.Waited, time.Since(start)
}

// throttle uses up the allowance until the queue starts.
func throttle(t *testing.T, c *Client) {
	t.Helper()
	for i := 0; i < 12 && !c.Throttled(); i++ {
		sendMove(t, c, "warm", time.Minute)
	}
	if !c.Throttled() {
		t.Fatal("held moves did not start the queue")
	}
}

// Moves are not delayed while lichess takes them, however fast they come.
func TestGateOpen(t *testing.T) {
	t.Parallel()
	_, client := fakeLichess(t, 100)
	c := client()
	for i := 0; i < 20; i++ {
		if w, _ := sendMove(t, c, "g", time.Second); w > 5*time.Millisecond {
			t.Fatalf("move %d waited %v with nothing held", i, w)
		}
	}
	if c.Throttled() {
		t.Fatal("queueing with nothing held")
	}
}

// Once lichess holds one bot's moves, every bot's are queued just off its
// grid, so that it no longer holds any, and the queue ends after a rest.
func TestGateSharedAcrossClients(t *testing.T) {
	t.Parallel()
	_, client := fakeLichess(t, 3)
	a, b := client(), client()
	throttle(t, a)
	if !b.Throttled() {
		t.Fatal("the other bot does not know")
	}
	for i := 0; i < 4; i++ {
		w, sent := sendMove(t, []*Client{a, b}[i%2], "g", time.Minute)
		if w < 200*time.Millisecond || w > 400*time.Millisecond || sent > 100*time.Millisecond {
			t.Errorf("move %d waited %v and took %v, want about 290ms and 20ms", i, w, sent)
		}
	}
	time.Sleep(gateRefill + 100*time.Millisecond)
	if a.Throttled() {
		t.Fatal("still queueing after the allowance refilled")
	}
}

// The bot with the least time goes first, moves go before chat, and a move
// that does not queue goes at once.
func TestGateOrder(t *testing.T) {
	t.Parallel()
	f, client := fakeLichess(t, 3)
	c := client()
	throttle(t, c)
	f.mu.Lock()
	f.took = nil
	f.mu.Unlock()
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
		time.Sleep(5 * time.Millisecond)
	}
	run(func() { _ = c.Chat(context.Background(), "chat", "player", "hi") })
	run(func() { sendMove(t, c, "slow", 50*time.Second) })
	run(func() { sendMove(t, c, "hurry", 2*time.Second) })
	run(func() {
		turn, err := c.MoveTurn(context.Background(), Turn{Clock: time.Minute})
		if err != nil || turn.Waited > 5*time.Millisecond {
			t.Errorf("a move with no spacing waited: %+v, %v", turn, err)
		}
		turn.Done()
	})
	wg.Wait()
	var got []string
	for _, p := range f.took {
		got = append(got, strings.Split(p, "/")[4])
	}
	if s := strings.Join(got, " "); s != "hurry slow chat" {
		t.Errorf("sent in the order %q", s)
	}
}

// Waiting counts: a bot with plenty of time still gets turns.
func TestGateKeyAges(t *testing.T) {
	now := time.Now()
	rich := &gateWaiter{at: now.Add(-6 * time.Second), clock: gateClockMax}
	poor := &gateWaiter{at: now.Add(-100 * time.Millisecond), clock: 2 * time.Second}
	if rich.key(now) >= poor.key(now) {
		t.Error("passed over for 6 s and still behind")
	}
	rich.at = now.Add(-time.Second)
	if rich.key(now) <= poor.key(now) {
		t.Error("a minute on the clock goes before 2 s")
	}
}

// During a fast game chat waits until there is allowance to spare, or for
// gateMaxWait; without one it goes at once.
func TestGateBackgroundWaits(t *testing.T) {
	now := time.Now()
	g := newGate()
	g.credit, g.creditAt = 0, now
	w := &gateWaiter{at: now, clock: clockBackground, spacing: gateSpacing, background: true}
	if !g.readyAt(w, now).Equal(now) {
		t.Error("chat waits with no fast game on")
	}
	g.fast = 1
	if d := g.readyAt(w, now).Sub(now); d != gateSpare {
		t.Errorf("chat waits %v, want %v", d, gateSpare)
	}
	w.at = now.Add(-gateMaxWait)
	if !g.readyAt(w, now).Equal(now) {
		t.Error("chat waits past the limit")
	}
}

// A request given up while waiting leaves the queue; one that never comes
// back does not block it for good.
func TestGateCancelAndStuck(t *testing.T) {
	t.Parallel()
	g := newGate()
	g.throttled, g.credit, g.creditAt, g.last = true, 0, time.Now(), time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := g.wait(ctx, &gateWaiter{spacing: time.Second, ticket: &Ticket{}}); err == nil {
		t.Fatal("no error from a cancelled wait")
	}
	if len(g.waiting) != 0 || len(g.inflight) != 0 {
		t.Fatal("a cancelled request is still queued")
	}
	if _, err := g.wait(context.Background(), &gateWaiter{spacing: gateSpacing, ticket: &Ticket{}}); err != nil {
		t.Fatal(err)
	}
	start := time.Now() // the first never comes back
	if _, err := g.wait(context.Background(), &gateWaiter{spacing: gateSpacing, ticket: &Ticket{}}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 800*time.Millisecond || d > 1300*time.Millisecond {
		t.Fatalf("a stuck request held the queue for %v, want 1s", d)
	}
}

// From a server far from lichess every request takes long: that is no hold.
// Early moves, slow on lichess's end, count only on its 300 ms grid.
func TestGateHeldDetection(t *testing.T) {
	g := newGate()
	send := func(took time.Duration, gap time.Duration, early bool) {
		now := time.Now()
		tk := &Ticket{g: g, granted: now.Add(-took), sampled: true, early: early}
		g.inflight[tk] = true
		g.last = now.Add(-gap)
		tk.done(true)
	}
	for _, ms := range []int{158, 179, 159, 158, 160, 156, 246, 158, 163, 209, 167, 158} {
		send(time.Duration(ms)*time.Millisecond, time.Second, false)
	}
	send(400*time.Millisecond, 500*time.Millisecond, true)
	send(400*time.Millisecond, 500*time.Millisecond, true)
	if g.throttled {
		t.Fatal("queueing with nothing held")
	}
	send(300*time.Millisecond, 300*time.Millisecond, true)
	send(300*time.Millisecond, 300*time.Millisecond, true)
	if !g.throttled {
		t.Fatal("not queueing after two held moves")
	}
}

// An answer from a cache near us must not become the round trip to lichess:
// every move would then count as held, and wait far too long in the queue.
func TestGateCachedAnswers(t *testing.T) {
	const far = 155 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			time.Sleep(far)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "tok")
	if err := c.do(context.Background(), http.MethodGet, "api/account", nil, nil); err != nil {
		t.Fatal(err)
	}
	// The list of online bots, the way the bots fetch it: as a stream.
	if _, err := c.OnlineBots(context.Background(), 200); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		sendMove(t, c, "game", time.Minute)
	}
	if c.Throttled() {
		t.Error("queueing with nothing held")
	}
	if rt := c.gate.roundTrip(); rt < far {
		t.Errorf("round trip %v, want at least %v", rt, far)
	}
}
