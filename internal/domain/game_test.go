package domain

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var t0 = time.Date(2027, 1, 5, 10, 0, 0, 0, IST)

var testSecret = []byte("day-secret-for-tests")

func testSet(r GameRules) *CardSet { return BuildCardSet(DaySeed(testSecret, "2027-01-05"), r) }

func newRun(t *testing.T) (*GameSession, *Schedule, GameRules) {
	t.Helper()
	r := DefaultGameRules()
	seed := []byte("0123456789abcdef0123456789abcdef")
	return NewGameSession("g1", "u1", seed, r, t0), BuildSchedule(seed, testSet(r), r), r
}

// at is wall time for run time msec (the run's clock starts after StartDelay).
func at(msec int) time.Time {
	return t0.Add(DefaultGameRules().StartDelay + time.Duration(msec)*time.Millisecond)
}

func TestCardSetFollowsTheMechanics(t *testing.T) {
	r := DefaultGameRules()
	set := testSet(r)
	require.Len(t, set.Cards, 17)
	assert.Equal(t, 312_500+ms(r.StartDelay), set.DurationMs, "about 5:13")
	assert.Equal(t, r.RunLength(), set.DurationMs)

	var stickers []Sticker
	var lanes [][]int
	tutorials, gravity := 0, false
	for i, c := range set.Cards {
		if i < len(LearningRounds) {
			assert.Equal(t, LearningRounds[i], c.Kind, "learning rounds open the run")
		} else if i > len(LearningRounds) && c.Kind != CardSticker {
			assert.NotEqual(t, set.Cards[i-1].Kind, c.Kind, "card %d: no two %s cards back to back", i, c.Kind)
		}
		if i > 0 {
			assert.Equal(t, set.Cards[i-1].EndMs, c.ShowMs, "cards follow each other")
		}
		switch c.Kind {
		case CardSticker:
			stickers = append(stickers, c.Sticker)
		case CardLane:
			lanes = append(lanes, c.Lanes)
		case CardBeat:
			assert.True(t, len(c.Pattern) == 2 || len(c.Pattern) == 3)
		}
		if c.Tutorial {
			tutorials++
			assert.Equal(t, CardLane, c.Kind)
			assert.Equal(t, ms(r.TutorialPause), c.PlayMs-c.ShowMs)
		}
		switch {
		case i == 2:
			require.Len(t, c.Mods, 1, "the third learning round practises the line")
			assert.Equal(t, ModLine, c.Mods[0].Kind)
			assert.Equal(t, CardSticker, c.Kind)
			assert.Equal(t, ms(r.ChaosCardPause), c.PlayMs-c.ShowMs, "time to read the line card")
		case i < len(LearningRounds):
			assert.Empty(t, c.Mods, "card %d: the other learning rounds are plain", i)
		default:
			assert.Len(t, c.Mods, 2, "card %d: two modifiers on every chaos round", i)
			assert.Equal(t, ms(r.ChaosCardPause), c.PlayMs-c.ShowMs)
		}
		for _, m := range c.Mods {
			gravity = gravity || m.Kind == ModGravity
			assert.False(t, c.Kind == CardLane && m.Kind == ModSweep, "no sweep on lane cards")
			assert.False(t, c.Kind == CardBreather && m.Kind == ModLine, "no line on the breather")
		}
		if len(c.Mods) == 2 {
			probe := Card{Mods: c.Mods[:1]}
			assert.True(t, fits(&probe, c.Mods[1].Kind), "card %d: allowed combination", i)
		}
	}
	// Eight sticker cards (two learning, six chaos) from ten stickers: each named once, none twice.
	seen := map[Sticker]bool{}
	for _, st := range stickers {
		assert.Contains(t, RuleStickers, st)
		assert.False(t, seen[st], "sticker %s named twice in one run", st)
		seen[st] = true
	}
	for i := 1; i < len(stickers); i++ {
		assert.NotEqual(t, stickers[i-1], stickers[i], "no sticker named twice in a row")
	}
	assert.ElementsMatch(t, laneSets, lanes, "each lane rule once")
	assert.Equal(t, 1, tutorials)
	assert.True(t, gravity, "every run has a gravity card")
}

func TestEveryRunDealsNewCards(t *testing.T) {
	r := DefaultGameRules()
	a := BuildCardSet(RunCardSeed([]byte("run-a")), r)
	assert.Equal(t, a, BuildCardSet(RunCardSeed([]byte("run-a")), r), "a run rebuilds the same cards")
	b := BuildCardSet(RunCardSeed([]byte("run-b")), r)
	assert.NotEqual(t, a.Cards, b.Cards, "the next run deals new cards")
	assert.Equal(t, a.DurationMs, b.DurationMs, "every run lasts the same")
	orders := map[string]bool{}
	for i := range 6 {
		set := BuildCardSet(RunCardSeed([]byte{byte(i)}), r)
		key := ""
		for _, c := range set.Cards {
			key += string(c.Kind)[:2]
		}
		orders[key] = true
	}
	assert.Greater(t, len(orders), 4, "card order changes from run to run")
}

func TestBonusCansFloatOnEveryCardButTheBreather(t *testing.T) {
	r := DefaultGameRules()
	s := BuildSchedule([]byte("cans"), testSet(r), r)
	cans := map[int]int{}
	for _, b := range s.Bubbles {
		if b.Sticker == StickerLollaCan {
			cans[b.Card]++
			assert.Equal(t, VerdictRight, s.Judge(b, b.SpawnMs+500, 0, r), "a can always counts")
			if s.Card(b).Kind != CardBonus {
				assert.False(t, s.RightWhenLeaving(b, 0), "a bonus can floating off is not a miss")
			}
		}
	}
	for _, c := range s.Set.Cards {
		if c.Kind == CardBreather {
			assert.Zero(t, cans[c.Index], "card %d: breather", c.Index)
		} else {
			assert.Positive(t, cans[c.Index], "card %d (%s) gets a can", c.Index, c.Kind)
		}
	}
}

func TestScheduleIsDeterministicAndOpaque(t *testing.T) {
	r := DefaultGameRules()
	set := testSet(r)
	a, b := BuildSchedule([]byte("seed-a"), set, r), BuildSchedule([]byte("seed-a"), set, r)
	assert.Equal(t, a.Bubbles, b.Bubbles)
	c := BuildSchedule([]byte("seed-b"), set, r)
	assert.NotEqual(t, a.Bubbles[0].ID, c.Bubbles[0].ID, "IDs depend on the secret seed")
	assert.Len(t, a.Bubbles[0].ID, 2*bubbleIDBytes)
	assert.Greater(t, len(a.Bubbles), 400)

	for i, bb := range a.Bubbles {
		card := a.Card(bb)
		assert.GreaterOrEqual(t, bb.SpawnMs, card.PlayMs, "nothing floats while the card shows")
		assert.LessOrEqual(t, bb.EndMs, card.EndMs, "the board clears at the next card")
		assert.Greater(t, bb.EndMs, bb.SpawnMs)
		if i > 0 {
			assert.GreaterOrEqual(t, bb.SpawnMs, a.Bubbles[i-1].SpawnMs, "spawn order")
		}
		if bb.Sticker == StickerLollaCan {
			assert.NotEqual(t, CardBreather, card.Kind, "no can on the breather, whose rule is to tap nothing")
		}
	}
}

// TestBubblesNeverOverlap samples every run frame (every 16 ms) of several runs and checks that no two bubbles
// on the board are ever drawn over each other (brand feedback: stickers must not overlap).
func TestBubblesNeverOverlap(t *testing.T) {
	r := DefaultGameRules()
	set := testSet(r)
	for _, seed := range []string{"seed-a", "seed-b", "seed-c", "seed-d"} {
		s := BuildSchedule([]byte(seed), set, r)
		worst := 1.0
		for tm := 0; tm < set.DurationMs; tm += 16 {
			var on []Bubble
			for _, b := range s.Bubbles {
				if b.SpawnMs <= tm && tm < b.EndMs {
					on = append(on, b)
				}
			}
			for i := range on {
				for j := i + 1; j < len(on); j++ {
					ax, ay := on[i].PosAt(tm)
					bx, by := on[j].PosAt(tm)
					gap := math.Hypot(ax-bx, (ay-by)*BoardAspect) - (on[i].Size+on[j].Size)/2
					worst = min(worst, gap)
				}
			}
		}
		assert.GreaterOrEqual(t, worst, 0.0, "seed %s: bubbles overlap by %.3f of the board", seed, -worst)
	}
}

func TestSpeedRampAndCrossingTime(t *testing.T) {
	r := DefaultGameRules()
	assert.Equal(t, 1.3, r.PaceAt(0))
	assert.Equal(t, 1.5, r.PaceAt(10_000))
	assert.Equal(t, 3.05, r.PaceAt(119_999))
	assert.Equal(t, 3.2, r.PaceAt(120_000))
	assert.Equal(t, 3.2, r.PaceAt(280_000))

	s := BuildSchedule([]byte("speed"), testSet(r), r)
	for _, b := range s.Bubbles {
		if b.SpawnMs > 137_000 && b.Escapes && b.FlipMs == 0 && b.VX == 0 {
			assert.InDelta(t, 1844, b.EndMs-b.SpawnMs, 60, "about 1.8 s on screen at 3.2x")
			return
		}
	}
	t.Fatal("no free-floating bubble after 2:07")
}

func TestGravityFlipTurnsBubblesRound(t *testing.T) {
	r := DefaultGameRules()
	set := testSet(r)
	s := BuildSchedule([]byte("gravity"), set, r)
	var card *Card
	for i := range set.Cards {
		if set.Cards[i].Has(ModGravity) {
			card = &set.Cards[i]
			break
		}
	}
	require.NotNil(t, card)
	flip := card.PlayMs + (card.EndMs-card.PlayMs)/2
	turned, falling := 0, 0
	for _, b := range s.Bubbles {
		if b.Card != card.Index {
			continue
		}
		switch {
		case b.FlipMs == flip:
			turned++
			_, yFlip := b.PosAt(flip)
			_, yAfter := b.PosAt(flip + 100)
			assert.Greater(t, yAfter, yFlip, "falls after the flip")
		case b.SpawnMs > flip:
			falling++
			assert.Greater(t, b.VY, 0.0, "new bubbles come from the top")
		case b.SpawnMs < flip:
			assert.LessOrEqual(t, b.EndMs, flip, "gone by the flip unless it turned")
		}
	}
	assert.Positive(t, turned)
	assert.Positive(t, falling)
}

func firstBubble(s *Schedule, kind CardKind, ok func(Bubble) bool) Bubble {
	for _, b := range s.Bubbles {
		if s.Card(b).Kind == kind && ok(b) {
			return b
		}
	}
	panic("no such bubble")
}

func rightSticker(s *Schedule) Bubble {
	return firstBubble(s, CardSticker, func(b Bubble) bool { return b.Sticker == s.Card(b).Sticker })
}

// syncTo brings the session to run time `now`, one empty sync every 400 ms.
func syncTo(t *testing.T, g *GameSession, s *Schedule, r GameRules, from, now int) {
	t.Helper()
	for tm := from; tm <= now; tm += 400 {
		_, err := g.Sync(s, r, at(tm), g.LastSeq+1, nil)
		require.NoError(t, err)
	}
}

func TestRightTapScoresWithTheStreak(t *testing.T) {
	g, s, r := newRun(t)
	b := rightSticker(s)
	syncTo(t, g, s, r, 0, b.SpawnMs+300)
	tapAt := b.SpawnMs + 300
	res, err := g.Sync(s, r, at(tapAt+50), g.LastSeq+1, []Tap{{BubbleID: b.ID, AtMs: tapAt}})
	require.NoError(t, err)
	assert.Empty(t, res.Rejected)
	assert.Equal(t, 0, g.Score, "not settled yet")
	res, err = g.Sync(s, r, at(tapAt+ms(r.SettleLag)+10), g.LastSeq+1, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, g.Hits)
	assert.Equal(t, r.Scoring.HitBase, g.Score)
	assert.Contains(t, res.Events, GameEvent{Kind: EventHit, BubbleID: b.ID, AtMs: tapAt, Points: 10, Streak: 1, Card: b.Card})
}

func TestWrongTapMeltsAnIceCube(t *testing.T) {
	g, s, r := newRun(t)
	b := firstBubble(s, CardSticker, func(b Bubble) bool { return b.Sticker != s.Card(b).Sticker })
	syncTo(t, g, s, r, 0, b.SpawnMs+300)
	tapAt := b.SpawnMs + 300
	_, err := g.Sync(s, r, at(tapAt), g.LastSeq+1, []Tap{{BubbleID: b.ID, AtMs: tapAt}})
	require.NoError(t, err)
	syncTo(t, g, s, r, tapAt+400, tapAt+ms(r.SettleLag)+400)
	assert.Equal(t, r.Lives-1, g.Lives)
	assert.Equal(t, 1, g.Wrong)
	assert.Equal(t, []int{b.Card}, g.LostOn)
}

func TestAnyTapOnTheBreatherIsWrong(t *testing.T) {
	g, s, r := newRun(t)
	b := firstBubble(s, CardBreather, func(Bubble) bool { return true })
	assert.Equal(t, VerdictWrong, s.Judge(b, b.SpawnMs+300, 0, r))
	_ = g
}

func TestLaneCardsJudgeWhereTheBubbleIs(t *testing.T) {
	_, s, r := newRun(t)
	in := firstBubble(s, CardLane, func(b Bubble) bool { return slices.Contains(s.Card(b).Lanes, LaneOf(b.X)) })
	out := firstBubble(s, CardLane, func(b Bubble) bool { return !slices.Contains(s.Card(b).Lanes, LaneOf(b.X)) })
	if c := s.Card(in); !c.Has(ModLine) {
		assert.Equal(t, VerdictRight, s.Judge(in, in.SpawnMs+300, 0, r))
	}
	assert.Equal(t, VerdictWrong, s.Judge(out, out.SpawnMs+300, 0, r))
}

func TestBeatCardsFollowThePattern(t *testing.T) {
	_, s, r := newRun(t)
	b := firstBubble(s, CardBeat, func(b Bubble) bool { return b.Sticker == s.Card(b).Pattern[1] })
	if s.Card(b).Has(ModLine) {
		t.Skip("line card: judged by position too")
	}
	assert.Equal(t, VerdictWrong, s.Judge(b, b.SpawnMs+300, 0, r), "out of order")
	assert.Equal(t, VerdictRight, s.Judge(b, b.SpawnMs+300, 1, r), "its turn")
}

func TestMovingLineOnlyCountsOneSide(t *testing.T) {
	r := DefaultGameRules()
	c := &Card{Kind: CardSticker, Sticker: StickerSun, PlayMs: 0, EndMs: 15_000,
		Mods: []Modifier{{Kind: ModLine, Above: true}}}
	s := &Schedule{Set: &CardSet{Cards: []Card{*c}}}
	b := Bubble{Sticker: StickerSun, X: 0.5, Y: 1.1, VY: -0.2, SpawnMs: 0, EndMs: 7000}
	line := LineY(c, c.Mods[0], r, 2000)
	tAbove := int((1.1-(line-0.1))/0.2*1000) + 0
	assert.Equal(t, VerdictNoCount, s.Judge(b, 1000, 0, r), "below the line")
	_, y := b.PosAt(tAbove)
	if y < LineY(c, c.Mods[0], r, tAbove)-r.LineDeadZone {
		assert.Equal(t, VerdictRight, s.Judge(b, tAbove, 0, r), "above the line")
	}
}

func TestTapRejections(t *testing.T) {
	g, s, r := newRun(t)
	b := rightSticker(s)
	syncTo(t, g, s, r, 0, b.SpawnMs+200)
	future := s.Bubbles[len(s.Bubbles)-1]
	frozen := s.Set.Cards[1]

	cases := []struct {
		name string
		tap  Tap
		want TapRejection
	}{
		{"made-up id", Tap{BubbleID: "deadbeef", AtMs: b.SpawnMs + 150}, RejectUnknownBubble},
		{"bubble not sent yet", Tap{BubbleID: future.ID, AtMs: b.SpawnMs + 150}, RejectNotRevealed},
		{"inhumanly fast", Tap{BubbleID: b.ID, AtMs: b.SpawnMs + 10}, RejectTooFast},
		{"from the future", Tap{BubbleID: b.ID, AtMs: b.SpawnMs + 5000}, RejectFuture},
	}
	for _, tc := range cases {
		res, err := g.Sync(s, r, at(b.SpawnMs+200), g.LastSeq+1, []Tap{tc.tap})
		require.NoError(t, err, tc.name)
		require.Len(t, res.Rejected, 1, tc.name)
		assert.Equal(t, tc.want, res.Rejected[0], tc.name)
	}
	assert.Equal(t, 0, g.Score)

	// A tap while a card shows is refused (risks brief PC-6).
	g2, _, _ := newRun(t)
	g2.Lives = 99 // this player sits out the first round, missing every bubble, and must still be playing at card 2
	first := firstBubble(s, s.Set.Cards[1].Kind, func(b Bubble) bool { return b.Card == 1 })
	syncTo(t, g2, s, r, 0, first.SpawnMs+300)
	res, err := g2.Sync(s, r, at(first.SpawnMs+300), g2.LastSeq+1, []Tap{{BubbleID: first.ID, AtMs: frozen.PlayMs - 100}})
	require.NoError(t, err)
	assert.Equal(t, []TapRejection{RejectFrozen}, res.Rejected)
}

func TestDuplicateTapCountsOnce(t *testing.T) {
	g, s, r := newRun(t)
	b := rightSticker(s)
	syncTo(t, g, s, r, 0, b.SpawnMs+300)
	tap := Tap{BubbleID: b.ID, AtMs: b.SpawnMs + 300}
	res, _ := g.Sync(s, r, at(tap.AtMs), g.LastSeq+1, []Tap{tap, tap})
	assert.Equal(t, []TapRejection{RejectDuplicate}, res.Rejected)
}

func TestReplayedSyncIsRefused(t *testing.T) {
	g, s, r := newRun(t)
	_, err := g.Sync(s, r, at(500), 1, nil)
	require.NoError(t, err)
	_, err = g.Sync(s, r, at(600), 1, nil)
	assert.ErrorIs(t, err, Conflict(CodeGameSyncOutOfSeq, ""))
}

func TestMissesMeltAnIceCubeEveryFourInARow(t *testing.T) {
	g, s, r := newRun(t)
	for now := 0; g.Status != GameOver && now < 300_000; now += 1000 {
		_, err := g.Sync(s, r, at(now), g.LastSeq+1, nil)
		require.NoError(t, err)
	}
	assert.Equal(t, GameOver, g.Status)
	assert.Equal(t, EndLivesOut, g.EndReason)
	assert.Equal(t, 0, g.Lives)
	assert.Equal(t, r.Lives*r.MissesPerLife, g.Misses)
	assert.Len(t, g.LostOn, r.Lives)
	assert.Equal(t, g.LostOn[len(g.LostOn)-1]+1, g.CardsReached(s))
	assert.Positive(t, g.PlayedMs)
}

// botTaps finds, for each bubble on the board, a moment the server would count a tap on it. It tracks the beat
// itself, so it plays like a player who reads every card perfectly but reacts at human speed.
type bot struct {
	tapped map[string]bool
	step   map[int]int
	last   map[int]int // last tap time (key -1), so taps stay in order and human-paced
}

// taps repeatedly takes the earliest moment any bubble on the board could be tapped and counted.
func (p *bot) taps(s *Schedule, r GameRules, now int) []Tap {
	var out []Tap
	for {
		best, bestAt := Bubble{}, -1
		for _, bb := range s.Visible(now-2000, now) {
			if p.tapped[bb.ID] {
				continue
			}
			from := max(bb.SpawnMs+300+bb.Index%5*30, p.last[-1]+150) // a finger needs ~150 ms between taps
			for tapAt := from; tapAt <= min(now, bb.EndMs); tapAt += 40 {
				if s.Judge(bb, tapAt, p.step[bb.Card], r) == VerdictRight {
					if bestAt < 0 || tapAt < bestAt {
						best, bestAt = bb, tapAt
					}
					break
				}
			}
		}
		if bestAt < 0 {
			return out
		}
		p.tapped[best.ID] = true
		if best.Sticker != StickerLollaCan {
			p.step[best.Card]++ // a bonus can doesn't move a beat on
		}
		p.last[-1] = bestAt
		out = append(out, Tap{BubbleID: best.ID, AtMs: bestAt})
		slices.SortFunc(out, func(a, c Tap) int { return a.AtMs - c.AtMs })
	}
}

func TestReadingBotFinishesTheSet(t *testing.T) {
	g, s, r := newRun(t)
	p := &bot{tapped: map[string]bool{}, step: map[int]int{}, last: map[int]int{}}
	for now := 0; g.Status != GameOver; now += 200 {
		taps := p.taps(s, r, now)
		for len(taps) > 0 && g.Status != GameOver {
			n := min(len(taps), r.MaxTapsPerSync)
			res, err := g.Sync(s, r, at(now), g.LastSeq+1, taps[:n])
			require.NoError(t, err)
			require.Empty(t, res.Rejected, "at %d: %v (card %v)", now, taps[:n], s.Set.CardAt(now))
			taps = taps[n:]
		}
		if g.Status == GameOver {
			break
		}
		_, err := g.Sync(s, r, at(now), g.LastSeq+1, nil)
		require.NoError(t, err)
		require.Less(t, now, s.Set.DurationMs+10_000)
	}
	t.Logf("score %d, ice cubes lost on cards %v, wrong %d, misses %d", g.Score, g.LostOn, g.Wrong, g.Misses)
	assert.Equal(t, EndTimeUp, g.EndReason)
	assert.Equal(t, 17, g.CardsReached(s))
	assert.Equal(t, s.Set.DurationMs, g.PlayedMs)
	assert.Positive(t, g.BonusHits, "the can was tapped")
	assert.Greater(t, g.Score, 10_000)
	assert.Less(t, g.Score, 30_000)
	assert.GreaterOrEqual(t, len(g.CardHits), 15, "right taps are counted per card (a closing breather has none)")
	assert.LessOrEqual(t, len(g.CardHits), 17)
	g.Settle(r)
	if g.Wrong == 0 && g.Misses == 0 {
		assert.True(t, g.Flagged, "a flawless full set is held for review")
	}
}

func TestBotLikeReactionsAreFlagged(t *testing.T) {
	g, s, r := newRun(t)
	g.Reactions = make([]int, 20)
	for i := range g.Reactions {
		g.Reactions[i] = 130
	}
	g.Finish(s, r, at(70_000))
	assert.True(t, g.Flagged)
	assert.False(t, g.EarnsPoints(r))
}

func TestPauseStopsTheClockAndIsCapped(t *testing.T) {
	g, _, r := newRun(t)
	require.NoError(t, g.Pause(r, at(10_000)))
	assert.Equal(t, 10_000, g.ElapsedMs(at(40_000)))
	require.NoError(t, g.Resume(r, at(40_000)))
	assert.Equal(t, 15_000, g.ElapsedMs(at(45_000)))
	require.NoError(t, g.Pause(r, at(45_000)))
	require.NoError(t, g.Resume(r, at(200_000))) // longer than the allowance
	assert.Greater(t, g.ElapsedMs(at(200_000)), 15_000, "pause beyond the allowance counts as play")
}

func TestStartDelayHoldsTheClock(t *testing.T) {
	r := DefaultGameRules()
	g := NewGameSession("g", "u", []byte("seed"), r, t0)
	assert.Equal(t, 0, g.ElapsedMs(t0.Add(200*time.Millisecond)))
	assert.Equal(t, 300, g.StartsInMs(t0.Add(200*time.Millisecond)))
	assert.Equal(t, 500, g.ElapsedMs(t0.Add(r.StartDelay+500*time.Millisecond)))
}

func TestIdleRunIsAbandoned(t *testing.T) {
	g, s, r := newRun(t)
	assert.False(t, g.ExpireIfIdle(s, r, at(5_000)))
	assert.True(t, g.ExpireIfIdle(s, r, at(5_000+ms(r.IdleTimeout)+1)))
	assert.Equal(t, EndAbandoned, g.EndReason)
}

func TestScoring(t *testing.T) {
	s := DefaultGameRules().Scoring
	for streak, want := range map[int]int{0: 10, 1: 14, 5: 30, 9: 46, 10: 50, 40: 50} {
		assert.Equal(t, want, s.HitPoints(streak), "streak %d", streak)
	}
}

func TestPublicName(t *testing.T) {
	assert.Equal(t, "Rahul B.", PublicName("Rahul  Bose"))
	assert.Equal(t, "Zoya", PublicName("Zoya"))
	assert.Equal(t, "Player", PublicName(""))
}

func TestLineSlidesFromMiddleToLowerThird(t *testing.T) {
	r := DefaultGameRules()
	c := &Card{PlayMs: 10_000, EndMs: 25_000}
	below, above := Modifier{Kind: ModLine}, Modifier{Kind: ModLine, Above: true}
	assert.InDelta(t, 0.5, LineY(c, below, r, c.PlayMs), 1e-9, "starts at half the board")
	assert.InDelta(t, 2.0/3, LineY(c, below, r, c.EndMs), 1e-9, "ends a third of the way up from the bottom (50% to 33%)")
	assert.Greater(t, LineY(c, below, r, 20_000), LineY(c, below, r, 15_000), "keeps moving down")
	assert.InDelta(t, 1.0/3, LineY(c, above, r, c.EndMs), 1e-9, "above cards rise to a third from the top (50% to 67%)")
}

func TestSweepCrossesBothWaysAtOnce(t *testing.T) {
	r := DefaultGameRules()
	for i := range 8 {
		seed := []byte{byte(i), 's'}
		s := BuildSchedule(seed, BuildCardSet(RunCardSeed(seed), r), r)
		for _, c := range s.Set.Cards {
			if !c.Has(ModSweep) {
				continue
			}
			left, right, drifting, speeds := 0, 0, 0, map[int]bool{}
			for _, b := range s.Bubbles {
				if b.Card != c.Index {
					continue
				}
				if b.VX < 0 {
					left++
				} else if b.VX > 0 {
					right++
				}
				if b.VY != 0 {
					drifting++
				}
				speeds[int(math.Abs(b.VX)*100)] = true
			}
			assert.Positive(t, left, "card %d", c.Index)
			assert.Positive(t, right, "card %d", c.Index)
			assert.Equal(t, left+right, drifting, "every sweep bubble drifts off a straight line")
			assert.Greater(t, len(speeds), 3, "sweep bubbles cross at different speeds")
			return
		}
	}
	t.Fatal("no sweep card in 8 runs")
}

func TestGuestRunsEarnNoPoints(t *testing.T) {
	g, s, r := newRun(t)
	g.Finish(s, r, at(70_000))
	require.True(t, g.EarnsPoints(r), "a logged-in run this long earns points")
	g.Guest = true
	assert.False(t, g.EarnsPoints(r), "a guest-pass run never does")
}
