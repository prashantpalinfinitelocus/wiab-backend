package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- seeded, replayable gameplay layout, not a secret
	"slices"
)

// CardKind is a family of rule card (mechanics section 5).
type CardKind string

const (
	CardSticker  CardKind = "sticker"  // tap the named sticker
	CardLane     CardKind = "lane"     // tap anything in the named lanes
	CardBreather CardKind = "breather" // tap nothing
	CardBeat     CardKind = "beat"     // tap 2-3 stickers in order, then repeat
	CardBonus    CardKind = "bonus"    // tap the Sprite can
)

// ModKind is a modifier: it changes how the board behaves, never the rule (mechanics section 6).
type ModKind string

const (
	ModGravity  ModKind = "gravity"  // bubbles rise, then fall from halfway through the card
	ModPairs    ModKind = "pairs"    // two at once
	ModClusters ModKind = "clusters" // three at once
	ModFull     ModKind = "full"     // twice as many bubbles
	ModLine     ModKind = "line"     // only taps above / below a drifting line count
	ModSweep    ModKind = "sweep"    // bubbles cross sideways, switching direction every 5 s
	ModUneven   ModKind = "uneven"   // one busy lane, moving every 5 s (a decoy lane on lane cards)
)

var allMods = []ModKind{ModGravity, ModPairs, ModClusters, ModFull, ModLine, ModSweep, ModUneven}

// crowdMods add bubbles; only one may be on a card.
var crowdMods = []ModKind{ModPairs, ModClusters, ModFull}

// Modifier is one modifier on a card, with what it needs to behave the same for everyone.
type Modifier struct {
	Kind  ModKind
	Above bool  // line: taps count above (true) or below the line
	Lanes []int // uneven: the busy lane for each 5 s stretch, in turn
}

// Card is one rule card of the run. Times are run time in ms; the board is frozen from ShowMs to PlayMs.
type Card struct {
	Index    int
	Kind     CardKind
	Sticker  Sticker   // sticker and bonus cards: the one to tap
	Lanes    []int     // lane cards: the lanes that count (0 = left)
	Pattern  []Sticker // beat cards: the order to tap
	Leave    []Sticker // stickers the card shows as "leave"
	Tutorial bool      // the lane learning round: a longer pause that explains lanes, and no modifier
	Mods     []Modifier
	ShowMs   int
	PlayMs   int
	EndMs    int
}

func (c *Card) Mod(k ModKind) (Modifier, bool) {
	for _, m := range c.Mods {
		if m.Kind == k {
			return m, true
		}
	}
	return Modifier{}, false
}

func (c *Card) Has(k ModKind) bool { _, ok := c.Mod(k); return ok }

// Crowd is how many bubbles come at once on this card (pairs 2, clusters 3, else 1).
func (c *Card) Crowd() int {
	switch {
	case c.Has(ModPairs):
		return 2
	case c.Has(ModClusters):
		return 3
	}
	return 1
}

func (c *Card) crowded() bool { return slices.ContainsFunc(crowdMods, c.Has) }

// cardRule is how one kind of card decides a right bubble and what floats during it. Adding a card kind is one
// type and one registration in cardRules.
type cardRule interface {
	// pool is the bag one bubble's sticker is drawn from.
	pool(rng *rand.Rand, c *Card) []Sticker
	// right reports whether bubble sticker s in lane `lane` is right, `step` taps into a beat.
	right(c *Card, s Sticker, lane, step int) bool
	// rightShare is roughly the share of bubbles that are right, used to cap right bubbles a second.
	rightShare(c *Card, steer float64) float64
}

var cardRules = map[CardKind]cardRule{
	CardSticker: stickerCard{}, CardLane: laneCard{}, CardBreather: breatherCard{}, CardBeat: beatCard{}, CardBonus: bonusCard{},
}

type stickerCard struct{}

func (stickerCard) pool(rng *rand.Rand, c *Card) []Sticker {
	return append([]Sticker{c.Sticker, c.Sticker}, pick(rng, without(RuleStickers, c.Sticker), 4)...)
}
func (stickerCard) right(c *Card, s Sticker, _, _ int) bool { return s == c.Sticker }
func (stickerCard) rightShare(*Card, float64) float64       { return 1.0 / 3 }

type laneCard struct{}

func (laneCard) pool(rng *rand.Rand, _ *Card) []Sticker     { return pick(rng, RuleStickers, 5) }
func (laneCard) right(c *Card, _ Sticker, lane, _ int) bool { return slices.Contains(c.Lanes, lane) }
func (laneCard) rightShare(c *Card, steer float64) float64 {
	return steer + (1-steer)*float64(len(c.Lanes))/LaneCount
}

type breatherCard struct{}

func (breatherCard) pool(rng *rand.Rand, _ *Card) []Sticker { return pick(rng, RuleStickers, 5) }
func (breatherCard) right(*Card, Sticker, int, int) bool    { return false }
func (breatherCard) rightShare(*Card, float64) float64      { return 0 }

type beatCard struct{}

func (beatCard) pool(rng *rand.Rand, c *Card) []Sticker {
	return append(slices.Clone(c.Pattern), pick(rng, RuleStickers, 3)...)
}
func (beatCard) right(c *Card, s Sticker, _, step int) bool {
	return s == c.Pattern[step%len(c.Pattern)]
}
func (beatCard) rightShare(*Card, float64) float64 { return 0.25 }

type bonusCard struct{}

func (bonusCard) pool(rng *rand.Rand, _ *Card) []Sticker {
	return append([]Sticker{StickerLollaCan, StickerLollaCan}, pick(rng, RuleStickers, 3)...)
}
func (bonusCard) right(_ *Card, s Sticker, _, _ int) bool { return s == StickerLollaCan }
func (bonusCard) rightShare(*Card, float64) float64       { return 0.4 }

// LaneCount is the number of lanes across the board.
const LaneCount = 4

// laneSets are the four lane cards: left, right, middle, outer.
var laneSets = [][]int{{0}, {3}, {1, 2}, {0, 3}}

// LearningRounds open every run in this order: tap one sticker, tap a lane, then tap a sticker only on one side of
// the moving line (feedback of 17 Dec: a practice round for the line before it turns up in the chaos rounds).
var LearningRounds = []CardKind{CardSticker, CardLane, CardSticker}

// learningMods is the one modifier a learning round teaches, by its place in the run; the others have none.
var learningMods = map[int]ModKind{2: ModLine}

// ChaosRounds are the kinds dealt after the learning rounds, in a fresh order every run, each with two modifiers.
// Six sticker cards, not seven, since the line practice round joined the learning rounds: a run stays 17 cards.
var ChaosRounds = []CardKind{
	CardSticker, CardSticker, CardSticker, CardSticker, CardSticker, CardSticker,
	CardLane, CardLane, CardLane, CardBreather, CardBreather, CardBeat, CardBeat, CardBonus,
}

// CardCount is how many cards a run has.
var CardCount = len(LearningRounds) + len(ChaosRounds)

// chaosMods is how many modifiers each card after the learning rounds carries.
const chaosMods = 2

// CardSet is one run's cards.
type CardSet struct {
	Cards      []Card
	DurationMs int
}

// DaySeed is a seed keyed to an IST day and a server secret, so a coming day's value can't be worked out ahead
// (risks brief H-6, H-11). It deals the lobby's sample set, used only to lay out the day's music.
func DaySeed(secret []byte, day string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("fresh-tap:" + day))
	return mac.Sum(nil)
}

// RunCardSeed is the seed of one run's cards, from the run's secret seed: every run deals a new set, so playing
// again never repeats the same rounds.
func RunCardSeed(runSeed []byte) []byte {
	mac := hmac.New(sha256.New, runSeed)
	mac.Write([]byte("fresh-tap:cards"))
	return mac.Sum(nil)
}

// dealOrder is the run's card kinds: the learning rounds, then the chaos rounds shuffled so that no two breathers,
// beats or lane cards come back to back.
func dealOrder(rng *rand.Rand) []CardKind {
	for {
		chaos := shuffled(rng, ChaosRounds)
		ok := true
		prev := LearningRounds[len(LearningRounds)-1]
		for _, k := range chaos {
			if k == prev && k != CardSticker {
				ok = false
				break
			}
			prev = k
		}
		if ok {
			return append(slices.Clone(LearningRounds), chaos...)
		}
	}
}

// BuildCardSet deals a run's cards from its seed.
func BuildCardSet(seed []byte, r GameRules) *CardSet {
	rng := rand.New(rand.NewChaCha8(sha256.Sum256(seed))) // #nosec G404 -- deterministic deal replayed from the run's seed, not a secret // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used
	stickers, lanes := shuffled(rng, RuleStickers), shuffled(rng, laneSets)
	order := dealOrder(rng)
	cards := make([]Card, len(order))
	at := ms(r.StartDelay)
	var prevSticker Sticker
	for i, kind := range order {
		c := Card{Index: i, Kind: kind}
		switch kind {
		case CardSticker:
			if len(stickers) == 0 {
				stickers = shuffled(rng, without(RuleStickers, prevSticker))
			}
			c.Sticker, stickers = stickers[0], stickers[1:]
			prevSticker = c.Sticker
			c.Leave = pick(rng, without(RuleStickers, c.Sticker), 5)
		case CardLane:
			c.Lanes, lanes = lanes[0], lanes[1:]
			c.Tutorial = i < len(LearningRounds)
		case CardBeat:
			c.Pattern = shuffled(rng, RuleStickers)[:2+rng.IntN(2)]
			c.Leave = pick(rng, without(RuleStickers, c.Pattern...), 5)
		case CardBonus:
			c.Sticker = StickerLollaCan
			c.Leave = pick(rng, RuleStickers, 5)
		case CardBreather:
			c.Leave = pick(rng, RuleStickers, 5)
		}
		if k, ok := learningMods[i]; ok {
			c.Mods = []Modifier{newMod(rng, &c, k)}
		}
		c.ShowMs = at
		c.PlayMs = at + r.pauseFor(&c)
		c.EndMs = c.PlayMs + r.playFor(kind)
		at = c.EndMs
		cards[i] = c
	}
	dealMods(rng, cards)
	return &CardSet{Cards: cards, DurationMs: at}
}

// pauseFor is how long a card shows before play: longer for the lane lesson, and for the line practice round and
// the chaos rounds, which carry modifiers to read. It depends only on the card's place, so every run lasts the same.
func (r GameRules) pauseFor(c *Card) int {
	_, teaches := learningMods[c.Index]
	switch {
	case c.Tutorial:
		return ms(r.TutorialPause)
	case teaches, c.Index >= len(LearningRounds):
		return ms(r.ChaosCardPause)
	}
	return ms(r.CardPause)
}

func (r GameRules) playFor(k CardKind) int {
	switch k {
	case CardBreather:
		return ms(r.BreatherPlay)
	case CardBonus:
		return ms(r.BonusPlay)
	}
	return ms(r.RoundPlay)
}

// RunLength is how long a run lasts, in ms. Pauses depend only on a card's place and every run deals the same
// kinds, so it is the same for every run whatever the order.
func (r GameRules) RunLength() int {
	at := ms(r.StartDelay)
	for i, kind := range append(slices.Clone(LearningRounds), ChaosRounds...) {
		c := Card{Index: i, Kind: kind, Tutorial: i < len(LearningRounds) && kind == CardLane}
		at += r.pauseFor(&c) + r.playFor(kind)
	}
	return at
}

// dealMods gives every chaos round two modifiers, any allowed pair, never repeating the previous card's first,
// and makes sure the run has a gravity card (mechanics MP-1 to MP-5).
func dealMods(rng *rand.Rand, cards []Card) {
	var prev []ModKind
	for i := range cards {
		c := &cards[i]
		if i < len(LearningRounds) {
			continue
		}
		for tries := 0; len(c.Mods) < chaosMods && tries < 20; tries++ {
			opts := slices.DeleteFunc(allowedMods(c), func(m ModKind) bool {
				return !fits(c, m) || (len(c.Mods) == 0 && slices.Contains(prev, m))
			})
			if len(opts) == 0 {
				break
			}
			c.Mods = append(c.Mods, newMod(rng, c, opts[rng.IntN(len(opts))]))
		}
		prev = prev[:0]
		for _, m := range c.Mods {
			prev = append(prev, m.Kind)
		}
	}
	if slices.ContainsFunc(cards, func(c Card) bool { return c.Has(ModGravity) }) {
		return
	}
	var eligible []int
	for i := len(LearningRounds); i < len(cards); i++ {
		c := &cards[i]
		if len(c.Mods) > 0 && slices.Contains(allowedMods(c), ModGravity) && !c.Has(ModSweep) {
			eligible = append(eligible, i)
		}
	}
	if len(eligible) > 0 {
		cards[eligible[rng.IntN(len(eligible))]].Mods[0] = Modifier{Kind: ModGravity}
	}
}

func allowedMods(c *Card) []ModKind {
	return slices.DeleteFunc(slices.Clone(allMods), func(m ModKind) bool {
		return (c.Kind == CardLane && m == ModSweep) || (c.Kind == CardBreather && m == ModLine)
	})
}

// fits reports whether m can join the card's modifiers (mechanics MP-4).
func fits(c *Card, m ModKind) bool {
	for _, x := range c.Mods {
		pair := []ModKind{x.Kind, m}
		switch {
		case x.Kind == m,
			slices.Contains(crowdMods, x.Kind) && slices.Contains(crowdMods, m),
			slices.Contains(pair, ModGravity) && slices.Contains(pair, ModSweep),
			slices.Contains(pair, ModSweep) && slices.Contains(pair, ModUneven):
			return false
		}
	}
	return true
}

func newMod(rng *rand.Rand, c *Card, k ModKind) Modifier {
	m := Modifier{Kind: k}
	switch k {
	case ModLine:
		m.Above = rng.IntN(2) == 0
	case ModUneven:
		pool := []int{0, 1, 2, 3}
		if c.Kind == CardLane {
			pool = slices.DeleteFunc(pool, func(l int) bool { return slices.Contains(c.Lanes, l) })
		}
		for len(m.Lanes) < 4 {
			l := pool[rng.IntN(len(pool))]
			if len(pool) > 1 && len(m.Lanes) > 0 && l == m.Lanes[len(m.Lanes)-1] {
				continue
			}
			m.Lanes = append(m.Lanes, l)
		}
	}
	return m
}

// CardAt returns the card showing or in play at run time t (the last card after the end).
func (s *CardSet) CardAt(t int) *Card {
	for i := range s.Cards {
		if t < s.Cards[i].EndMs {
			return &s.Cards[i]
		}
	}
	return &s.Cards[len(s.Cards)-1]
}

// pick is up to n items of in, in random order.
func pick[T any](rng *rand.Rand, in []T, n int) []T {
	out := shuffled(rng, in)
	return out[:min(n, len(out))]
}

func shuffled[T any](rng *rand.Rand, in []T) []T {
	out := slices.Clone(in)
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func without(in []Sticker, drop ...Sticker) []Sticker {
	return slices.DeleteFunc(slices.Clone(in), func(s Sticker) bool { return slices.Contains(drop, s) })
}
