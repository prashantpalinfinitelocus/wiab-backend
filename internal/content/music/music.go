// Package music holds the Fresh Tap music catalog as data: the library tracks the game can play and the sequences
// that join them into a run's soundtrack. Edit catalog.json to add a track or sequence; no code changes.
package music

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

//go:embed catalog.json
var catalogJSON []byte

type trackJSON struct {
	ID         string  `json:"id"`
	File       string  `json:"file"`
	BPM        float64 `json:"bpm"`
	FirstBeatS float64 `json:"first_beat_s"`
	LoopStartS float64 `json:"loop_start_s"`
	LoopEndS   float64 `json:"loop_end_s"`
	Key        string  `json:"key"`
	KeyOffset  int     `json:"key_offset"`
	HasVocals  bool    `json:"has_vocals"`
	LicenceRef string  `json:"licence_ref"`
}

type partJSON struct {
	Track string `json:"track"`
	From  string `json:"from"` // m:ss into the run
}

type sequenceJSON struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Active bool       `json:"active"`
	Parts  []partJSON `json:"parts"`
}

type catalogFile struct {
	Tracks    []trackJSON    `json:"tracks"`
	Sequences []sequenceJSON `json:"sequences"`
}

// Catalog parses and validates the embedded catalog.
func Catalog() (domain.MusicCatalog, error) {
	return Parse(catalogJSON)
}

// Parse reads a catalog document and checks it against the music rules.
func Parse(data []byte) (domain.MusicCatalog, error) {
	var f catalogFile
	if err := json.Unmarshal(data, &f); err != nil {
		return domain.MusicCatalog{}, fmt.Errorf("music catalog: %w", err)
	}
	c := domain.MusicCatalog{Tracks: make(map[string]domain.MusicTrack, len(f.Tracks))}
	for _, t := range f.Tracks {
		if _, dup := c.Tracks[t.ID]; dup {
			return domain.MusicCatalog{}, fmt.Errorf("music catalog: track %q listed twice", t.ID)
		}
		c.Tracks[t.ID] = domain.MusicTrack{ID: t.ID, File: t.File, BPM: t.BPM, FirstBeatS: t.FirstBeatS, LoopStartS: t.LoopStartS,
			LoopEndS: t.LoopEndS, Key: t.Key, KeyOffset: t.KeyOffset, HasVocals: t.HasVocals, LicenceRef: t.LicenceRef}
	}
	for _, s := range f.Sequences {
		seq := domain.MusicSequence{ID: s.ID, Name: s.Name, Active: s.Active}
		for _, p := range s.Parts {
			ms, err := parseClock(p.From)
			if err != nil {
				return domain.MusicCatalog{}, fmt.Errorf("music catalog: sequence %s: %w", s.ID, err)
			}
			seq.Parts = append(seq.Parts, domain.MusicPart{Track: p.Track, FromMs: ms})
		}
		c.Sequences = append(c.Sequences, seq)
	}
	if err := c.Validate(); err != nil {
		return domain.MusicCatalog{}, fmt.Errorf("music catalog: %w", err)
	}
	return c, nil
}

// parseClock turns "m:ss" into milliseconds.
func parseClock(s string) (int, error) {
	m, sec, ok := strings.Cut(s, ":")
	mi, err1 := strconv.Atoi(m)
	si, err2 := strconv.Atoi(sec)
	if !ok || err1 != nil || err2 != nil || mi < 0 || si < 0 || si > 59 {
		return 0, fmt.Errorf("bad time %q, want m:ss", s)
	}
	return (mi*60 + si) * 1000, nil
}
