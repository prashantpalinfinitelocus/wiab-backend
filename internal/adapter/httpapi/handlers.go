package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

type handlers struct{ s Services }

// ---- auth

func (h handlers) requestOTP(c *gin.Context) {
	var req dto.OTPRequest
	if !bind(c, &req) {
		return
	}
	if err := h.s.Auth.RequestOTP(c.Request.Context(), req.Mobile, req.CaptchaToken, middleware.ClientIP(c)); err != nil {
		fail(c, err)
		return
	}
	message(c, "OTP sent")
}

func (h handlers) verifyOTP(c *gin.Context) {
	var req dto.OTPVerify
	if !bind(c, &req) {
		return
	}
	s, err := h.s.Auth.VerifyOTP(c.Request.Context(), req.Mobile, req.OTP)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, sessionDTO(s))
}

func (h handlers) refresh(c *gin.Context) {
	var req dto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	s, err := h.s.Auth.Refresh(c.Request.Context(), req.RefreshToken)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, sessionDTO(s))
}

// guestPass lets a visitor play Fresh Tap without logging in (the /game page).
func (h handlers) guestPass(c *gin.Context) {
	p, err := h.s.Auth.GuestPass()
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.GuestPass{AccessToken: p.AccessToken, AccessExpiresAt: p.AccessExpiresAt})
}

func (h handlers) logout(c *gin.Context) {
	var req dto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	if err := h.s.Auth.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		fail(c, err)
		return
	}
	message(c, "logged out")
}

// ---- profile

func (h handlers) me(c *gin.Context) {
	u, err := h.s.Profile.Get(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, userDTO(*u))
}

func (h handlers) signUp(c *gin.Context) {
	var req dto.SignUpRequest
	if !bind(c, &req) {
		return
	}
	u, err := h.s.Profile.SignUp(c.Request.Context(), userID(c), domain.SignUp{
		Name: req.Name, Email: req.Email, Avatar: req.Avatar, AcceptedTerms: req.AcceptedTerms, InviteCode: req.InviteCode,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, userDTO(*u))
}

func (h handlers) updateProfile(c *gin.Context) {
	var req dto.ProfileRequest
	if !bind(c, &req) {
		return
	}
	u, err := h.s.Profile.Update(c.Request.Context(), userID(c), domain.ProfileUpdate{
		Name: req.Name, Email: req.Email, Avatar: req.Avatar, City: req.City,
		Address: domain.Address{Line1: req.Address1, Line2: req.Address2, Landmark: req.Landmark, Pincode: req.Pincode, State: req.State}, DateOfBirth: req.DateOfBirth, Gender: req.Gender,
	})
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, userDTO(*u))
}

func (h handlers) savePreferences(c *gin.Context) {
	var req dto.PreferencesRequest
	if !bind(c, &req) {
		return
	}
	u, err := h.s.Profile.SavePreferences(c.Request.Context(), userID(c), req.Answers)
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, userDTO(*u))
}

// ---- wins and leaderboard

func (h handlers) wins(c *gin.Context) {
	w, err := h.s.Wins.Wins(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.Wins{
		Points: w.Points,
		Tiers: mapSlice(w.Tiers, func(t domain.TierProgress) dto.Tier {
			return dto.Tier{ID: t.Tier.ID, Label: t.Tier.Label, MinPoints: t.Tier.MinPoints, Reached: t.Reached}
		}),
		RecentRuns: mapSlice(w.RecentRuns, func(g *domain.GameSession) dto.RunSummary {
			out := dto.RunSummary{ID: g.ID, Score: g.Score, Points: g.PointsAwarded, EndReason: string(g.EndReason)}
			if g.EndedAt != nil {
				out.EndedAt = *g.EndedAt
			}
			return out
		}),
	})
}

func (h handlers) leaderboard(c *gin.Context) {
	period, err := domain.ParsePeriod(c.Query("period"))
	if err != nil {
		fail(c, err)
		return
	}
	board, err := h.s.Wins.Leaderboard(c.Request.Context(), period, userID(c), c.Query("on"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, h.leaderboardDTO(board, userID(c)))
}

// leaderboardWinners lists the top places of every closed period of one kind, newest first.
func (h handlers) leaderboardWinners(c *gin.Context) {
	period, err := domain.ParsePeriod(c.Query("period"))
	if err != nil {
		fail(c, err)
		return
	}
	boards, err := h.s.Wins.Winners(c.Request.Context(), period)
	if err != nil {
		fail(c, err)
		return
	}
	me := userID(c)
	ok(c, dto.LeaderboardWinners{
		Period: string(period),
		Boards: mapSlice(boards, func(b *app.Leaderboard) dto.Leaderboard { return h.leaderboardDTO(b, me) }),
	})
}

func (h handlers) leaderboardDTO(board *app.Leaderboard, me string) dto.Leaderboard {
	entry := func(e domain.LeaderboardEntry) dto.LeaderboardEntry {
		return dto.LeaderboardEntry{Rank: e.Rank, Name: e.Name, Avatar: e.Avatar, Score: e.BestScore, IsYou: me != "" && e.UserID == me}
	}
	out := dto.Leaderboard{Period: string(board.Period), From: board.Days.From, To: board.Days.To, EndsAt: board.EndsAt, Closed: board.Closed,
		Entries: mapSlice(board.Entries, entry), Prize: "+" + itoa(h.s.Game.Rules().RunPoints) + " pts"}
	if board.You != nil {
		you := entry(*board.You)
		out.You = &you
	}
	return out
}

// ---- game

func (h handlers) gameConfig(c *gin.Context) { ok(c, gameConfigDTO(h.s.Game.Rules())) }

func (h handlers) lobby(c *gin.Context) {
	l, err := h.s.Game.Lobby(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.Lobby{BestToday: l.BestToday, RunsToday: l.RunsToday, RunsPerDay: l.RunsPerDay, Config: gameConfigDTO(h.s.Game.Rules()), Music: musicDTO(l.Music)})
}

func (h handlers) startGame(c *gin.Context) {
	var req dto.GameStartRequest
	if !bind(c, &req) {
		return
	}
	v, err := h.s.Game.Start(c.Request.Context(), middleware.Player(c), req.CaptchaToken, middleware.ClientIP(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, gameStateDTO(v, h.s.Game.Rules()))
}

func (h handlers) syncGame(c *gin.Context) {
	var req dto.GameSyncRequest
	if !bind(c, &req) {
		return
	}
	taps := mapSlice(req.Taps, func(t dto.TapRequest) domain.Tap { return domain.Tap{BubbleID: t.BubbleID, AtMs: t.AtMs} })
	v, err := h.s.Game.Sync(c.Request.Context(), userID(c), c.Param("id"), req.Seq, taps)
	h.gameReply(c, v, err)
}

func (h handlers) pauseGame(c *gin.Context) {
	v, err := h.s.Game.Pause(c.Request.Context(), userID(c), c.Param("id"))
	h.gameReply(c, v, err)
}

func (h handlers) resumeGame(c *gin.Context) {
	v, err := h.s.Game.Resume(c.Request.Context(), userID(c), c.Param("id"))
	h.gameReply(c, v, err)
}

func (h handlers) finishGame(c *gin.Context) {
	v, err := h.s.Game.Finish(c.Request.Context(), userID(c), c.Param("id"))
	h.gameReply(c, v, err)
}

func (h handlers) getGame(c *gin.Context) {
	v, err := h.s.Game.Get(c.Request.Context(), userID(c), c.Param("id"))
	h.gameReply(c, v, err)
}

// gameReply sends the state even with a rule error (say, out of sequence), so the client can resynchronise.
func (h handlers) gameReply(c *gin.Context, v *appGameView, err error) {
	if err != nil {
		de := domain.AsError(err)
		if v != nil && de.Kind != domain.KindInternal {
			c.AbortWithStatusJSON(statusFor(de.Kind), dto.Envelope{
				Data: gameStateDTO(v, h.s.Game.Rules()), Error: &dto.ErrorBody{Code: string(de.Code), Message: de.Message},
			})
			return
		}
		fail(c, err)
		return
	}
	ok(c, gameStateDTO(v, h.s.Game.Rules()))
}
