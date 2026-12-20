package domain

import "time"

// Sticker is what a bubble carries.
type Sticker string

const (
	StickerSun        Sticker = "sun"
	StickerFlower     Sticker = "flower"
	StickerPerson     Sticker = "person"
	StickerSkull      Sticker = "skull"
	StickerLemon      Sticker = "lemon" // the Sprite lemon and lime
	StickerLemonSlice Sticker = "lemon_slice"
	StickerIceCube    Sticker = "ice_cube" // the Sprite ice cube
	// StickerLollaCan is the Sprite x Lollapalooza can (shown as "the Sprite can"): every can on the bonus round, and a
	// bonus can every few seconds on the other cards but the breather.
	// The value stays "lolla_can" so runs already stored keep reading.
	StickerLollaCan Sticker = "lolla_can"

	// Sprite stickers brought back so Sprite outnumbers Lollapalooza on the board (feedback of 15 and 16 Dec).
	StickerBottle Sticker = "sprite_bottle"
	StickerLime   Sticker = "lime"
	StickerLogo   Sticker = "sprite_logo"

	// Retired from new runs; kept so stored runs still read.
	StickerSquiggle Sticker = "squiggle"
	StickerSpiral   Sticker = "spiral"
	StickerBlob     Sticker = "blob"
)

// RuleStickers are the stickers the "tap the sticker" cards name, and they all float as decoys: six Sprite (lemon,
// lime, lemon slice, ice cube, bottle, logo) to four Lollapalooza (sun, flower, person, skull). A run has more
// sticker cards than stickers, so once each has been named the deck is shuffled again.
var RuleStickers = []Sticker{
	StickerLemon, StickerSun, StickerBottle, StickerIceCube, StickerFlower, StickerLime, StickerLemonSlice, StickerPerson,
	StickerLogo, StickerSkull,
}

// SpeedStep is one rung of the speed ramp: from At (run time, card pauses included) bubbles move at Pace.
type SpeedStep struct {
	At   time.Duration
	Pace float64
}

// GameRules is every tunable number of Fresh Tap (mechanics v0.2) in one place. The engine reads only this, so a
// balance change is one edit; DefaultGameRules is what production runs.
type GameRules struct {
	// Cards (mechanics RN, RC). Each run opens with the learning rounds, then deals the chaos rounds in a new order.
	RoundPlay      time.Duration // play time of a sticker, lane or beat card
	BreatherPlay   time.Duration
	BonusPlay      time.Duration
	CardPause      time.Duration // the board is frozen while the card shows (the first learning round)
	ChaosCardPause time.Duration // ... longer on chaos rounds, which carry two modifiers to read
	TutorialPause  time.Duration // the lane learning round explains lanes
	StartDelay     time.Duration // before the first card shows (lets the first sync land)

	// Speed (SP). Bubbles cross the board in BoardCross/Pace.
	Speed      []SpeedStep
	BoardCross time.Duration // time to cross the board at 1x
	// Spawning: one bubble every SpawnGap/Pace, times a random 0.72-1.3, slowed so right bubbles never come faster
	// than RightPerSecond (CrowdRightPerSecond on crowd cards).
	SpawnGap            time.Duration
	RightPerSecond      float64
	CrowdRightPerSecond float64
	LaneSteer           float64 // share of bubbles steered into a lane card's lanes
	ModSwitchEvery      time.Duration
	BusyLaneShare       float64 // uneven lanes: share of bubbles in the busy lane
	DecoyLaneShare      float64 // uneven lanes on a lane card: share sent to the decoy lane
	// The line on a line card starts at LineFrom (share of the board's height, from the top) and slides to LineTo
	// (feedback of 17 Dec: from mid-screen down to a third of the way up; "above" cards rise to a third from the top)
	// over the card's play, shrinking the side that counts; on "above" cards it mirrors, rising to 1-LineTo.
	LineFrom, LineTo float64
	LineDeadZone     float64 // a bubble this close to the line (share of height) doesn't count

	Lives int
	// MissesPerLife: letting this many right bubbles float away in a row melts an ice cube.
	MissesPerLife int

	// Anti-cheat timing. The client never learns bubbles further ahead than Lookahead; taps are applied
	// SettleLag behind the server clock so a late packet cannot reorder history.
	Lookahead        time.Duration
	SettleLag        time.Duration
	MinReaction      time.Duration // a tap sooner than this after a bubble appears is not human
	ClockTolerance   time.Duration // how far ahead of the server clock a tap timestamp may be
	MaxTapsPerSecond int
	MaxTapsPerSync   int
	IdleTimeout      time.Duration // no sync for this long ends the run

	MaxPauses     int
	MaxPauseTotal time.Duration

	Scoring Scoring

	// Rewards and fair-use caps per IST day. Points never depend on score (risks brief D-1).
	RunPoints          int // points added to My wins for a qualifying run
	MinRunForPoints    time.Duration
	RewardedRunsPerDay int
	RunsPerDay         int
}

// Scoring prices a right tap (mechanics SC).
type Scoring struct {
	HitBase          int // a right tap with no streak
	PerStreak        int // added per right tap already in the streak
	HitCap           int // a right tap is worth at most this
	BonusHit         int // the Sprite can, flat
	StreakEvery      int // "Ice cold ×N" shows every this many in a row (text only, no points)
	SuspiciousMedian time.Duration
}

// DefaultGameRules is mechanics v0.2 with game feedback: 17 cards, 1.3x to 3.2x by 2:00, three ice cubes. Two plain
// learning rounds open the run; every later card carries two modifiers. The speed ramp opens fast (feedback of 16 Dec),
// and rule cards stay up long enough to read in comfort (feedback of 16 Dec: 2 s more each).
func DefaultGameRules() GameRules {
	return GameRules{
		RoundPlay: 15 * time.Second, BreatherPlay: 8 * time.Second, BonusPlay: 10 * time.Second,
		// 4 s to read a card; 4.5 s on chaos cards, which name two modifiers; 5 s for the lane round's explainer.
		CardPause: 4 * time.Second, ChaosCardPause: 4500 * time.Millisecond, TutorialPause: 5 * time.Second,
		StartDelay: 500 * time.Millisecond,
		// Opens at 1.3x so the first rounds already feel quick (feedback of 16 Dec), then climbs evenly to v0.2's 3.2x
		// at 2:00, where the music's second part comes in.
		Speed: []SpeedStep{
			{0, 1.3}, {10 * time.Second, 1.5}, {20 * time.Second, 1.7}, {32 * time.Second, 1.9},
			{44 * time.Second, 2.1}, {56 * time.Second, 2.3}, {68 * time.Second, 2.5}, {80 * time.Second, 2.7},
			{92 * time.Second, 2.9}, {106 * time.Second, 3.05}, {120 * time.Second, 3.2},
		},

		BoardCross: 5900 * time.Millisecond, SpawnGap: 420 * time.Millisecond, RightPerSecond: 2, CrowdRightPerSecond: 3,
		LaneSteer: 0.25, ModSwitchEvery: 5 * time.Second, BusyLaneShare: 0.7, DecoyLaneShare: 0.5,
		LineFrom: 0.5, LineTo: 2.0 / 3, LineDeadZone: 0.024,
		Lives: 3, MissesPerLife: 4,
		Lookahead: 2500 * time.Millisecond, SettleLag: 800 * time.Millisecond, MinReaction: 120 * time.Millisecond,
		ClockTolerance: 400 * time.Millisecond, MaxTapsPerSecond: 8, MaxTapsPerSync: 24, IdleTimeout: 20 * time.Second,
		MaxPauses: 3, MaxPauseTotal: 90 * time.Second,
		Scoring: Scoring{
			HitBase: 10, PerStreak: 4, HitCap: 50, BonusHit: 60, StreakEvery: 8, SuspiciousMedian: 190 * time.Millisecond,
		},
		RunPoints: 10, MinRunForPoints: 60 * time.Second, RewardedRunsPerDay: 5, RunsPerDay: 60,
	}
}

func ms(d time.Duration) int { return int(d / time.Millisecond) }

// PaceAt is the speed at run time t (ms, card pauses included).
func (r GameRules) PaceAt(t int) float64 {
	p := 1.0
	for i, s := range r.Speed {
		if i == 0 || t >= ms(s.At) {
			p = s.Pace
			continue
		}
		break
	}
	return p
}

// HitPoints is what a right tap is worth when the streak before it is `streak`.
func (s Scoring) HitPoints(streak int) int { return min(s.HitBase+s.PerStreak*streak, s.HitCap) }
