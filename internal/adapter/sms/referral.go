package sms

import (
	"context"
	"log/slog"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// LogReferralSender writes referral SMS to the log instead of sending them, for development (OTP_PROVIDER=log).
type LogReferralSender struct{}

var _ port.ReferralSMSSender = LogReferralSender{}

func (LogReferralSender) SendInvite(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error {
	slog.InfoContext(ctx, "referral SMS (log sender, not delivered)", "mobile", mobile.Masked(), "send_at", sendAt, "text", text)
	return nil
}

func (LogReferralSender) SendReminder(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error {
	slog.InfoContext(ctx, "referral reminder SMS (log sender, not delivered)", "mobile", mobile.Masked(), "send_at", sendAt, "text", text)
	return nil
}

// InfobipReferralSender sends referral SMS through the same Infobip account as the OTP, each kind under its own DLT
// template.
type InfobipReferralSender struct {
	infobip            *InfobipSender
	inviteTemplateID   string
	reminderTemplateID string
}

var _ port.ReferralSMSSender = (*InfobipReferralSender)(nil)

func NewInfobipReferralSender(infobip *InfobipSender, inviteTemplateID, reminderTemplateID string) *InfobipReferralSender {
	return &InfobipReferralSender{infobip: infobip, inviteTemplateID: inviteTemplateID, reminderTemplateID: reminderTemplateID}
}

func (s *InfobipReferralSender) SendInvite(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error {
	return s.infobip.sendText(ctx, mobile, text, s.inviteTemplateID, sendAt)
}

func (s *InfobipReferralSender) SendReminder(ctx context.Context, mobile domain.Mobile, text string, sendAt time.Time) error {
	return s.infobip.sendText(ctx, mobile, text, s.reminderTemplateID, sendAt)
}
