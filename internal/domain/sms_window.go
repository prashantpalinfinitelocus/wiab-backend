package domain

import "time"

// SendWindow is the part of each IST day in which a kind of SMS may be delivered. India's DLT rules let operators
// deliver promotional SMS (the referral invite and reminder templates) only from 9 AM to 9 PM IST; outside it they
// reject the message (Infobip: EC_INVALID_PROMO_TIME).
type SendWindow struct {
	From, To time.Duration // since IST midnight; From < To
}

// PromoSMSWindow is the TRAI window for promotional SMS.
var PromoSMSWindow = SendWindow{From: 9 * time.Hour, To: 21 * time.Hour}

// NextSend says when an SMS asked for at now can go out: now itself inside the window (later is false), else the next
// opening, 9 AM IST today before it or tomorrow after it (later is true).
func (w SendWindow) NextSend(now time.Time) (at time.Time, later bool) {
	day := StartOfISTDay(now)
	since := now.Sub(day)
	switch {
	case since < w.From:
		return day.Add(w.From), true
	case since >= w.To:
		return day.AddDate(0, 0, 1).Add(w.From), true
	default:
		return now, false
	}
}
