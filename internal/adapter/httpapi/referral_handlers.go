package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// ---- referrals

func (h handlers) referrals(c *gin.Context) {
	o, err := h.s.Referrals.Overview(c.Request.Context(), userID(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.Referrals{
		Code: o.Code.String(), DailyLimit: domain.ReferralDailyLimit, LeftToday: o.LeftToday,
		RewardPoints: domain.ReferralRewardPoints, UnseenAccepted: o.UnseenAccepted,
		Invite:    dto.AppliedInvite{Applied: o.Invite.Applied, Code: o.Invite.Code.String()},
		Referrals: mapSlice(o.Referrals, referralDTO),
	})
}

func (h handlers) refer(c *gin.Context) {
	var req dto.ReferRequest
	if !bind(c, &req) {
		return
	}
	res, err := h.s.Referrals.Refer(c.Request.Context(), userID(c), req.Mobile, req.CaptchaToken, middleware.ClientIP(c))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.ReferResult{Code: res.Code.String(), SMSSent: res.SMSSent, SMSScheduledAt: res.SMSScheduledAt, LeftToday: res.LeftToday,
		Referral: referralDTO(res.Referral)})
}

func (h handlers) remind(c *gin.Context) {
	res, err := h.s.Referrals.Remind(c.Request.Context(), userID(c), c.Param("id"))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.RemindResult{SMSSent: res.SMSSent, SMSScheduledAt: res.SMSScheduledAt, Referral: referralDTO(res.Referral)})
}

func (h handlers) applyInvite(c *gin.Context) {
	var req dto.ApplyInviteRequest
	if !bind(c, &req) {
		return
	}
	if err := h.s.Referrals.Apply(c.Request.Context(), userID(c), req.Code); err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.Applied{Applied: true})
}

func (h handlers) referralsSeen(c *gin.Context) {
	if err := h.s.Referrals.MarkSeen(c.Request.Context(), userID(c)); err != nil {
		fail(c, err)
		return
	}
	ok(c, dto.OK{OK: true})
}

func referralDTO(v app.ReferralView) dto.Referral {
	r := v.Referral
	return dto.Referral{ID: r.ID, Mobile: r.Mobile.MaskedIntl(), ReferredAt: r.ReferredAt, Status: string(r.Status),
		Points: r.Points, RemindersSent: r.RemindersSent, CanRemind: v.CanRemind}
}
