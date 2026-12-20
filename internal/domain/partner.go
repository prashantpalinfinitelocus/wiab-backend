package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// PartnerID names a partner site a signed-in player can hop to without logging in again (single sign-on).
type PartnerID string

// PartnerJIAB is Sprite Joke in a Bottle.
const PartnerJIAB PartnerID = "jiab"

// Partner names are bounded by what partners accept; a name too short to send is replaced by the fallback.
const (
	PartnerNameMinRunes = 2
	PartnerNameMaxRunes = 255
	PartnerFallbackName = "Sprite Fan"
)

// Each partner login mints a one-time token on the partner's side, so a player gets a handful per minute.
const (
	PartnerSSOPerUserLimit  = 10
	PartnerSSOPerUserWindow = time.Minute
)

const (
	CodePartnerUnknown     Code = "PARTNER_UNKNOWN"
	CodePartnerSSOOff      Code = "PARTNER_SSO_OFF"
	CodePartnerUnavailable Code = "PARTNER_UNAVAILABLE"
)

var (
	ErrPartnerUnknown     = newError(KindNotFound, CodePartnerUnknown, "Unknown partner")
	ErrPartnerSSOOff      = newError(KindUnavailable, CodePartnerSSOOff, "Signing in to this partner is not available right now")
	ErrPartnerUnavailable = newError(KindBadGateway, CodePartnerUnavailable, "The partner site could not be reached, please try again")
	ErrPartnerRateLimited = RateLimited(CodeTooManyRequests, "Too many requests, please try again in a minute")
)

// PartnerDisplayName is the name sent to a partner: trimmed, at most PartnerNameMaxRunes, and the fallback when
// it is shorter than PartnerNameMinRunes.
func PartnerDisplayName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) < PartnerNameMinRunes {
		return PartnerFallbackName
	}
	if utf8.RuneCountInString(name) > PartnerNameMaxRunes {
		name = strings.TrimSpace(string([]rune(name)[:PartnerNameMaxRunes]))
	}
	return name
}
