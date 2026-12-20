package httpapi

import (
	"math"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func userDTO(u domain.User) dto.User {
	prefs := u.Preferences
	if prefs == nil {
		prefs = map[string]string{}
	}
	return dto.User{ID: u.ID, Mobile: u.Mobile.String(), Name: u.Name, Email: u.Email, Avatar: u.Avatar, City: u.City,
		Address1: u.Address.Line1, Address2: u.Address.Line2, Landmark: u.Address.Landmark, Pincode: u.Address.Pincode, State: u.Address.State,
		DateOfBirth: u.DateOfBirth, Gender: u.Gender, Preferences: prefs, ProfileCompleted: u.ProfileCompleted}
}

func sessionDTO(s *app.Session) dto.Session {
	return dto.Session{AccessToken: s.AccessToken, AccessExpiresAt: s.AccessExpiresAt, RefreshToken: s.RefreshToken,
		RefreshExpiresAt: s.RefreshExpiresAt, IsNewUser: s.IsNewUser, User: userDTO(s.User)}
}

func stickers(in []domain.Sticker) []string {
	return mapSlice(in, func(s domain.Sticker) string { return string(s) })
}

func cardDTO(c domain.Card) dto.Card {
	return dto.Card{
		Index: c.Index, Kind: string(c.Kind), Sticker: string(c.Sticker), Lanes: c.Lanes, Pattern: stickers(c.Pattern),
		Leave: stickers(c.Leave), Tutorial: c.Tutorial, ShowMs: c.ShowMs, PlayMs: c.PlayMs, EndMs: c.EndMs,
		Mods: mapSlice(c.Mods, func(m domain.Modifier) dto.Modifier {
			return dto.Modifier{Kind: string(m.Kind), Above: m.Above, Lanes: m.Lanes}
		}),
	}
}

func gameConfigDTO(r domain.GameRules) dto.GameConfig {
	return dto.GameConfig{
		DurationMs: r.RunLength(), CardCount: domain.CardCount, Lives: r.Lives, MissesPerLife: r.MissesPerLife,
		MaxPauses: r.MaxPauses, SyncIntervalMs: syncIntervalMs, Stickers: stickers(domain.RuleStickers),
		BonusPoints: r.Scoring.BonusHit, StreakEvery: r.Scoring.StreakEvery, SwitchEveryMs: int(r.ModSwitchEvery / time.Millisecond),
		LineFrom: r.LineFrom, LineTo: r.LineTo, LineDeadZone: r.LineDeadZone, RunPoints: r.RunPoints,
		HitBase: r.Scoring.HitBase, PerStreak: r.Scoring.PerStreak, HitCap: r.Scoring.HitCap,
	}
}

// syncIntervalMs is how often the client syncs while playing; well inside the reveal lookahead.
const syncIntervalMs = 400

func gameStateDTO(v *app.GameView, r domain.GameRules) dto.GameState {
	g := v.Session
	out := dto.GameState{
		ID: g.ID, Status: string(g.Status), EndReason: string(g.EndReason), Seq: g.LastSeq, StartsInMs: v.StartsIn, ElapsedMs: v.ElapsedMs,
		RemainingMs: v.Remaining, SettledMs: g.SettledMs, Score: g.Score, Lives: g.Lives, Streak: g.Streak,
		PausesLeft: max(r.MaxPauses-g.Pauses, 0), DurationMs: v.Schedule.Set.DurationMs, CardIndex: v.Card.Index,
		Cards: mapSlice(v.Cards, cardDTO), Rejected: v.Rejected,
		Bubbles: mapSlice(v.Visible, func(b domain.Bubble) dto.Bubble {
			return dto.Bubble{ID: b.ID, Sticker: string(b.Sticker), Card: b.Card, Size: round4(b.Size), SpawnMs: b.SpawnMs,
				EndMs: b.EndMs, X: round4(b.X), Y: round4(b.Y), VX: round4(b.VX), VY: round4(b.VY), FlipMs: b.FlipMs, Escapes: b.Escapes}
		}),
		Events: mapSlice(v.Events, func(e domain.GameEvent) dto.GameEvent {
			return dto.GameEvent{Kind: string(e.Kind), BubbleID: e.BubbleID, AtMs: e.AtMs, Points: e.Points, Streak: e.Streak, Card: e.Card}
		}),
	}
	if v.Cards != nil { // sent with the cards on start and reload, not on every sync
		out.Music = musicDTO(v.Music)
	}
	if v.Result != nil {
		out.Result = &dto.GameResult{Score: g.Score, BestToday: v.Result.BestToday, PointsAwarded: v.Result.PointsAwarded,
			DailyRank: v.Result.DailyRank, BestStreak: g.BestStreak, Hits: g.Hits, Flagged: g.Flagged,
			CardsReached: g.CardsReached(v.Schedule), CardCount: len(v.Schedule.Set.Cards), PlayedMs: g.PlayedMs,
			LostOn: nonNil(g.LostOn), CardHits: nonNil(g.CardHits)}
	}
	return out
}

func nonNil(v []int) []int {
	if v == nil {
		return []int{}
	}
	return v
}

// round4 trims positions and speeds for the wire. The server judges with the exact values; four places is
// well under a pixel.
func round4(f float64) float64 { return math.Round(f*10000) / 10000 }

func musicDTO(p *domain.MusicPlan) *dto.Music {
	if p == nil {
		return nil
	}
	out := &dto.Music{ID: p.ID, Parts: make([]dto.MusicPart, 0, len(p.Parts))}
	for _, pt := range p.Parts {
		t := pt.Track
		out.Parts = append(out.Parts, dto.MusicPart{FromMs: pt.FromMs, Card: pt.Card, Track: dto.MusicTrack{
			ID: t.ID, File: t.File, BPM: t.BPM, FirstBeatS: t.FirstBeatS, LoopStartS: t.LoopStartS, LoopEndS: t.LoopEndS, KeyOffset: t.KeyOffset,
		}})
	}
	return out
}
