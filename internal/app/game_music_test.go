package app

import (
	"testing"

	"github.com/Infinite-Locus-Product/wiab-be/internal/content/music"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func TestMusicForKeepsAStoredRunsSequence(t *testing.T) {
	cat, err := music.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	s := NewGameService(nil, nil, nil, nil, nil, domain.DefaultGameRules(), WithDaySecret([]byte("k")), WithMusic(cat))
	day := "2026-12-16"
	want, _ := cat.ForDay(day)
	if p := s.MusicFor(day, "", nil); p == nil || p.ID != want.ID {
		t.Fatalf("lobby plan = %+v, want the day's sequence %s", p, want.ID)
	}
	if p := s.MusicFor(day, "T05", nil); p == nil || p.ID != "T05" || len(p.Parts) != 3 {
		t.Fatalf("a stored run must keep its sequence, got %+v", p)
	}
	if p := NewGameService(nil, nil, nil, nil, nil, domain.DefaultGameRules()).MusicFor(day, "", nil); p != nil {
		t.Fatal("no catalog: no plan")
	}
}
