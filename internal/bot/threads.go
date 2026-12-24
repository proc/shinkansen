package bot

import (
	"runtime"
	"sync"

	"shinkansen/internal/engine"
)

// threadPool shares the machine's cores between the engines of all games
// being played, across every bot (Settings.ShareThreads). One game gets every
// thread; two get half each; and so on, never less than one. The split is
// redone whenever a game's engine starts or quits, and each engine is told
// its new thread count, which it takes up as soon as its search allows (see
// engine.ThreadSetter).
//
// An engine whose thread count cannot be set (XBoard, homemade, a UCI engine
// with no Threads option) is counted as using one thread; the others share
// the rest.
//
// In solo mode (setSolo) one bot gets the machine once it plays: while it
// has a game, every other bot's engines drop to one thread each and the solo
// bot's engines share the rest, whatever the settings say. Until then
// (it needs no threads to send challenges) nothing changes.
//
// A nil threadPool does nothing.
type threadPool struct {
	mu      sync.Mutex
	share   bool
	total   int    // threads to share; 0: one per CPU core
	solo    string // bot given every thread; "": none
	members []*threadMember
}

type threadMember struct {
	bot   string
	eng   engine.Engine
	set   engine.ThreadSetter // nil: thread count cannot be set
	given int                 // threads last given; 0: the engine's configured count
}

// join adds a game's engine, just started, to the pool.
func (p *threadPool) join(eng engine.Engine) { p.joinBot("", eng) }

// joinBot adds an engine playing for the given bot.
func (p *threadPool) joinBot(bot string, eng engine.Engine) {
	if p == nil {
		return
	}
	m := &threadMember{bot: bot, eng: eng}
	// SetThreads(0) changes nothing on a new engine; it only says whether
	// the engine has a thread count to set.
	if ts, ok := eng.(engine.ThreadSetter); ok && ts.SetThreads(0) {
		m.set = ts
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.members = append(p.members, m)
	p.rebalanceLocked()
}

// leave removes an engine that is about to quit.
func (p *threadPool) leave(eng engine.Engine) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, m := range p.members {
		if m.eng == eng {
			p.members = append(p.members[:i], p.members[i+1:]...)
			p.rebalanceLocked()
			return
		}
	}
}

// configure turns sharing on or off and sets the threads to share.
func (p *threadPool) configure(share bool, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.share, p.total = share, total
	p.rebalanceLocked()
}

// setSolo gives one bot every thread; "" ends solo mode.
func (p *threadPool) setSolo(bot string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.solo = bot
	p.rebalanceLocked()
}

func (p *threadPool) rebalanceLocked() {
	var settable, soloEngines []*threadMember
	soloPlays := false // the solo bot has a game, whatever its engine
	for _, m := range p.members {
		solo := p.solo != "" && m.bot == p.solo
		soloPlays = soloPlays || solo
		if m.set != nil {
			settable = append(settable, m)
			if solo {
				soloEngines = append(soloEngines, m)
			}
		}
	}
	total := p.total
	if total <= 0 {
		total = runtime.NumCPU()
	}
	give := map[*threadMember]int{}
	switch {
	case soloPlays:
		// Everyone else gets one thread; the solo bot shares the rest. That
		// holds too when the solo bot's engine has no thread count to set:
		// the others still get out of its way.
		if len(soloEngines) > 0 {
			shares := splitThreads(total-(len(p.members)-len(soloEngines)), len(soloEngines))
			for i, m := range soloEngines {
				give[m] = shares[i]
			}
		}
		for _, m := range settable {
			if _, ok := give[m]; !ok {
				give[m] = 1
			}
		}
	case p.share:
		shares := splitThreads(total-(len(p.members)-len(settable)), len(settable))
		for i, m := range settable {
			give[m] = shares[i]
		}
	}
	for _, m := range settable {
		n := give[m] // 0 (sharing off): back to the engine's configured count
		if m.given != n {
			m.given = n
			m.set.SetThreads(n)
		}
	}
}

// splitThreads divides total threads between n engines as evenly as it can:
// each gets at least one, and any remainder goes to the first ones (the
// games that started earliest).
func splitThreads(total, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = max(total/n, 1)
		if total/n >= 1 && i < total%n {
			out[i]++
		}
	}
	return out
}
