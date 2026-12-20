package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"
)

// Fresh Tap backing music (fresh-tap-music-rules v0.1). A run plays a sequence of one to three library tracks, one
// per part of the run; the next part starts in the first card pause at or after its switch point (2:00, 3:30), and
// the day's sequence is the same for every player, like the day's card set. Tracks and sequences are data (see
// internal/content/music); nothing about a track is fixed in code.

// MusicSwitchPoints are the run times parts may start at: the first at 0:00, the second at 2:00 (speed reaches
// 3.2x and cards carry two modifiers) and the third at 3:30, a final lift (rules PT-1, PT-2, SQ-1).
var MusicSwitchPoints = []int{0, 120_000, 210_000}

// Key offsets move the melody into a track's key, within this range (rules TD-7).
const (
	MinKeyOffset = -6
	MaxKeyOffset = 5
)

// musicRotationEpoch is day 0 of the daily rotation; the day's sequence is the active list at (days since) mod n.
var musicRotationEpoch = time.Date(2026, 12, 1, 0, 0, 0, 0, IST)

// MusicTrack is one library track and what the game needs to play it (rules TD-1 to TD-9).
type MusicTrack struct {
	ID         string
	File       string
	BPM        float64
	FirstBeatS float64 // the first downbeat in the file
	LoopStartS float64 // the bar-aligned stretch that repeats if a part outlasts the track
	LoopEndS   float64
	Key        string
	KeyOffset  int // semitones that move the melody into the track's key
	HasVocals  bool
	LicenceRef string
}

// MusicPart is one stretch of a run and the track it plays.
type MusicPart struct {
	Track  string // MusicTrack.ID
	FromMs int    // one of MusicSwitchPoints
}

// MusicSequence is the list of parts for one run (rules SQ-1 to SQ-3).
type MusicSequence struct {
	ID     string
	Name   string
	Active bool // inactive sequences stay stored but are never the day's pick
	Parts  []MusicPart
}

// MusicCatalog is every track and sequence the game knows.
type MusicCatalog struct {
	Tracks    map[string]MusicTrack
	Sequences []MusicSequence
}

// Validate checks the catalog against the rules, so a bad data edit fails at start-up instead of mid-run.
func (c MusicCatalog) Validate() error {
	for id, t := range c.Tracks {
		switch {
		case t.ID != id || t.File == "":
			return fmt.Errorf("music track %q: id and file are required", id)
		case t.BPM <= 0:
			return fmt.Errorf("music track %q: bpm must be positive", id)
		case t.FirstBeatS < 0 || t.LoopStartS < t.FirstBeatS || t.LoopEndS <= t.LoopStartS:
			return fmt.Errorf("music track %q: needs 0 <= first_beat_s <= loop_start_s < loop_end_s", id)
		case t.KeyOffset < MinKeyOffset || t.KeyOffset > MaxKeyOffset:
			return fmt.Errorf("music track %q: key_offset must be between %d and %d", id, MinKeyOffset, MaxKeyOffset)
		}
	}
	seen := map[string]bool{}
	active := 0
	for _, s := range c.Sequences {
		if s.ID == "" || seen[s.ID] {
			return fmt.Errorf("music sequence %q: ids must be set and unique", s.ID)
		}
		seen[s.ID] = true
		if len(s.Parts) == 0 || len(s.Parts) > len(MusicSwitchPoints) {
			return fmt.Errorf("music sequence %s: needs 1 to %d parts", s.ID, len(MusicSwitchPoints))
		}
		for i, p := range s.Parts {
			if p.FromMs != MusicSwitchPoints[i] {
				return fmt.Errorf("music sequence %s: part %d must start at %dms", s.ID, i+1, MusicSwitchPoints[i])
			}
			if _, ok := c.Tracks[p.Track]; !ok {
				return fmt.Errorf("music sequence %s: unknown track %q", s.ID, p.Track)
			}
			if i > 0 && s.Parts[i-1].Track == p.Track {
				return fmt.Errorf("music sequence %s: parts %d and %d use the same track", s.ID, i, i+1)
			}
		}
		if s.Active {
			active++
		}
	}
	if len(c.Sequences) > 0 && active == 0 {
		return fmt.Errorf("music: no active sequence")
	}
	return nil
}

// Active is the sequences in the daily choice, in catalog order.
func (c MusicCatalog) Active() []MusicSequence {
	var out []MusicSequence
	for _, s := range c.Sequences {
		if s.Active {
			out = append(out, s)
		}
	}
	return out
}

// ForDay is the IST day's sequence: the active list in a set rotation, so with n active sequences none repeats
// within n days, and never within 7 while 7 or more are active (rules DS-1, DS-2).
func (c MusicCatalog) ForDay(day string) (MusicSequence, bool) {
	active := c.Active()
	if len(active) == 0 {
		return MusicSequence{}, false
	}
	d, err := time.ParseInLocation(time.DateOnly, day, IST)
	if err != nil {
		return active[0], true
	}
	n := int(d.Sub(musicRotationEpoch).Hours() / 24)
	return active[((n%len(active))+len(active))%len(active)], true
}

// ForRun is one run's sequence, picked from the active list by the run's secret seed, so playing again brings other
// music the way it brings other cards (game feedback of 16 Dec: every run should not sound the same). The lobby
// still preloads the day's pick; a run whose first track differs loads it as play starts (rules FL-3).
func (c MusicCatalog) ForRun(runSeed []byte) (MusicSequence, bool) {
	active := c.Active()
	if len(active) == 0 {
		return MusicSequence{}, false
	}
	mac := hmac.New(sha256.New, runSeed)
	mac.Write([]byte("fresh-tap:music"))
	return active[binary.BigEndian.Uint64(mac.Sum(nil))%uint64(len(active))], true
}

// Sequence looks a sequence up by ID, active or not (a stored run keeps the music it started with).
func (c MusicCatalog) Sequence(id string) (MusicSequence, bool) {
	for _, s := range c.Sequences {
		if s.ID == id {
			return s, true
		}
	}
	return MusicSequence{}, false
}

// PlannedPart is a part with its track and the card whose pause it starts in.
type PlannedPart struct {
	Track  MusicTrack
	FromMs int
	Card   int // the first card whose pause starts at or after FromMs; -1 if the set ends before it
}

// MusicPlan is a sequence laid over a card set: what the client loads and when it switches.
type MusicPlan struct {
	ID    string
	Name  string
	Parts []PlannedPart
}

// Plan lays a sequence over the day's cards. A part switches in the first card pause that starts at or after its
// switch point, never during play (rules PT-4); a part due after the last card never plays (PT-5).
func (c MusicCatalog) Plan(seq MusicSequence, set *CardSet) MusicPlan {
	plan := MusicPlan{ID: seq.ID, Name: seq.Name}
	for i, p := range seq.Parts {
		card := -1
		if i == 0 {
			card = 0
		} else {
			for _, cd := range set.Cards {
				if cd.ShowMs >= p.FromMs {
					card = cd.Index
					break
				}
			}
		}
		plan.Parts = append(plan.Parts, PlannedPart{Track: c.Tracks[p.Track], FromMs: p.FromMs, Card: card})
	}
	return plan
}
