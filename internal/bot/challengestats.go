package bot

import "time"

// ChallengeStats counts the challenges a bot has sent and how they ended.
// Kept across restarts (bots/<id>.challenges.json). Sent less Accepted and
// Declined is the ones withdrawn, timed out or still waiting.
type ChallengeStats struct {
	Sent        int `json:"sent"`
	Matchmaking int `json:"matchmaking"` // of Sent, by matchmaking
	Accepted    int `json:"accepted"`
	Declined    int `json:"declined"`
}

// ChallengeStatsStore keeps ChallengeStats; the store implements it.
type ChallengeStatsStore interface {
	SaveChallengeStats(id string, s ChallengeStats) error
	LoadChallengeStats(id string) (ChallengeStats, error)
}

// LoadChallengeStats seeds the counts from what was saved.
func (b *Bot) LoadChallengeStats(s ChallengeStats) {
	b.mu.Lock()
	b.chStats = s
	b.mu.Unlock()
}

type sentChallenge struct {
	at       time.Time
	manual   bool
	answered bool
}

// countSent notes a challenge we sent, once per challenge however many
// times it is seen: the reply to the request and the event stream's echo
// race, and the echo can't tell matchmaking's challenges from others, so a
// later !manual call reclassifies one first seen as manual. Must hold b.mu.
func (b *Bot) countSent(id string, manual bool) {
	if b.chSeen == nil {
		b.chSeen = map[string]sentChallenge{}
	}
	if s, ok := b.chSeen[id]; ok {
		if s.manual && !manual {
			s.manual = false
			b.chSeen[id] = s
			b.chStats.Matchmaking++
			b.chDirty = true
		}
		return
	}
	b.chSeen[id] = sentChallenge{at: time.Now(), manual: manual}
	b.chStats.Sent++
	if !manual {
		b.chStats.Matchmaking++
	}
	b.chDirty = true
}

// countOutcome notes that a challenge we sent was accepted or declined.
// Challenges not counted as sent (someone else's) are ignored. Must hold
// b.mu.
func (b *Bot) countOutcome(id string, accepted bool) {
	s, ok := b.chSeen[id]
	if !ok || s.answered {
		return
	}
	s.answered = true // an outcome is counted once
	b.chSeen[id] = s
	if accepted {
		b.chStats.Accepted++
	} else {
		b.chStats.Declined++
	}
	b.chDirty = true
}

// flushChallengeStats saves the counts if they changed, and forgets sent
// challenges too old to still get an answer.
func (b *Bot) flushChallengeStats() {
	b.mu.Lock()
	for id, s := range b.chSeen {
		if time.Since(s.at) > 24*time.Hour {
			delete(b.chSeen, id)
		}
	}
	dirty, s := b.chDirty, b.chStats
	b.chDirty = false
	b.mu.Unlock()
	if !dirty {
		return
	}
	if cs, ok := b.lossSaver.(ChallengeStatsStore); ok {
		if err := cs.SaveChallengeStats(b.id, s); err != nil {
			b.logf("warn", "saving challenge counts: %v", err)
		}
	}
}
