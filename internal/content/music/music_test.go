package music

import (
	"testing"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func TestEmbeddedCatalogIsValid(t *testing.T) {
	c, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(c.Active()); n < 7 {
		t.Fatalf("want at least 7 active sequences so none repeats within a week (DS-2), got %d", n)
	}
	for _, id := range []string{"S01", "S02", "S08", "S09", "T01", "T02", "T05"} {
		if s, ok := c.Sequence(id); !ok || !s.Active {
			t.Errorf("rotation sequence %s missing or inactive", id)
		}
	}
	for id, tr := range c.Tracks {
		if tr.HasVocals {
			t.Errorf("track %s has vocals; the game plays instrumentals only (FL-2)", id)
		}
	}
}

func TestNoRepeatWithinAWeek(t *testing.T) {
	c, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 1, 12, 0, 0, 0, domain.IST)
	var ids []string
	for i := range 60 {
		s, _ := c.ForDay(domain.ISTDay(day.AddDate(0, 0, i)))
		ids = append(ids, s.ID)
	}
	for i := range ids {
		for j := i + 1; j < len(ids) && j < i+7; j++ {
			if ids[i] == ids[j] {
				t.Fatalf("sequence %s repeats on days %d and %d", ids[i], i, j)
			}
		}
	}
	// Same day, same sequence for everyone (DS-1).
	a, _ := c.ForDay("2026-12-16")
	b, _ := c.ForDay("2026-12-16")
	if a.ID != b.ID {
		t.Fatal("the day's sequence must be stable")
	}
}

func TestParseRejectsBadData(t *testing.T) {
	cases := map[string]string{
		"unknown track": `{"tracks":[{"id":"a","file":"a.m4a","bpm":100,"first_beat_s":0,"loop_start_s":1,"loop_end_s":9}],
			"sequences":[{"id":"X","active":true,"parts":[{"track":"b","from":"0:00"}]}]}`,
		"bad switch": `{"tracks":[{"id":"a","file":"a.m4a","bpm":100,"first_beat_s":0,"loop_start_s":1,"loop_end_s":9},
			{"id":"b","file":"b.m4a","bpm":100,"first_beat_s":0,"loop_start_s":1,"loop_end_s":9}],
			"sequences":[{"id":"X","active":true,"parts":[{"track":"a","from":"0:00"},{"track":"b","from":"1:30"}]}]}`,
		"key offset": `{"tracks":[{"id":"a","file":"a.m4a","bpm":100,"first_beat_s":0,"loop_start_s":1,"loop_end_s":9,"key_offset":7}],
			"sequences":[{"id":"X","active":true,"parts":[{"track":"a","from":"0:00"}]}]}`,
		"loop order": `{"tracks":[{"id":"a","file":"a.m4a","bpm":100,"first_beat_s":2,"loop_start_s":9,"loop_end_s":3}],
			"sequences":[{"id":"X","active":true,"parts":[{"track":"a","from":"0:00"}]}]}`,
		"none active": `{"tracks":[{"id":"a","file":"a.m4a","bpm":100,"first_beat_s":0,"loop_start_s":1,"loop_end_s":9}],
			"sequences":[{"id":"X","parts":[{"track":"a","from":"0:00"}]}]}`,
	}
	for name, doc := range cases {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestPlanSwitchesInTheFirstPauseAfterEachPoint(t *testing.T) {
	c, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	rules := domain.DefaultGameRules()
	set := domain.BuildCardSet(domain.DaySeed([]byte("k"), "2026-12-16"), rules)
	seq, _ := c.Sequence("T01")
	plan := c.Plan(seq, set)
	if len(plan.Parts) != 3 || plan.Parts[0].Card != 0 {
		t.Fatalf("bad plan %+v", plan)
	}
	for _, p := range plan.Parts[1:] {
		if p.Card < 0 {
			t.Fatalf("part from %d never plays", p.FromMs)
		}
		card := set.Cards[p.Card]
		if card.ShowMs < p.FromMs {
			t.Errorf("part from %d switches in a pause at %d, before its point", p.FromMs, card.ShowMs)
		}
		if p.Card > 0 && set.Cards[p.Card-1].ShowMs >= p.FromMs {
			t.Errorf("part from %d skips an earlier pause", p.FromMs)
		}
	}
}

func TestEveryRunCanPickAnyActiveSequence(t *testing.T) {
	c, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i := range 400 {
		s, ok := c.ForRun([]byte{byte(i), byte(i >> 8), 7})
		if !ok || !s.Active {
			t.Fatalf("run %d: got %+v", i, s)
		}
		seen[s.ID] = true
	}
	if len(seen) != len(c.Active()) {
		t.Fatalf("400 runs reached %d of %d active sequences", len(seen), len(c.Active()))
	}
	for _, id := range []string{"S01", "S02", "S03", "S04", "S05", "S06", "S07", "S08", "S09"} {
		if !seen[id] {
			t.Errorf("sequence %s never played", id)
		}
	}
}
