package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- seeded, replayable gameplay layout, not a secret
	"sort"
)

// Board geometry. Positions are shares of the board: x across (0 left), y down (0 top). Sizes are shares of the
// board's width; BoardAspect (height over width, the design's 496-unit board on a phone) converts between the two.
const (
	BoardAspect  = 1.27
	entryMarginY = 0.12 // a rising bubble starts this far below the board and leaves this far above it
	entryMarginX = 0.15 // a sweeping bubble starts and leaves this far outside the sides
	minSize      = 0.20
	sizeSpread   = 0.06
	canScale     = 1.12
	firstSpawnMs = 120
	flipRespawn  = 150 // ms after a gravity flip before new bubbles come from the top
	// clearance is the gap (share of the board's width) kept between two bubbles for their whole time on the
	// board, so no two stickers are ever drawn over each other.
	clearance = 0.02
)

// Bubble is one sticker bubble. It moves in a straight line at a constant speed from where it enters; a gravity
// flip turns it round once. Its ID is an HMAC of the run's secret seed, so it reveals nothing and can't be guessed.
type Bubble struct {
	ID      string
	Index   int
	Card    int
	Sticker Sticker
	Size    float64 // diameter, share of the board's width
	SpawnMs int     // run time it enters the board
	EndMs   int     // run time it leaves the board or is cleared
	Escapes bool    // it floats off the board at EndMs (and can be missed); otherwise it is cleared
	X, Y    float64 // where it enters
	VX, VY  float64 // board shares per second
	FlipMs  int     // a gravity flip turns it round at this time (0: never)
}

// PosAt is the bubble's centre at run time t.
func (b Bubble) PosAt(t int) (x, y float64) {
	if b.FlipMs > 0 && t > b.FlipMs {
		fx, fy := b.PosAt(b.FlipMs)
		return fx, fy + math.Abs(b.VY)*float64(t-b.FlipMs)/1000
	}
	dt := float64(t-b.SpawnMs) / 1000
	return b.X + b.VX*dt, b.Y + b.VY*dt
}

// LaneOf is the lane (0 left to LaneCount-1) a position is in.
func LaneOf(x float64) int { return min(max(int(x*LaneCount), 0), LaneCount-1) }

// LineY is where the moving line is on a line card at run time t (share of the board's height): it starts at
// LineFrom and eases to LineTo by the end of the card, so the side that counts keeps shrinking. On "above" cards
// the path is mirrored.
func LineY(c *Card, m Modifier, r GameRules, t int) float64 {
	p := 0.0
	if span := c.EndMs - c.PlayMs; span > 0 {
		p = min(max(float64(t-c.PlayMs)/float64(span), 0), 1)
	}
	p = p * p * (3 - 2*p) // ease in and out
	y := r.LineFrom + (r.LineTo-r.LineFrom)*p
	if m.Above {
		return 1 - y
	}
	return y
}

// Schedule is a whole run: the day's cards, and the bubbles derived deterministically from the run's secret seed.
// The server rebuilds it on every request instead of storing it; only the seed (never sent) is persisted.
type Schedule struct {
	Set     *CardSet
	Bubbles []Bubble
	byID    map[string]int
}

const bubbleIDBytes = 10

// BuildSchedule lays out the bubbles for a run of the day's set.
func BuildSchedule(seed []byte, set *CardSet, r GameRules) *Schedule {
	sum := sha256.Sum256(seed)
	rng := rand.New(rand.NewChaCha8(sum)) // #nosec G404 -- deterministic layout replayed from the run's seed, not a secret // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used
	s := &Schedule{Set: set, byID: map[string]int{}}
	for i := range set.Cards {
		s.Bubbles = spawnCard(rng, seed, &set.Cards[i], r, s.Bubbles)
	}
	sort.SliceStable(s.Bubbles, func(i, j int) bool { return s.Bubbles[i].SpawnMs < s.Bubbles[j].SpawnMs })
	for i, b := range s.Bubbles {
		s.byID[b.ID] = i
	}
	return s
}

func rnd(rng *rand.Rand, lo, hi float64) float64 { return lo + (hi-lo)*rng.Float64() }

// The Sprite can drifts through every card as a bonus pickup (feedback of 16 Dec: the can had gone from the game,
// since it only floated on the one bonus card). It comes about every canEveryMs, first at canFirstMs into play.
const (
	canFirstMs = 2500
	canEveryMs = 6000
)

// dropsCans reports whether a card gets bonus cans: every card but the bonus round (all cans already) and the
// breather, whose rule is to tap nothing.
func dropsCans(c *Card) bool { return c.Kind != CardBonus && c.Kind != CardBreather }

// spawnCard adds the bubbles of one card. The board clears when the next card shows, so every bubble ends by
// then (mechanics RC-4).
func spawnCard(rng *rand.Rand, seed []byte, c *Card, r GameRules, out []Bubble) []Bubble {
	rule := cardRules[c.Kind]
	flipAt := 0
	if c.Has(ModGravity) {
		flipAt = c.PlayMs + (c.EndMs-c.PlayMs)/2
	}
	busy, hasBusy := c.Mod(ModUneven)
	n := c.Crowd()
	start := len(out)
	nextCan := c.PlayMs + canFirstMs
	for t := c.PlayMs + firstSpawnMs; t < c.EndMs; {
		if flipAt > 0 && t >= flipAt && t < flipAt+flipRespawn {
			t = flipAt + flipRespawn
			continue
		}
		pace := r.PaceAt(t)
		cross := float64(ms(r.BoardCross)) / pace // ms to cross the board
		playT := t - c.PlayMs
		dir := direction(c, rng, t, flipAt)
		busyLane := -1
		if hasBusy {
			busyLane = busy.Lanes[playT/ms(r.ModSwitchEvery)%len(busy.Lanes)]
		}
		pool := rule.pool(rng, c)
		canDue := dropsCans(c) && t >= nextCan
		for k := range n {
			sticker := pool[rng.IntN(len(pool))]
			if canDue && k == 0 {
				sticker = StickerLollaCan
			}
			size := minSize + sizeSpread*rng.Float64()
			if sticker == StickerLollaCan {
				size *= canScale
			}
			b, ok := place(rng, c, r, out[start:], sticker, size, t, k, cross, dir, busyLane, flipAt)
			if !ok {
				continue
			}
			b.Index, b.Card = len(out), c.Index
			b.ID = bubbleID(seed, b.Index)
			out = append(out, b)
			if sticker == StickerLollaCan && canDue {
				nextCan = t + int(float64(canEveryMs)*rnd(rng, 0.8, 1.25))
			}
		}
		gap := float64(ms(r.SpawnGap)) / pace
		switch n {
		case 2:
			gap *= 1.3
		case 3:
			gap *= 1.6
		}
		if c.Has(ModFull) {
			gap *= 0.5
		}
		capPerS := r.RightPerSecond
		if c.crowded() {
			capPerS = r.CrowdRightPerSecond
		}
		gap = max(gap, float64(n)*rule.rightShare(c, r.LaneSteer)*1000/capPerS)
		t += int(gap * rnd(rng, 0.72, 1.3))
	}
	return out
}

type heading int

const (
	headUp heading = iota
	headDown
	headLeft
	headRight
)

// direction is which way a group of bubbles travels. On a sweep card each group picks a side at random, so
// bubbles cross both ways at once.
func direction(c *Card, rng *rand.Rand, t, flipAt int) heading {
	switch {
	case flipAt > 0 && t >= flipAt:
		return headDown
	case c.Has(ModSweep):
		if rng.IntN(2) == 1 {
			return headRight
		}
		return headLeft
	}
	return headUp
}

// Sweep bubbles vary their speed and drift up or down as they cross, so no two follow the same line.
const (
	sweepSpeedLo, sweepSpeedHi = 0.7, 1.45
	sweepDrift                 = 0.35 // largest vertical speed, as a share of the horizontal speed
)

// place finds where the k-th bubble of a group enters, and works out its whole path, so that it stays clear of
// every bubble of the card for as long as both are in play.
func place(rng *rand.Rand, c *Card, r GameRules, live []Bubble, sticker Sticker, size float64, t, k int,
	cross float64, dir heading, busyLane, flipAt int) (Bubble, bool) {
	sizeY := size / BoardAspect
	for range 10 {
		lane := rng.IntN(LaneCount)
		switch {
		case busyLane >= 0 && c.Kind == CardLane && rng.Float64() < r.DecoyLaneShare:
			lane = busyLane
		case c.Kind == CardLane && rng.Float64() < r.LaneSteer:
			lane = c.Lanes[rng.IntN(len(c.Lanes))]
		case busyLane >= 0 && rng.Float64() < r.BusyLaneShare:
			lane = busyLane
		}
		b := Bubble{Sticker: sticker, Size: size}
		var gapAlong, speed float64
		if dir == headUp || dir == headDown {
			speed = (1 + 2*entryMarginY) / cross * 1000
			b.X = min(max((float64(lane)+0.5+rnd(rng, -0.15, 0.15))/LaneCount, size/2), 1-size/2)
			gapAlong = float64(k)*groupStep/BoardAspect + rnd(rng, 0, 0.08)
			b.Y, b.VY = 1+entryMarginY, -speed
			if dir == headDown {
				b.Y, b.VY = -entryMarginY, speed
			}
		} else {
			speed = (1 + 2*entryMarginX) / cross * 1000 * rnd(rng, sweepSpeedLo, sweepSpeedHi)
			b.Y = rnd(rng, sizeY/2+0.01, 1-sizeY/2-0.01)
			// Drift towards the far half of the board, so the bubble stays on it for most of its crossing.
			drift := rnd(rng, 0.1, 1) * sweepDrift * speed / BoardAspect
			if b.Y > 0.5 {
				drift = -drift
			}
			b.VY = drift
			gapAlong = float64(k)*groupStep + rnd(rng, 0, 0.077)
			b.X, b.VX = 1+entryMarginX, -speed
			if dir == headRight {
				b.X, b.VX = -entryMarginX, speed
			}
		}
		b.SpawnMs = t + int(gapAlong/speed*1000)
		if b.SpawnMs >= c.EndMs {
			continue
		}
		if flipAt > 0 && b.SpawnMs >= flipAt && dir != headDown {
			continue // a group member staggered past the flip would rise against gravity
		}
		b.EndMs, b.Escapes = exitAt(b, c, flipAt)
		if b.EndMs <= b.SpawnMs {
			continue
		}
		if flipAt > 0 && b.SpawnMs < flipAt && b.EndMs > flipAt {
			b.FlipMs = flipAt
		}
		if overlaps(live, b) {
			continue
		}
		return b, true
	}
	return Bubble{}, false
}

// groupStep spaces the members of a pair or cluster along their path: the largest bubble plus the clearance.
const groupStep = (minSize+sizeSpread)*canScale + clearance

// overlaps reports whether b ever comes closer than the clearance to a bubble already placed, at any moment both
// are in play. Every path is straight at a constant speed, broken at most once by the card's gravity flip, so the
// closest approach of two bubbles is worked out exactly per stretch instead of sampled.
func overlaps(live []Bubble, b Bubble) bool {
	for _, o := range live {
		lo, hi := max(o.SpawnMs, b.SpawnMs), min(o.EndMs, b.EndMs)
		if lo >= hi {
			continue
		}
		reach := (o.Size+b.Size)/2 + clearance
		flip := max(o.FlipMs, b.FlipMs)
		if flip > lo && flip < hi {
			if closest(o, b, lo, flip) < reach || closest(o, b, flip, hi) < reach {
				return true
			}
		} else if closest(o, b, lo, hi) < reach {
			return true
		}
	}
	return false
}

// closest is the smallest distance (share of the board's width) between two bubbles' centres over [from, to],
// a stretch in which neither turns.
func closest(a, b Bubble, from, to int) float64 {
	ax, ay := a.PosAt(from)
	bx, by := b.PosAt(from)
	avx, avy := a.velocityAfter(from)
	bvx, bvy := b.velocityAfter(from)
	px, py := ax-bx, (ay-by)*BoardAspect
	vx, vy := avx-bvx, (avy-bvy)*BoardAspect
	span := float64(to-from) / 1000
	s := 0.0
	if vv := vx*vx + vy*vy; vv > 0 {
		s = min(max(-(px*vx+py*vy)/vv, 0), span)
	}
	return math.Hypot(px+vx*s, py+vy*s)
}

// velocityAfter is the bubble's velocity just after run time t (board shares per second).
func (b Bubble) velocityAfter(t int) (vx, vy float64) {
	if b.FlipMs > 0 && t >= b.FlipMs {
		return 0, math.Abs(b.VY)
	}
	return b.VX, b.VY
}

// exitAt is when the bubble leaves the board, and whether it floats off (true) or is cleared: by the card ending,
// or by a gravity flip before it was fully on the board (mechanics MD-1).
func exitAt(b Bubble, c *Card, flipAt int) (int, bool) {
	// off is when a bubble moving at (vx, vy) from (x, y) has left by any side.
	off := func(from int, x, y, vx, vy float64) int {
		secs := math.Inf(1)
		if vy < 0 {
			secs = min(secs, (y+entryMarginY)/-vy)
		} else if vy > 0 {
			secs = min(secs, (1+entryMarginY-y)/vy)
		}
		if vx < 0 {
			secs = min(secs, (x+entryMarginX)/-vx)
		} else if vx > 0 {
			secs = min(secs, (1+entryMarginX-x)/vx)
		}
		return from + int(math.Ceil(secs*1000))
	}
	end := off(b.SpawnMs, b.X, b.Y, b.VX, b.VY)
	if flipAt > 0 && b.SpawnMs < flipAt && end > flipAt && b.VY < 0 {
		x, y := b.PosAt(flipAt)
		if y > 1-b.Size/BoardAspect/2 {
			return flipAt, false
		}
		end = off(flipAt, x, y, 0, -b.VY)
	}
	if end >= c.EndMs {
		return c.EndMs, false
	}
	return end, true
}

func bubbleID(seed []byte, i int) string {
	mac := hmac.New(sha256.New, seed)
	mac.Write(binary.BigEndian.AppendUint32([]byte{'b'}, uint32(i))) // #nosec G115 -- i is a small bubble index
	return hex.EncodeToString(mac.Sum(nil)[:bubbleIDBytes])
}

// Card returns the card a bubble belongs to.
func (s *Schedule) Card(b Bubble) *Card { return &s.Set.Cards[b.Card] }

// Bubble looks a bubble up by its opaque ID.
func (s *Schedule) Bubble(id string) (Bubble, bool) {
	i, ok := s.byID[id]
	if !ok {
		return Bubble{}, false
	}
	return s.Bubbles[i], true
}

// Visible returns the bubbles still on the board at t or entering up to horizon, in spawn order.
func (s *Schedule) Visible(t, horizon int) []Bubble {
	var out []Bubble
	for _, b := range s.Bubbles {
		if b.SpawnMs > horizon {
			break
		}
		if b.EndMs >= t {
			out = append(out, b)
		}
	}
	return out
}

// Verdict is how a tap on a bubble is judged.
type Verdict int

const (
	VerdictWrong   Verdict = iota
	VerdictRight           // counts
	VerdictNoCount         // right bubble, but on the wrong side of (or on) the moving line: nothing happens
)

// Judge decides a tap on b at run time t, `step` right taps into the card (beat cards).
func (s *Schedule) Judge(b Bubble, t, step int, r GameRules) Verdict {
	c := s.Card(b)
	if b.Sticker == StickerLollaCan && dropsCans(c) {
		return VerdictRight // a bonus can always counts, wherever it is
	}
	x, y := b.PosAt(t)
	if !cardRules[c.Kind].right(c, b.Sticker, LaneOf(x), step) {
		return VerdictWrong
	}
	if m, ok := c.Mod(ModLine); ok {
		ly := LineY(c, m, r, t)
		if math.Abs(y-ly) < r.LineDeadZone || m.Above != (y < ly) {
			return VerdictNoCount
		}
	}
	return VerdictRight
}

// RightWhenLeaving reports whether a bubble floating off was one the player should have tapped (a miss).
func (s *Schedule) RightWhenLeaving(b Bubble, step int) bool {
	c := s.Card(b)
	if b.Sticker == StickerLollaCan && dropsCans(c) {
		return false // a bonus can is a chance, never a miss
	}
	x, _ := b.PosAt(b.EndMs)
	return cardRules[c.Kind].right(c, b.Sticker, LaneOf(x), step)
}
