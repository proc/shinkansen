package lichess

import (
	"context"
	"strings"
	"sync"
	"time"
)

// Lichess lets an address send a burst of API requests and after that takes
// one every 300 ms, holding any that come sooner. All bots in the process
// share that allowance (seen in game ZiSxS6gS: two bots' moves were taken in
// turn on one 300 ms grid), and a held move runs its own bot's clock down.
//
// The gate is a queue in front of it, shared by every client of one server.
// While lichess is not holding anything, moves pass straight through. Once
// it holds two requests in a row, requests go out one at a time, just off its
// grid, the one that can least afford to wait first, until the allowance has
// had time to refill. Requests marked Background also wait while a fast game
// is being played and the allowance may be low.
const (
	// gateGrid is how often lichess takes a request once the burst is spent.
	gateGrid = 300 * time.Millisecond
	// gateSpacing keeps requests just off the grid: on it, any stray request
	// pushes the next to a later slot (600 ms or more).
	gateSpacing = 310 * time.Millisecond
	// gateHold is how much longer than the plain round trip a request must
	// take to count as held. The round trip alone is about 25 ms from Europe
	// but 155 ms from the US west coast.
	gateHold = 120 * time.Millisecond
	// gateRefill is the idle time, beyond the grid, after which the allowance
	// counts as full again and the queue ends.
	gateRefill = 3 * time.Second
	// gateSpare is what must be left of it for a background request to go
	// out during a fast game, and gateMaxWait the longest one waits for that.
	gateSpare   = 1500 * time.Millisecond
	gateMaxWait = 10 * time.Second
	// gateStuck is when a request still unanswered stops holding up the queue.
	gateStuck = time.Second
	// The plain round trip is the quickest of the last one to two gateBaseAges.
	gateBaseAge = 10 * time.Minute

	// Order in the queue: least clock first, each second of waiting counting
	// as gateAging seconds less so that no one waits forever. Requests that
	// are not moves stand in the queue as if they had these clocks.
	gateAging       = 10
	gateClockMax    = 60 * time.Second
	clockUrgent     = 0
	clockAction     = 30 * time.Second
	clockBackground = 100 * time.Second
)

// Turn describes a move about to be sent.
type Turn struct {
	Clock time.Duration // what is left on our clock
	// Spacing is the time between requests while lichess holds them; 0 sends
	// the move without queueing.
	Spacing time.Duration
	// Early marks a game's first moves, which are slow on lichess's end too:
	// they count as held only if they also came back on its 300 ms grid.
	Early bool
}

type gateWaiter struct {
	at         time.Time
	clock      time.Duration
	spacing    time.Duration // 0: does not queue
	background bool
	ready      chan struct{} // closed once it may go
	ticket     *Ticket
}

// Ticket is one request's permission to go out. It must be given back with
// done, which sending the request does.
type Ticket struct {
	g       *gate
	granted time.Time
	sampled bool // its round trip tells whether lichess holds requests
	early   bool
	used    bool
	// cacheable: a cache near us may answer instead of lichess, so its round
	// trip says nothing about how far away lichess is.
	cacheable bool
	Waited    time.Duration
	Resent    int // extra copies MakeMove sent because no answer came
}

type gate struct {
	mu        sync.Mutex
	waiting   []*gateWaiter
	inflight  map[*Ticket]bool
	timer     *time.Timer
	last      time.Time // when the latest request came back
	throttled bool
	held      int // held requests in a row
	fast      int // fast games being played
	// credit is the time saved up toward gateRefill, as of creditAt.
	credit   time.Duration
	creditAt time.Time
	// Quickest round trips in this and the previous gateBaseAge.
	base, basePrev time.Duration
	baseAt         time.Time
}

func newGate() *gate {
	return &gate{inflight: map[*Ticket]bool{}, credit: gateRefill, creditAt: time.Now()}
}

var gates = struct {
	sync.Mutex
	m map[string]*gate
}{m: map[string]*gate{}}

// gateFor is the gate shared by all clients of a server.
func gateFor(base string) *gate {
	gates.Lock()
	defer gates.Unlock()
	g := gates.m[base]
	if g == nil {
		g = newGate()
		gates.m[base] = g
	}
	return g
}

// wait queues w until it may go out.
func (g *gate) wait(ctx context.Context, w *gateWaiter) (*Ticket, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.ready = make(chan struct{})
	g.mu.Lock()
	w.at = time.Now()
	g.waiting = append(g.waiting, w)
	g.pump()
	g.mu.Unlock()
	select {
	case <-w.ready:
		return w.ticket, nil
	case <-ctx.Done():
	}
	g.mu.Lock()
	for i, o := range g.waiting {
		if o == w {
			g.waiting = append(g.waiting[:i], g.waiting[i+1:]...)
			break
		}
	}
	g.mu.Unlock()
	w.ticket.done(false) // granted in the same moment, but not sent
	return nil, ctx.Err()
}

// pump lets out every request that may go now, and comes back when the next
// one may. Must hold g.mu.
func (g *gate) pump() {
	for {
		now := time.Now()
		g.refresh(now)
		best := -1
		var next time.Time
		for i, w := range g.waiting {
			if t := g.readyAt(w, now); t.After(now) {
				if next.IsZero() || t.Before(next) {
					next = t
				}
			} else if best < 0 || w.key(now) < g.waiting[best].key(now) {
				best = i
			}
		}
		if best < 0 {
			if g.timer != nil {
				g.timer.Stop()
				g.timer = nil
			}
			if !next.IsZero() {
				g.timer = time.AfterFunc(time.Until(next), func() {
					g.mu.Lock()
					g.pump()
					g.mu.Unlock()
				})
			}
			return
		}
		w := g.waiting[best]
		g.waiting = append(g.waiting[:best], g.waiting[best+1:]...)
		g.credit, g.creditAt = max(0, g.saved(now)-gateGrid), now
		w.ticket.g, w.ticket.granted, w.ticket.Waited = g, now, now.Sub(w.at)
		g.inflight[w.ticket] = true
		close(w.ready)
	}
}

// refresh ends the queue once the allowance has had time to refill.
func (g *gate) refresh(now time.Time) {
	if g.throttled && g.saved(now) >= gateRefill {
		g.throttled, g.held = false, 0
	}
}

// saved is the credit now.
func (g *gate) saved(now time.Time) time.Duration {
	return min(gateRefill, g.credit+now.Sub(g.creditAt))
}

// key orders the queue, lowest first.
func (w *gateWaiter) key(now time.Time) time.Duration {
	return w.clock - gateAging*now.Sub(w.at)
}

// readyAt is when w may go out, as far as is known now.
func (g *gate) readyAt(w *gateWaiter, now time.Time) time.Time {
	t := now
	if w.spacing <= 0 {
		return t
	}
	later := func(o time.Time) {
		if o.After(t) {
			t = o
		}
	}
	if g.throttled {
		// A request reaches lichess half a round trip after it is sent, and
		// the last one did half a round trip before it came back.
		later(g.last.Add(w.spacing - g.roundTrip()))
		for o := range g.inflight {
			if now.Sub(o.granted) < gateStuck {
				later(o.granted.Add(gateStuck))
			}
		}
	}
	if w.background && g.fast > 0 {
		spare := now.Add(gateSpare - g.saved(now))
		if limit := w.at.Add(gateMaxWait); spare.After(limit) {
			spare = limit
		}
		later(spare)
	}
	return t
}

// roundTrip is the quickest recent request (0: none yet).
func (g *gate) roundTrip() time.Duration {
	if g.basePrev > 0 && (g.base == 0 || g.basePrev < g.base) {
		return g.basePrev
	}
	return g.base
}

func (g *gate) noteRoundTrip(d time.Duration, now time.Time) {
	if now.Sub(g.baseAt) >= gateBaseAge {
		g.basePrev, g.base, g.baseAt = g.base, 0, now
	}
	if g.base == 0 || d < g.base {
		g.base = d
	}
}

// done gives the ticket back once lichess has answered (ok), or the request
// failed or was never sent. Only the first call counts.
func (t *Ticket) done(ok bool) {
	if t == nil || t.g == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.inflight[t] {
		return
	}
	delete(g.inflight, t)
	now := time.Now()
	gap := now.Sub(g.last)
	g.last = now
	// Every request lichess itself answered says how quick a round trip can
	// be, not only moves: when the first moves after a start are all held (the start's own
	// requests can spend the allowance), moves alone would make the held time
	// the baseline, and then nothing counts as held and nothing is spaced.
	// GETs do not count, plain or streamed, but for the event and game
	// streams: Cloudflare answers some (api/bot/online) from its cache in 8 ms
	// where lichess takes 155, and with that as the baseline every move counts
	// as held and waits far longer than it must (games d1RFdNHH, N3qBAF8i and
	// 2q3yJnQC, all lost on time).
	if ok && !t.cacheable {
		g.noteRoundTrip(now.Sub(t.granted), now)
	}
	if ok && t.sampled {
		took := now.Sub(t.granted)
		slow := took-g.roundTrip() >= gateHold
		onGrid := gap > gateGrid-30*time.Millisecond && gap < gateGrid+30*time.Millisecond
		switch {
		case !slow:
			g.held = 0
		case !t.early || onGrid:
			g.held++
		}
		if g.held >= 2 && !g.throttled {
			g.throttled = true
			g.credit, g.creditAt = 0, now
		}
	}
	g.pump()
}

// Done gives back a ticket whose request was not sent. It does nothing for
// one that was. The request it stood for never reached lichess, so it is not
// counted: the allowance it was charged comes back, and the next request is
// not spaced after it.
func (t *Ticket) Done() {
	if t == nil || t.g == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.inflight[t] {
		return
	}
	delete(g.inflight, t)
	now := time.Now()
	g.credit, g.creditAt = min(gateRefill, g.saved(now)+gateGrid), now
	g.pump()
}

type ctxKey int

const (
	ctxTicket ctxKey = iota
	ctxBackground
)

// Background marks requests that can wait: they give way to moves, and
// during a fast game until lichess's allowance has room to spare.
func Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxBackground, true)
}

// With makes the next request sent with the context use the ticket.
func (t *Ticket) With(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxTicket, t)
}

// MoveTurn waits until a move may be sent, behind any that are more urgent.
// Send it with MakeMove and the ticket's context.
func (c *Client) MoveTurn(ctx context.Context, m Turn) (*Ticket, error) {
	return c.gate.wait(ctx, &gateWaiter{
		clock: min(m.Clock, gateClockMax), spacing: m.Spacing,
		ticket: &Ticket{sampled: true, early: m.Early},
	})
}

// turn is the ticket for a request to path: the one its context brings, or
// a new one. Paths outside /api have no part in the allowance (nil ticket).
func (c *Client) turn(ctx context.Context, path string) (*Ticket, error) {
	if t, ok := ctx.Value(ctxTicket).(*Ticket); ok && t != nil && !t.used {
		t.used = true
		return t, nil
	}
	path = strings.TrimPrefix(path, "/")
	if !strings.HasPrefix(path, "api/") {
		return nil, nil
	}
	w := &gateWaiter{clock: clockAction, spacing: gateSpacing, ticket: &Ticket{}}
	if ctx.Value(ctxBackground) != nil {
		w.clock, w.background = clockBackground, true
	} else if strings.HasPrefix(path, "api/bot/game/") {
		w.clock = clockUrgent // a game's stream, or resign, draw, abort...
	}
	if strings.HasSuffix(path, "/chat") {
		w.ticket.sampled, w.ticket.early = true, true
	}
	return c.gate.wait(ctx, w)
}

// Throttled reports whether lichess is holding this server's requests.
func (c *Client) Throttled() bool {
	c.gate.mu.Lock()
	defer c.gate.mu.Unlock()
	c.gate.refresh(time.Now())
	return c.gate.throttled
}

// FastGame tells the queue a fast game is being played, until the function
// it returns is called.
func (c *Client) FastGame() (end func()) {
	g := c.gate
	g.mu.Lock()
	g.fast++
	g.mu.Unlock()
	return sync.OnceFunc(func() {
		g.mu.Lock()
		g.fast--
		g.pump()
		g.mu.Unlock()
	})
}
