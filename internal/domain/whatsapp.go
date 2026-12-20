package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// The WhatsApp journey (Infobip) talks to the backend through the partner APIs; these are its rules, shared with
// TU x RJM's journey so the same Infobip set-up can be reused.

// WAStatus is what the journey routes on after a contact, register or link call.
type WAStatus string

const (
	WAStatusNew        WAStatus = "new"        // first message, or a number with no account: welcome, then register
	WAStatusRepeat     WAStatus = "repeat"     // messaged before but has no account: welcome back, then register
	WAStatusRegistered WAStatus = "registered" // has an account: send the Participate Now link
	WAStatusNonIndian  WAStatus = "non_indian" // not a +91 mobile: "Indian numbers only", nothing stored
)

// WAPhase is where the campaign is, which picks the bot's reply.
type WAPhase string

const (
	WAPhaseComingSoon WAPhase = "coming_soon"
	WAPhaseLive       WAPhase = "live"
	WAPhaseOver       WAPhase = "over"
)

// CampaignWindow is the campaign's first day and, optionally, the day after its last (both midnight IST).
type CampaignWindow struct {
	Start time.Time
	End   time.Time // zero: no end yet
}

// PhaseAt is the campaign phase at now.
func (w CampaignWindow) PhaseAt(now time.Time) WAPhase {
	switch {
	case now.Before(w.Start):
		return WAPhaseComingSoon
	case !w.End.IsZero() && !now.Before(w.End):
		return WAPhaseOver
	default:
		return WAPhaseLive
	}
}

// WALanguage is a language the bot copy is written in; anything else is answered in English.
type WALanguage string

const (
	WALangEnglish WALanguage = "en"
	WALangHindi   WALanguage = "hi"
)

var waLanguages = map[WALanguage]bool{WALangEnglish: true, WALangHindi: true}

// ParseWALanguage reads the journey's language: empty is English; an unsupported one is an error, so register can refuse it.
func ParseWALanguage(raw string) (WALanguage, bool) {
	l := WALanguage(strings.ToLower(strings.TrimSpace(raw)))
	if l == "" {
		return WALangEnglish, true
	}
	return l, waLanguages[l]
}

// WAMobileDigits keeps only 0-9 ("+91 98123-45678" -> "919812345678").
func WAMobileDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// Mobile numbers in international format have 8 to 15 digits (E.164); outside that the request itself is wrong.
const (
	waMinMobileDigits = 8
	waMaxMobileDigits = 15
)

// ValidWAMobile is a plausible international number with no letters, as Infobip sends it.
func ValidWAMobile(raw string) bool {
	if strings.IndexFunc(raw, unicode.IsLetter) >= 0 {
		return false
	}
	n := len(WAMobileDigits(raw))
	return n >= waMinMobileDigits && n <= waMaxMobileDigits
}

// IndianWAMobile is the 10-digit Indian mobile in an international number (91 followed by 6-9 and nine digits).
func IndianWAMobile(raw string) (Mobile, bool) {
	d := WAMobileDigits(raw)
	if len(d) != 12 || !strings.HasPrefix(d, "91") {
		return "", false
	}
	m, err := ParseMobile(d)
	return m, err == nil
}

// SourceIDOrganic is the source when the user typed their own message instead of a pre-filled one.
const SourceIDOrganic = "WA-ORGANIC"

var (
	sourceBracket = regexp.MustCompile(`\[([^\[\]]*)\]`)
	sourceValid   = regexp.MustCompile(`^[A-Z0-9-]{2,32}$`)
)

// maxSourceDigits: an ID with more digits than this may be a phone number the user typed, which must not reach the logs or the link.
const maxSourceDigits = 6

// ExtractSourceID is the entry point carried in a pre-filled message (the last well-formed "[WIAB-PACK-01]"), else organic.
func ExtractSourceID(text string) string {
	return LogSafe(extractSourceID(text))
}

func extractSourceID(text string) string {
	groups := sourceBracket.FindAllStringSubmatch(text, -1)
	for i := len(groups) - 1; i >= 0; i-- {
		id := strings.ToUpper(strings.TrimSpace(groups[i][1]))
		if sourceValid.MatchString(id) && countDigits(id) <= maxSourceDigits {
			return id
		}
	}
	return SourceIDOrganic
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

// WAAd is the Click-to-WhatsApp ad a message came from. Fields that don't look like ad values are dropped, never an error.
type WAAd struct {
	CtwaClid, AdID, Campaign string
}

const waAdFieldMax = 128

var waAdField = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

// CleanWAAd keeps each field only when it is a plain token of at most 128 characters.
func CleanWAAd(ctwaClid, adID, campaign string) WAAd {
	clean := func(v string) string {
		v = strings.TrimSpace(v)
		if len(v) > waAdFieldMax || !waAdField.MatchString(v) {
			return ""
		}
		return v
	}
	return WAAd{CtwaClid: clean(ctwaClid), AdID: clean(adID), Campaign: clean(campaign)}
}

// Present is true when the message came from an ad.
func (a WAAd) Present() bool { return a.CtwaClid != "" || a.AdID != "" || a.Campaign != "" }

// CleanWAName is a WhatsApp profile name fit for the profile, or "" when it wouldn't pass the sign-up name rule
// (only emoji, digits or symbols); the site then asks for a name.
func CleanWAName(raw string) string {
	name := strings.Join(strings.Fields(raw), " ")
	if !namePattern.MatchString(name) {
		return ""
	}
	return name
}

// WAContact is one WhatsApp number that messaged the bot.
type WAContact struct {
	Mobile        Mobile
	WAName        string
	FirstSourceID string
	LastSourceID  string
	LastAd        WAAd
	Messages      int
	FirstSeenAt   time.Time
	LastSeenAt    time.Time
}

// LoginLinkTTL is how long a Participate Now link works; it is also single use.
const LoginLinkTTL = 10 * time.Minute

// LoginLinkTokenBytes is the token's entropy. It is hex-encoded: base64url's "-" can form "--", which Cloud Armor's
// SQL injection rules read as a comment and block.
const LoginLinkTokenBytes = 32

// LoginLink is a one-time sign-in issued to the WhatsApp journey for an existing user. Only its hash is stored.
type LoginLink struct {
	TokenHash string
	UserID    string
	ExpiresAt time.Time
	CreatedAt time.Time
}

const (
	CodeLinkInvalid     Code = "LINK_INVALID_OR_USED"
	CodeConsentRequired Code = "CONSENT_REQUIRED"
	CodeInvalidLanguage Code = "INVALID_LANGUAGE"
	CodePhaseNotLive    Code = "PHASE_NOT_LIVE"
)

// WADefaultAvatar is the face a WhatsApp sign-up gets; the player can change it on their profile.
var WADefaultAvatar = Avatars[0]

// CompleteFromWhatsApp finishes sign-up for a user who consented (18+ and terms) in the WhatsApp chat, so the
// Participate Now link signs them straight in, as in TU x RJM. waName fills an empty name (a name the user already
// has is kept; with none they show as "Player"); an empty avatar gets the default. Reports whether anything changed.
func (u *User) CompleteFromWhatsApp(waName string, now time.Time) bool {
	changed := false
	if u.TermsAcceptedAt == nil {
		u.TermsAcceptedAt, changed = &now, true
	}
	if u.Name == "" && waName != "" {
		u.Name, changed = waName, true
	}
	if u.Avatar == "" {
		u.Avatar, changed = WADefaultAvatar, true
	}
	if !u.ProfileCompleted {
		u.ProfileCompleted, changed = true, true
	}
	return changed
}
