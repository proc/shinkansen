package bot

import "context"

// SetPaused stops the bot from taking new games, or lets it take them again
// (reason ""). A paused bot stays connected and plays every game it has, and
// any lichess starts for it (an arena pairing already made, a challenge sent
// by hand); it declines incoming challenges ("later"), sends none, joins no
// arena and leaves those it joined, so lichess stops pairing it. Unpaused,
// it picks all of that up again on its next tick.
func (b *Bot) SetPaused(reason string) {
	b.mu.Lock()
	running := b.status == StatusRunning || b.status == StatusStarting
	was := b.paused
	if !running || was == reason {
		b.mu.Unlock()
		return
	}
	b.paused = reason
	tr, client := b.tourneys, b.client
	b.mu.Unlock()
	if reason == "" {
		b.logf("info", "Resumed: taking new games again")
		b.publishState()
		return
	}
	if was != "" { // only the reason changed
		b.publishState()
		return
	}
	b.logf("info", "Paused (%s): playing the games in progress, taking no new ones", reason)
	b.publishState()
	b.declineQueue("later")
	b.withdrawMatchmaking()
	if tr != nil {
		tr.withdrawAll(client)
	}
}

// withdrawMatchmaking cancels the matchmaking challenges still waiting for
// an answer. Challenges sent by hand, and any already accepted, are left.
func (b *Bot) withdrawMatchmaking() {
	b.mu.Lock()
	client := b.client
	var ids []string
	for id, o := range b.outgoing {
		if _, started := b.games[id]; started || o.manual {
			continue
		}
		ids = append(ids, id)
		delete(b.outgoing, id)
	}
	b.mu.Unlock()
	if client == nil {
		return
	}
	for _, id := range ids {
		_ = client.CancelChallenge(context.Background(), id)
		b.mm.withdrawn(id)
	}
	if len(ids) > 0 {
		b.publishState()
	}
}
