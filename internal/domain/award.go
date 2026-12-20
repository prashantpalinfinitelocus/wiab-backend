package domain

import (
	"bytes"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// RewardKind is a prize a player can win (Figma 05 Claim your reward).
type RewardKind string

const (
	RewardLollaPass RewardKind = "lolla_pass"
	RewardMeetGreet RewardKind = "meet_greet"
)

// RewardSpec is what a prize is and how it reaches the winner. Adding a prize is one constant and one entry in
// Rewards; nothing else changes.
type RewardSpec struct {
	Kind  RewardKind
	Title string // as the claim screens name it
	// ETicket prizes are a QR pass shown at the gate or the meet; the rest are posted to the claim address.
	ETicket bool
	// Delivery is the promise shown once claimed.
	Delivery string
	// ClaimWindow is how long the winner has to claim before the prize passes to the next player.
	ClaimWindow time.Duration
}

// claimWindow is the T&C window to claim any prize (LB15, LB16: "within 72 hours").
const claimWindow = 72 * time.Hour

// Rewards is the prize registry.
var Rewards = map[RewardKind]RewardSpec{
	RewardLollaPass: {Kind: RewardLollaPass, Title: "Lollapalooza India 2-day pass", ETicket: true,
		Delivery: "Your Lollapalooza India e-ticket is ready. Show this QR at the gate.", ClaimWindow: claimWindow},
	RewardMeetGreet: {Kind: RewardMeetGreet, Title: "Meet & greet with Sharvari", ETicket: true,
		Delivery: "Your meet & greet pass is ready. Show this QR when you meet Sharvari.", ClaimWindow: claimWindow},
}

// ParseRewardKind reads a prize name.
func ParseRewardKind(s string) (RewardSpec, error) {
	spec, ok := Rewards[RewardKind(strings.TrimSpace(s))]
	if !ok {
		return RewardSpec{}, Validation(CodeInvalidInput, "unknown reward")
	}
	return spec, nil
}

// AwardStatus is where a won prize stands.
type AwardStatus string

const (
	AwardOpen      AwardStatus = "open"      // won, waiting for the claim
	AwardClaimed   AwardStatus = "claimed"   // details in, ticket issued
	AwardForfeited AwardStatus = "forfeited" // the window closed unclaimed; the prize passes to the next player
)

// Award is one prize won by one player.
type Award struct {
	ID         string
	UserID     string
	Kind       RewardKind
	Label      string // why it was won, e.g. "Daily winner, 14 Dec"
	AwardedAt  time.Time
	ClaimBy    time.Time
	ClaimedAt  *time.Time
	TicketCode string // set on claim
	Claim      *ClaimDetails
}

// NewAward opens a prize for a player; the claim window starts now.
func NewAward(id, userID string, spec RewardSpec, label string, now time.Time) *Award {
	return &Award{ID: id, UserID: userID, Kind: spec.Kind, Label: strings.TrimSpace(label), AwardedAt: now, ClaimBy: now.Add(spec.ClaimWindow)}
}

// Spec is the prize's registry entry.
func (a *Award) Spec() RewardSpec { return Rewards[a.Kind] }

// StatusAt is the award's state at now. Forfeit is derived from the clock, so no job has to run for it.
func (a *Award) StatusAt(now time.Time) AwardStatus {
	switch {
	case a.ClaimedAt != nil:
		return AwardClaimed
	case !now.Before(a.ClaimBy):
		return AwardForfeited
	default:
		return AwardOpen
	}
}

// Codes a claim can fail with.
const (
	CodeAwardClaimed   Code = "AWARD_ALREADY_CLAIMED"
	CodeAwardForfeited Code = "AWARD_FORFEITED"
	CodeIDImageInvalid Code = "ID_IMAGE_INVALID"
)

// EnsureClaimable refuses a claim on a prize that is already claimed or whose window has closed.
func (a *Award) EnsureClaimable(now time.Time) error {
	switch a.StatusAt(now) {
	case AwardClaimed:
		return Conflict(CodeAwardClaimed, "this reward is already claimed")
	case AwardForfeited:
		return Conflict(CodeAwardForfeited, "the claim window for this reward has closed")
	}
	return nil
}

// ApplyClaim records the winner's details and issues the ticket.
func (a *Award) ApplyClaim(d ClaimDetails, ticketCode string, now time.Time) error {
	if err := a.EnsureClaimable(now); err != nil {
		return err
	}
	a.Claim, a.TicketCode, a.ClaimedAt = &d, ticketCode, &now
	return nil
}

// ClaimDetails is what a winner sends to receive the prize (Figma C1 to C4).
type ClaimDetails struct {
	Name       string
	Email      string
	Address1   string
	Address2   string
	Landmark   string
	Pincode    string
	City       string
	State      string
	IDFrontKey string // where the government ID images are stored
	IDBackKey  string
	Consent    bool
}

var (
	pincodePattern = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	// claimEmailPattern also wants a dotted domain: a prize is delivered there, so "name@gmail" is a typo, not an address.
	claimEmailPattern = regexp.MustCompile(`^[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}$`)
)

// maxAddressField caps each free-text address field.
const maxAddressField = 120

// Normalize trims every field and validates the lot, field by field in the order the form shows them.
func (d ClaimDetails) Normalize() (ClaimDetails, error) {
	tidy := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	d.Name, d.Address1, d.Address2, d.Landmark = tidy(d.Name), tidy(d.Address1), tidy(d.Address2), tidy(d.Landmark)
	d.City, d.State, d.Pincode = tidy(d.City), tidy(d.State), strings.TrimSpace(d.Pincode)
	d.Email = strings.ToLower(strings.TrimSpace(d.Email))
	if !namePattern.MatchString(d.Name) {
		return d, Validation(CodeInvalidInput, "please enter a valid name")
	}
	if _, err := mail.ParseAddress(d.Email); err != nil || len(d.Email) > 254 || !claimEmailPattern.MatchString(d.Email) {
		return d, Validation(CodeInvalidInput, "invalid email address")
	}
	for _, f := range []struct{ v, name string }{{d.Address1, "address line 1"}, {d.Address2, "address line 2"}} {
		if f.v == "" {
			return d, Validation(CodeInvalidInput, f.name+" is required")
		}
	}
	for _, v := range []string{d.Address1, d.Address2, d.Landmark, d.City, d.State} {
		if len(v) > maxAddressField {
			return d, Validation(CodeInvalidInput, "address fields are limited to 120 characters")
		}
	}
	if !pincodePattern.MatchString(d.Pincode) {
		return d, Validation(CodeInvalidInput, "pin code must be 6 digits")
	}
	if d.City == "" || d.State == "" {
		return d, Validation(CodeInvalidInput, "city and state are required")
	}
	if !d.Consent {
		return d, Validation(CodeInvalidInput, "please accept to continue")
	}
	return d, nil
}

// IDImage limits: the government ID photos (front and back) a claim carries.
const MaxIDImageBytes = 5 << 20

// idImageTypes are the accepted ID photo types, told apart by their opening bytes: the extension each is stored under.
var idImageTypes = []struct {
	ext   string
	match func(b []byte) bool
}{
	{".jpg", func(b []byte) bool { return bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) }},
	{".png", func(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) }},
	{".webp", func(b []byte) bool { return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" }},
}

// IDImageExt is the file extension of an accepted ID photo, by its bytes (never by what the client claims); ok is
// false for anything else.
func IDImageExt(data []byte) (ext string, ok bool) {
	for _, t := range idImageTypes {
		if t.match(data) {
			return t.ext, true
		}
	}
	return "", false
}
