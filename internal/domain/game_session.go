package domain

import (
	"slices"
	"sort"
	"time"
)

type GameStatus string

const (
	GameActive GameStatus = "active"
	GamePaused GameStatus = "paused"
	GameOver   GameStatus = "over"
)

type GameEndReason string

const (
	EndTimeUp    GameEndReason = "time_up"
	EndLivesOut  GameEndReason = "lives_out"
	EndQuit      GameEndReason = "quit"
	EndAbandoned GameEndReason = "abandoned"
)

// EventKind tells the client which animation to play. Score, lives and streak come only from the server.
type EventKind string

const (
	EventHit       EventKind = "hit"
	EventBonus     EventKind = "bonus"
	EventMilestone EventKind = "milestone" // "Ice cold ×N": text only, no points
	EventWrong     EventKind = "wrong"
	EventNoCount   EventKind = "no_count" // a right bubble on the wrong side of the moving line
	EventMiss      EventKind = "miss"
	EventLifeLost  EventKind = "life_lost"
)

type GameEvent struct {
	Kind     EventKind
	BubbleID string
	AtMs     int
	Points   int
	Streak   int
	Card     int
}

// Tap is a claimed tap: which bubble, at what game time (ms since the run started, as the client saw it).
type Tap struct {
	BubbleID string
	AtMs     int
}

// TapRejection explains why a tap was ignored. Rejections never cost the player anything, but are counted.
type TapRejection string

const (
	RejectUnknownBubble TapRejection = "unknown_bubble"
	RejectNotRevealed   TapRejection = "not_revealed"
	RejectDuplicate     TapRejection = "duplicate"
	RejectStale         TapRejection = "stale"
	RejectFuture        TapRejection = "future"
	RejectOutOfWindow   TapRejection = "out_of_window"
	RejectTooFast       TapRejection = "too_fast"
	RejectFrozen        TapRejection = "frozen" // the board is frozen while a card shows
	RejectRate          TapRejection = "rate"
)

// GameSession is the authoritative state of one run. Every rule of the game is applied here, on the server.
type GameSession struct {
	ID     string
	UserID string
	Seed   []byte
	Day    string // IST day the run started
	// Guest marks a run played on a guest pass (no login): it earns no points and never reaches a leaderboard.
	Guest bool
	// MusicSequence is the soundtrack the run played (rules DS-4); empty for runs from before music sequences.
	MusicSequence string
	Status        GameStatus
	EndReason     GameEndReason

	StartedAt   time.Time
	PausedAt    *time.Time
	PausedTotal time.Duration
	Pauses      int
	LastSeq     int
	LastSyncAt  time.Time
	EndedAt     *time.Time

	SettledMs  int // events up to here are final
	RevealedMs int // the client has been told about bubbles spawning up to here

	Score, Lives, Streak, BestStreak, ConsecMisses int
	Hits, Wrong, Misses, BonusHits, Rejected       int

	BeatCard, BeatStep int   // right taps so far on the current beat card
	CardHits           []int // right taps per card
	LostOn             []int // the card of each melted ice cube, in order
	PlayedMs           int   // run time when the run ended

	Tapped    []string // bubble IDs already tapped (settled or pending)
	Pending   []Tap    // accepted taps waiting to settle
	Reactions []int    // ms from spawn to correct tap, for the anomaly check

	Flagged       bool
	FlagReason    string
	PointsAwarded int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

const maxReactionsKept = 400

// NewGameSession creates a run whose clock starts after the rule-card countdown (game time is 0 until then).
func NewGameSession(id, userID string, seed []byte, r GameRules, now time.Time) *GameSession {
	return &GameSession{
		ID: id, UserID: userID, Seed: seed, Day: ISTDay(now), Status: GameActive, StartedAt: now.Add(r.StartDelay), LastSyncAt: now,
		Lives: r.Lives, CreatedAt: now, UpdatedAt: now,
	}
}

// ElapsedMs is server game time: wall time since start minus pauses, not clamped to the run length.
func (g *GameSession) ElapsedMs(now time.Time) int {
	end := now
	if g.PausedAt != nil {
		end = *g.PausedAt
	}
	if g.EndedAt != nil && g.EndedAt.Before(end) {
		end = *g.EndedAt
	}
	return max(int(end.Sub(g.StartedAt)-g.PausedTotal)/int(time.Millisecond), 0)
}

// SyncResult is what one sync hands back besides the session itself.
type SyncResult struct {
	Events   []GameEvent
	Rejected []TapRejection
	Visible  []Bubble
}

// Sync accepts a batch of taps, settles everything old enough to be final and reveals the next bubbles.
// seq must be exactly one more than the last sync, so a replayed or reordered request changes nothing.
func (g *GameSession) Sync(s *Schedule, r GameRules, now time.Time, seq int, taps []Tap) (SyncResult, error) {
	if g.Status == GameOver {
		return SyncResult{}, Conflict(CodeGameOver, "this run is over")
	}
	if seq != g.LastSeq+1 {
		return SyncResult{}, Conflict(CodeGameSyncOutOfSeq, "sync out of sequence")
	}
	if len(taps) > r.MaxTapsPerSync {
		return SyncResult{}, Validation(CodeGameTooManyTaps, "too many taps in one sync")
	}
	g.LastSeq = seq
	g.LastSyncAt = now
	var res SyncResult
	if g.Status == GameActive {
		elapsed := g.ElapsedMs(now)
		res.Rejected = g.acceptTaps(s, r, elapsed, taps)
		res.Events = g.settle(s, r, min(elapsed-ms(r.SettleLag), s.Set.DurationMs))
		g.endIfDone(s, r, now, elapsed)
	} else if len(taps) > 0 {
		res.Rejected = slices.Repeat([]TapRejection{RejectStale}, len(taps))
		g.Rejected += len(taps)
	}
	res.Visible = g.Reveal(s, r, now)
	g.UpdatedAt = now
	return res, nil
}

// Reveal returns what is on screen now plus what appears within the lookahead, and remembers the horizon.
func (g *GameSession) Reveal(s *Schedule, r GameRules, now time.Time) []Bubble {
	if g.Status == GameOver {
		return nil
	}
	elapsed := g.ElapsedMs(now)
	horizon := min(elapsed+ms(r.Lookahead), s.Set.DurationMs)
	if g.Status == GamePaused {
		horizon = min(horizon, max(g.RevealedMs, elapsed))
	}
	g.RevealedMs = max(g.RevealedMs, horizon)
	return s.Visible(elapsed, g.RevealedMs)
}

func (g *GameSession) acceptTaps(s *Schedule, r GameRules, elapsed int, taps []Tap) []TapRejection {
	sorted := slices.Clone(taps)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].AtMs < sorted[j].AtMs })
	var rejected []TapRejection
	for _, t := range sorted {
		if why, ok := g.checkTap(s, r, elapsed, t); !ok {
			rejected = append(rejected, why)
			g.Rejected++
			continue
		}
		g.Pending = append(g.Pending, t)
		g.Tapped = append(g.Tapped, t.BubbleID)
	}
	return rejected
}

func (g *GameSession) checkTap(s *Schedule, r GameRules, elapsed int, t Tap) (TapRejection, bool) {
	b, ok := s.Bubble(t.BubbleID)
	switch {
	case !ok:
		return RejectUnknownBubble, false
	case b.SpawnMs > g.RevealedMs:
		return RejectNotRevealed, false
	case slices.Contains(g.Tapped, t.BubbleID):
		return RejectDuplicate, false
	case t.AtMs < g.SettledMs:
		return RejectStale, false
	case t.AtMs > elapsed+ms(r.ClockTolerance) || t.AtMs > s.Set.DurationMs:
		return RejectFuture, false
	case t.AtMs < s.Card(b).PlayMs:
		return RejectFrozen, false
	case t.AtMs > b.EndMs || t.AtMs < b.SpawnMs:
		return RejectOutOfWindow, false
	case t.AtMs < b.SpawnMs+ms(r.MinReaction):
		return RejectTooFast, false
	case g.tapsWithin(t.AtMs-1000, t.AtMs) >= r.MaxTapsPerSecond:
		return RejectRate, false
	}
	return "", true
}

// tapsWithin counts accepted pending taps in (from, to]; settled ones are older than any new tap can be by then.
func (g *GameSession) tapsWithin(from, to int) int {
	n := 0
	for _, p := range g.Pending {
		if p.AtMs > from && p.AtMs <= to {
			n++
		}
	}
	return n
}

type settleItem struct {
	at     int
	tap    *Tap
	bubble Bubble
}

// settle applies, in time order, every pending tap and every missed target up to `to`.
func (g *GameSession) settle(s *Schedule, r GameRules, to int) []GameEvent {
	if to <= g.SettledMs {
		return nil
	}
	var items []settleItem
	var keep []Tap
	for i := range g.Pending {
		p := g.Pending[i]
		if p.AtMs > to {
			keep = append(keep, p)
			continue
		}
		b, _ := s.Bubble(p.BubbleID)
		items = append(items, settleItem{at: p.AtMs, tap: &p, bubble: b})
	}
	for _, b := range s.Bubbles {
		if b.SpawnMs > to {
			break
		}
		end := b.EndMs
		if !b.Escapes || end <= g.SettledMs || end > to || slices.Contains(g.Tapped, b.ID) || s.Card(b).Kind == CardBreather {
			continue
		}
		items = append(items, settleItem{at: end, bubble: b})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].at != items[j].at {
			return items[i].at < items[j].at
		}
		return items[i].tap != nil && items[j].tap == nil
	})

	var events []GameEvent
	for _, it := range items {
		if g.Lives <= 0 {
			break
		}
		g.enterCard(s.Card(it.bubble).Index)
		if it.tap != nil {
			events = append(events, g.applyTap(s, r, it.bubble, it.at)...)
		} else if s.RightWhenLeaving(it.bubble, g.BeatStep) {
			events = append(events, g.applyMiss(r, it.bubble)...)
		}
		if g.Lives <= 0 {
			g.PlayedMs = it.at
		}
	}
	g.Pending = keep
	g.SettledMs = to
	return events
}

// enterCard starts the per-card counters when settling reaches a new card.
func (g *GameSession) enterCard(card int) {
	for len(g.CardHits) <= card {
		g.CardHits = append(g.CardHits, 0)
	}
	if card != g.BeatCard {
		g.BeatCard, g.BeatStep = card, 0
	}
}

func (g *GameSession) applyTap(s *Schedule, r GameRules, b Bubble, at int) []GameEvent {
	card := b.Card
	switch s.Judge(b, at, g.BeatStep, r) {
	case VerdictNoCount:
		// Nothing happens and the bubble stays in play, so it can still be tapped (or missed).
		g.Tapped = slices.DeleteFunc(g.Tapped, func(id string) bool { return id == b.ID })
		return []GameEvent{{Kind: EventNoCount, BubbleID: b.ID, AtMs: at, Card: card}}
	case VerdictWrong:
		g.Wrong++
		g.Streak = 0
		return append([]GameEvent{{Kind: EventWrong, BubbleID: b.ID, AtMs: at, Card: card}}, g.loseLife(b.ID, at, card))
	}
	g.Hits++
	g.CardHits[card]++
	if b.Sticker != StickerLollaCan {
		g.BeatStep++ // a bonus can doesn't move a beat card's pattern on
	}
	g.ConsecMisses = 0
	if len(g.Reactions) < maxReactionsKept {
		g.Reactions = append(g.Reactions, at-b.SpawnMs)
	}
	kind, points := EventHit, r.Scoring.HitPoints(g.Streak)
	if b.Sticker == StickerLollaCan {
		g.BonusHits++
		kind, points = EventBonus, r.Scoring.BonusHit
	}
	g.Score += points
	g.Streak++
	g.BestStreak = max(g.BestStreak, g.Streak)
	events := []GameEvent{{Kind: kind, BubbleID: b.ID, AtMs: at, Points: points, Streak: g.Streak, Card: card}}
	if g.Streak%r.Scoring.StreakEvery == 0 {
		events = append(events, GameEvent{Kind: EventMilestone, BubbleID: b.ID, AtMs: at, Streak: g.Streak, Card: card})
	}
	return events
}

func (g *GameSession) applyMiss(r GameRules, b Bubble) []GameEvent {
	g.Misses++
	g.Streak = 0
	g.ConsecMisses++
	events := []GameEvent{{Kind: EventMiss, BubbleID: b.ID, AtMs: b.EndMs, Streak: g.ConsecMisses, Card: b.Card}}
	if g.ConsecMisses >= r.MissesPerLife {
		g.ConsecMisses = 0
		events = append(events, g.loseLife(b.ID, b.EndMs, b.Card))
	}
	return events
}

func (g *GameSession) loseLife(bubbleID string, at, card int) GameEvent {
	g.Lives--
	g.LostOn = append(g.LostOn, card)
	return GameEvent{Kind: EventLifeLost, BubbleID: bubbleID, AtMs: at, Card: card}
}

func (g *GameSession) endIfDone(s *Schedule, r GameRules, now time.Time, elapsed int) {
	switch {
	case g.Lives <= 0:
		g.end(EndLivesOut, now)
	case g.SettledMs >= s.Set.DurationMs, elapsed >= s.Set.DurationMs+ms(r.SettleLag):
		g.PlayedMs = s.Set.DurationMs
		g.end(EndTimeUp, now)
	}
}

func (g *GameSession) end(reason GameEndReason, now time.Time) {
	if g.Status == GameOver {
		return
	}
	if g.PausedAt != nil {
		g.PausedTotal += now.Sub(*g.PausedAt)
		g.PausedAt = nil
	}
	g.Status = GameOver
	g.EndReason = reason
	g.EndedAt = &now
	g.Pending = nil
	g.UpdatedAt = now
}

// Pause freezes the clock. The number of pauses and their total length are capped so pausing cannot be used to study the board.
func (g *GameSession) Pause(r GameRules, now time.Time) error {
	if g.Status != GameActive {
		return Conflict(CodeGameNotActive, "this run is not in play")
	}
	if g.Pauses >= r.MaxPauses || g.PausedTotal >= r.MaxPauseTotal {
		return Conflict(CodeGamePauseLimit, "no pauses left in this run")
	}
	g.Pauses++
	g.PausedAt = &now
	g.Status = GamePaused
	g.UpdatedAt = now
	return nil
}

// Resume restarts the clock. Pause time beyond the run's allowance counts as play time.
func (g *GameSession) Resume(r GameRules, now time.Time) error {
	if g.Status != GamePaused || g.PausedAt == nil {
		return Conflict(CodeGameNotActive, "this run is not paused")
	}
	paused := now.Sub(*g.PausedAt)
	g.PausedTotal += min(paused, max(r.MaxPauseTotal-g.PausedTotal, 0))
	g.PausedAt = nil
	g.Status = GameActive
	g.LastSyncAt = now
	g.UpdatedAt = now
	return nil
}

// Finish ends the run on the player's request (or when the time is already up), settling every accepted tap.
func (g *GameSession) Finish(s *Schedule, r GameRules, now time.Time) []GameEvent {
	if g.Status == GameOver {
		return nil
	}
	elapsed := min(g.ElapsedMs(now), s.Set.DurationMs)
	events := g.settle(s, r, elapsed)
	reason := EndQuit
	switch {
	case g.Lives <= 0:
		reason = EndLivesOut
	case elapsed >= s.Set.DurationMs:
		reason = EndTimeUp
	}
	if reason != EndLivesOut {
		g.PlayedMs = elapsed
	}
	g.end(reason, now)
	g.flagIfSuspicious(r)
	return events
}

// ExpireIfIdle ends a run whose client stopped syncing, keeping only what had already settled.
func (g *GameSession) ExpireIfIdle(s *Schedule, r GameRules, now time.Time) bool {
	if g.Status == GameOver {
		return false
	}
	limit := r.IdleTimeout
	if g.Status == GamePaused {
		limit += r.MaxPauseTotal
	}
	if now.Sub(g.LastSyncAt) <= limit && g.ElapsedMs(now) <= s.Set.DurationMs+ms(r.IdleTimeout) {
		return false
	}
	if g.Lives > 0 {
		g.PlayedMs = g.SettledMs
	}
	g.end(EndAbandoned, now)
	g.flagIfSuspicious(r)
	return true
}

// Settle finalises a run that ended in Sync (lives out or time up), applying the anomaly check once.
func (g *GameSession) Settle(r GameRules) { g.flagIfSuspicious(r) }

// flagIfSuspicious keeps machine-like runs off the leaderboard until reviewed.
func (g *GameSession) flagIfSuspicious(r GameRules) {
	if g.Flagged {
		return
	}
	switch {
	case len(g.Reactions) >= 15 && median(g.Reactions) < ms(r.Scoring.SuspiciousMedian):
		g.Flagged, g.FlagReason = true, "reaction_time"
	case g.Rejected > 40:
		g.Flagged, g.FlagReason = true, "rejected_taps"
	case g.EndReason == EndTimeUp && g.Wrong == 0 && g.Misses == 0 && g.Hits > 0:
		// A whole set at 3.2x with two modifiers and not one slip (risks brief PC-4).
		g.Flagged, g.FlagReason = true, "perfect_run"
	}
}

func median(v []int) int {
	c := slices.Clone(v)
	slices.Sort(c)
	return c[len(c)/2]
}

// StartsInMs is the countdown left before the clock runs.
func (g *GameSession) StartsInMs(now time.Time) int {
	if g.Status != GameActive || !now.Before(g.StartedAt) {
		return 0
	}
	return int(g.StartedAt.Sub(now) / time.Millisecond)
}

// RemainingMs is play time left on the server clock.
func (g *GameSession) RemainingMs(s *Schedule, now time.Time) int {
	if g.Status == GameOver {
		return 0
	}
	return max(s.Set.DurationMs-g.ElapsedMs(now), 0)
}

// CardsReached is how many cards of the set the run got to.
func (g *GameSession) CardsReached(s *Schedule) int {
	if g.EndReason == EndTimeUp {
		return len(s.Set.Cards)
	}
	return s.Set.CardAt(g.PlayedMs).Index + 1
}

// EarnsPoints reports whether a finished run adds My wins points (a logged-in run, long enough to be a real attempt).
func (g *GameSession) EarnsPoints(r GameRules) bool {
	return !g.Guest && g.Status == GameOver && !g.Flagged && g.SettledMs >= ms(r.MinRunForPoints)
}
