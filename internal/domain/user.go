package domain

import (
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type UserStatus string

const (
	UserActive  UserStatus = "active"
	UserBlocked UserStatus = "blocked"
)

// Avatars are the faces the sign-up picker offers. The client sends the ID; anything else is rejected.
var Avatars = []string{"face-1", "face-2", "face-3", "face-4", "face-5", "face-6", "face-7", "face-8", "face-9", "face-10", "face-11"}

type User struct {
	ID               string
	Mobile           Mobile
	Name             string
	Email            string
	Avatar           string
	City             string
	Address          Address
	DateOfBirth      string // YYYY-MM-DD, optional
	Gender           string
	Preferences      map[string]string
	Status           UserStatus
	TermsAcceptedAt  *time.Time
	ProfileCompleted bool
	LastLoginAt      *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// SignUp is the first-time profile: name, avatar and the terms tick are compulsory, email is optional.
type SignUp struct {
	Name          string
	Email         string
	Avatar        string
	AcceptedTerms bool
	// InviteCode is optional; a non-empty one is applied in the same transaction (see app.ReferralService).
	InviteCode string
}

func (u *User) Complete(s SignUp, now time.Time) error {
	if !s.AcceptedTerms {
		return Validation(CodeTermsRequired, "please accept the terms and privacy policy")
	}
	if err := u.applyIdentity(s.Name, s.Email, s.Avatar); err != nil {
		return err
	}
	u.TermsAcceptedAt = &now
	u.ProfileCompleted = true
	return nil
}

// ProfileUpdate changes the personal details tab. Empty optional fields clear the value.
type ProfileUpdate struct {
	Name, Email, Avatar, City, DateOfBirth, Gender string
	Address                                        Address
}

var genders = []string{"", "male", "female", "other", "prefer_not_to_say"}

func (u *User) UpdateProfile(p ProfileUpdate) error {
	avatar := p.Avatar
	if avatar == "" {
		avatar = u.Avatar
	}
	if err := u.applyIdentity(p.Name, p.Email, avatar); err != nil {
		return err
	}
	city := strings.TrimSpace(p.City)
	if utf8.RuneCountInString(city) > 60 {
		return Validation(CodeInvalidInput, "city must be at most 60 characters")
	}
	if p.DateOfBirth != "" {
		dob, err := time.Parse("2006-01-02", p.DateOfBirth)
		if err != nil || dob.Year() < 1900 || dob.After(time.Now()) {
			return Validation(CodeInvalidInput, "date of birth is not valid")
		}
	}
	gender := strings.ToLower(strings.TrimSpace(p.Gender))
	if !slices.Contains(genders, gender) {
		return Validation(CodeInvalidInput, "gender is not valid")
	}
	address, err := p.Address.Normalize()
	if err != nil {
		return err
	}
	u.City, u.Address, u.DateOfBirth, u.Gender = city, address, p.DateOfBirth, gender
	return nil
}

var namePattern = regexp.MustCompile(`^[\p{L}][\p{L} .'-]{1,49}$`)

func (u *User) applyIdentity(name, email, avatar string) error {
	name = strings.Join(strings.Fields(name), " ")
	if !namePattern.MatchString(name) {
		return Validation(CodeInvalidInput, "enter your full name (letters only, 2 to 50 characters)")
	}
	email = strings.TrimSpace(strings.ToLower(email))
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil || len(email) > 254 {
			return Validation(CodeInvalidInput, "email is not valid")
		}
	}
	if !slices.Contains(Avatars, avatar) {
		return Validation(CodeInvalidInput, "please pick an avatar")
	}
	u.Name, u.Email, u.Avatar = name, email, avatar
	return nil
}

func (u *User) EnsureActive() error {
	if u.Status == UserBlocked {
		return Forbidden(CodeAccountBlocked, "this account has been blocked")
	}
	return nil
}

// EnsureProfile blocks gated actions (playing, the leaderboard) until sign up is done.
func (u *User) EnsureProfile() error {
	if !u.ProfileCompleted {
		return Forbidden(CodeProfileIncomplete, "please finish signing up first")
	}
	return nil
}

// PublicName is how the user appears on the leaderboard: first name and last initial, never the mobile.
func (u *User) PublicName() string { return PublicName(u.Name) }

func PublicName(full string) string {
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return "Player"
	case 1:
		return parts[0]
	}
	last, _ := utf8.DecodeRuneInString(parts[len(parts)-1])
	return parts[0] + " " + string(last) + "."
}

// Mobile is a normalised 10-digit Indian mobile number.
type Mobile string

var mobilePattern = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// ParseMobile accepts 10 digits with an optional +91 / 91 / 0 prefix and spaces or dashes.
func ParseMobile(raw string) (Mobile, error) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)
	switch {
	case len(digits) == 12 && strings.HasPrefix(digits, "91"):
		digits = digits[2:]
	case len(digits) == 11 && strings.HasPrefix(digits, "0"):
		digits = digits[1:]
	}
	if !mobilePattern.MatchString(digits) {
		return "", Validation(CodeInvalidInput, "Please enter a valid 10-digit mobile number")
	}
	return Mobile(digits), nil
}

func (m Mobile) String() string { return string(m) }

// Masked hides the middle digits for logs, e.g. 98XXXXXX10.
func (m Mobile) Masked() string {
	s := string(m)
	if len(s) != 10 {
		return "XXXXXXXXXX"
	}
	return LogSafe(s[:2] + "XXXXXX" + s[8:])
}

// Preferences are the three "Your vibe" questions in Profile (Figma 3805:30339 to 3805:31945), each answered yes or
// no by a button or a swipe. Answers are stable IDs; the frontend owns the wording, so copy edits never break saved
// answers.
type PreferenceQuestion struct {
	ID      string
	Options []string
}

// Vibe answers: swipe right or YES, swipe left or NO.
const (
	VibeYes = "yes"
	VibeNo  = "no"
)

// vibeOptions is the answer set every vibe question shares.
var vibeOptions = []string{VibeYes, VibeNo}

var PreferenceQuestions = []PreferenceQuestion{
	// Next time you grab a cold drink, is Sprite® your first pick?
	{ID: "first_pick", Options: vibeOptions},
	// Do you have a Sprite® at least once a week?
	{ID: "weekly", Options: vibeOptions},
	// Do you love the lemon-lime kick of Sprite®?
	{ID: "lemon_lime", Options: vibeOptions},
}

func ValidatePreferences(answers map[string]string) error {
	if len(answers) == 0 {
		return Validation(CodeInvalidInput, "pick an answer to continue")
	}
	for id, answer := range answers {
		i := slices.IndexFunc(PreferenceQuestions, func(q PreferenceQuestion) bool { return q.ID == id })
		if i < 0 || !slices.Contains(PreferenceQuestions[i].Options, answer) {
			return Validation(CodeInvalidInput, "an answer is not one of the options")
		}
	}
	return nil
}
