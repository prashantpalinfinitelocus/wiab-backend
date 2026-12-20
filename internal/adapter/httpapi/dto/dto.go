// Package dto is the JSON contract of the HTTP API. Nothing here is a domain type, so the wire format is stable.
package dto

import (
	"encoding/json"
	"errors"
	"time"
)

type Envelope struct {
	Success bool       `json:"success"`
	Data    any        `json:"data,omitempty"`
	Error   *ErrorBody `json:"error,omitempty"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Message struct {
	Message string `json:"message"`
}

// ---- auth

type OTPRequest struct {
	Mobile       string `json:"mobile" binding:"required,max=20"`
	CaptchaToken string `json:"captcha_token" binding:"max=4096"`
}

type OTPVerify struct {
	Mobile string `json:"mobile" binding:"required,max=20"`
	OTP    string `json:"otp" binding:"required,len=6,numeric"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=200"`
}

// GuestPass plays Fresh Tap without logging in; it has no refresh token.
type GuestPass struct {
	AccessToken     string    `json:"access_token"`
	AccessExpiresAt time.Time `json:"access_expires_at"`
}

type Session struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	IsNewUser        bool      `json:"is_new_user"`
	User             User      `json:"user"`
}

// ---- profile

type SignUpRequest struct {
	Name          string `json:"name" binding:"required,max=80"`
	Email         string `json:"email" binding:"max=254"`
	Avatar        string `json:"avatar" binding:"required,max=20"`
	AcceptedTerms bool   `json:"accepted_terms"`
	InviteCode    string `json:"invite_code" binding:"max=32"`
}

type ProfileRequest struct {
	Name        string `json:"name" binding:"required,max=80"`
	Email       string `json:"email" binding:"max=254"`
	Avatar      string `json:"avatar" binding:"max=20"`
	City        string `json:"city" binding:"max=60"`
	Address1    string `json:"address1" binding:"max=120"`
	Address2    string `json:"address2" binding:"max=120"`
	Landmark    string `json:"landmark" binding:"max=120"`
	Pincode     string `json:"pincode" binding:"max=6"`
	State       string `json:"state" binding:"max=120"`
	DateOfBirth string `json:"date_of_birth" binding:"max=10"`
	Gender      string `json:"gender" binding:"max=20"`
}

type PreferencesRequest struct {
	Answers map[string]string `json:"answers" binding:"required,max=10"`
}

type User struct {
	ID               string            `json:"id"`
	Mobile           string            `json:"mobile"`
	Name             string            `json:"name"`
	Email            string            `json:"email"`
	Avatar           string            `json:"avatar"`
	City             string            `json:"city"`
	Address1         string            `json:"address1"`
	Address2         string            `json:"address2"`
	Landmark         string            `json:"landmark"`
	Pincode          string            `json:"pincode"`
	State            string            `json:"state"`
	DateOfBirth      string            `json:"date_of_birth"`
	Gender           string            `json:"gender"`
	Preferences      map[string]string `json:"preferences"`
	ProfileCompleted bool              `json:"profile_completed"`
}

// ---- wins and leaderboard

type Tier struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	MinPoints int    `json:"min_points"`
	Reached   bool   `json:"reached"`
}

type RunSummary struct {
	ID        string    `json:"id"`
	Score     int       `json:"score"`
	Points    int       `json:"points"`
	EndedAt   time.Time `json:"ended_at"`
	EndReason string    `json:"end_reason"`
}

type Wins struct {
	Points     int          `json:"points"`
	Tiers      []Tier       `json:"tiers"`
	RecentRuns []RunSummary `json:"recent_runs"`
}

type LeaderboardEntry struct {
	Rank   int    `json:"rank"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Score  int    `json:"score"`
	IsYou  bool   `json:"is_you"`
}

type Leaderboard struct {
	Period  string             `json:"period"`
	From    string             `json:"from"`    // first IST day of the period (YYYY-MM-DD)
	To      string             `json:"to"`      // last IST day of the period
	EndsAt  time.Time          `json:"ends_at"` // when this period's board closes
	Closed  bool               `json:"closed"`  // the period is over and this is its final result
	Entries []LeaderboardEntry `json:"entries"`
	You     *LeaderboardEntry  `json:"you,omitempty"`
	Prize   string             `json:"prize"`
}

// LeaderboardWinners is the top places of each closed period, newest first.
type LeaderboardWinners struct {
	Period string        `json:"period"`
	Boards []Leaderboard `json:"boards"`
}

// ---- game

type GameStartRequest struct {
	CaptchaToken string `json:"captcha_token" binding:"max=4096"`
}

type TapRequest struct {
	BubbleID string `json:"b" binding:"required,len=20,hexadecimal"`
	AtMs     int    `json:"t" binding:"min=0,max=600000"`
}

type GameSyncRequest struct {
	Seq  int          `json:"seq" binding:"min=1"`
	Taps []TapRequest `json:"taps" binding:"max=24,dive"`
}

type GameConfig struct {
	DurationMs     int      `json:"duration_ms"`
	CardCount      int      `json:"card_count"`
	Lives          int      `json:"lives"`
	MissesPerLife  int      `json:"misses_per_life"`
	MaxPauses      int      `json:"max_pauses"`
	SyncIntervalMs int      `json:"sync_interval_ms"`
	Stickers       []string `json:"stickers"`
	BonusPoints    int      `json:"bonus_points"`
	StreakEvery    int      `json:"streak_every"`
	SwitchEveryMs  int      `json:"switch_every_ms"`
	LineFrom       float64  `json:"line_from"`
	LineTo         float64  `json:"line_to"`
	LineDeadZone   float64  `json:"line_dead_zone"`
	RunPoints      int      `json:"run_points"`
	// Scoring, so the client can show a tap's points the moment it lands; the server's score is what counts.
	HitBase   int `json:"hit_base"`
	PerStreak int `json:"per_streak"`
	HitCap    int `json:"hit_cap"`
}

type Lobby struct {
	BestToday  int        `json:"best_today"`
	RunsToday  int        `json:"runs_today"`
	RunsPerDay int        `json:"runs_per_day"`
	Config     GameConfig `json:"config"`
	Music      *Music     `json:"music,omitempty"`
}

// MusicTrack is one backing track and how to play it in time (fresh-tap-music-rules TD-1..TD-9).
type MusicTrack struct {
	ID         string  `json:"id"`
	File       string  `json:"file"`
	BPM        float64 `json:"bpm"`
	FirstBeatS float64 `json:"first_beat_s"`
	LoopStartS float64 `json:"loop_start_s"`
	LoopEndS   float64 `json:"loop_end_s"`
	KeyOffset  int     `json:"key_offset"`
}

// MusicPart starts in the pause of card `card` (-1: never reached); `from_ms` is its switch point.
type MusicPart struct {
	Track  MusicTrack `json:"track"`
	FromMs int        `json:"from_ms"`
	Card   int        `json:"card"`
}

// Music is the run's soundtrack: the day's sequence laid over the day's cards.
type Music struct {
	ID    string      `json:"id"`
	Parts []MusicPart `json:"parts"`
}

// Bubble moves in a straight line from (x, y) at (vx, vy) board shares a second; flip_ms turns it round.
type Bubble struct {
	ID      string  `json:"id"`
	Sticker string  `json:"sticker"`
	Card    int     `json:"card"`
	Size    float64 `json:"size"`
	SpawnMs int     `json:"spawn_ms"`
	EndMs   int     `json:"end_ms"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	VX      float64 `json:"vx"`
	VY      float64 `json:"vy"`
	FlipMs  int     `json:"flip_ms,omitempty"`
	// Escapes: it floats off the board at end_ms (and can be missed); otherwise the board clears it.
	Escapes bool `json:"escapes,omitempty"`
}

type Modifier struct {
	Kind  string `json:"kind"`
	Above bool   `json:"above,omitempty"`
	Lanes []int  `json:"lanes,omitempty"`
}

type Card struct {
	Index    int        `json:"index"`
	Kind     string     `json:"kind"`
	Sticker  string     `json:"sticker,omitempty"`
	Lanes    []int      `json:"lanes,omitempty"`
	Pattern  []string   `json:"pattern,omitempty"`
	Leave    []string   `json:"leave"`
	Tutorial bool       `json:"tutorial,omitempty"`
	Mods     []Modifier `json:"mods"`
	ShowMs   int        `json:"show_ms"`
	PlayMs   int        `json:"play_ms"`
	EndMs    int        `json:"end_ms"`
}

type GameEvent struct {
	Kind     string `json:"kind"`
	BubbleID string `json:"bubble_id"`
	AtMs     int    `json:"at_ms"`
	Points   int    `json:"points,omitempty"`
	Streak   int    `json:"streak,omitempty"`
	Card     int    `json:"card"`
}

type GameResult struct {
	Score         int   `json:"score"`
	BestToday     int   `json:"best_today"`
	PointsAwarded int   `json:"points_awarded"`
	DailyRank     int   `json:"daily_rank"`
	BestStreak    int   `json:"best_streak"`
	Hits          int   `json:"hits"`
	Flagged       bool  `json:"under_review"`
	CardsReached  int   `json:"cards_reached"`
	CardCount     int   `json:"card_count"`
	PlayedMs      int   `json:"played_ms"`
	LostOn        []int `json:"lost_on"`
	CardHits      []int `json:"card_hits"`
}

type GameState struct {
	ID          string      `json:"id"`
	Status      string      `json:"status"`
	EndReason   string      `json:"end_reason,omitempty"`
	Seq         int         `json:"seq"`
	StartsInMs  int         `json:"starts_in_ms"`
	ElapsedMs   int         `json:"elapsed_ms"`
	RemainingMs int         `json:"remaining_ms"`
	SettledMs   int         `json:"settled_ms"`
	Score       int         `json:"score"`
	Lives       int         `json:"lives"`
	Streak      int         `json:"streak"`
	PausesLeft  int         `json:"pauses_left"`
	DurationMs  int         `json:"duration_ms"`
	CardIndex   int         `json:"card_index"`
	Cards       []Card      `json:"cards,omitempty"`
	Bubbles     []Bubble    `json:"bubbles"`
	Events      []GameEvent `json:"events"`
	Rejected    int         `json:"rejected"`
	Result      *GameResult `json:"result,omitempty"`
	Music       *Music      `json:"music,omitempty"`
}

// ---- referrals

type ReferRequest struct {
	Mobile       string `json:"mobile" binding:"max=20"`
	CaptchaToken string `json:"captcha_token" binding:"max=4096"`
}

type ApplyInviteRequest struct {
	Code string `json:"code" binding:"max=32"`
}

type Referral struct {
	ID            string    `json:"id"`
	Mobile        string    `json:"mobile"`
	ReferredAt    time.Time `json:"referred_at"`
	Status        string    `json:"status"`
	Points        int       `json:"points"`
	RemindersSent int       `json:"reminders_sent"`
	CanRemind     bool      `json:"can_remind"`
}

type AppliedInvite struct {
	Applied bool   `json:"applied"`
	Code    string `json:"code"`
}

type Referrals struct {
	Code           string        `json:"code"`
	DailyLimit     int           `json:"daily_limit"`
	LeftToday      int           `json:"left_today"`
	RewardPoints   int           `json:"reward_points"`
	UnseenAccepted int           `json:"unseen_accepted"`
	Invite         AppliedInvite `json:"invite"`
	Referrals      []Referral    `json:"referrals"`
}

// SMSScheduledAt is set when the SMS is held until the promotional window opens (9 AM IST); absent when it went now.
type ReferResult struct {
	Code           string     `json:"code"`
	SMSSent        bool       `json:"sms_sent"`
	SMSScheduledAt *time.Time `json:"sms_scheduled_at,omitempty"`
	LeftToday      int        `json:"left_today"`
	Referral       Referral   `json:"referral"`
}

type RemindResult struct {
	SMSSent        bool       `json:"sms_sent"`
	SMSScheduledAt *time.Time `json:"sms_scheduled_at,omitempty"`
	Referral       Referral   `json:"referral"`
}

type Applied struct {
	Applied bool `json:"applied"`
}

type OK struct {
	OK bool `json:"ok"`
}

// ---- partners

type PartnerSSO struct {
	RedirectURL string `json:"redirect_url"`
}

// ---- awards (Claim your reward)

// Award is one prize the player won.
type Award struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Label    string    `json:"label"`
	Status   string    `json:"status"` // open | claimed | forfeited
	ClaimBy  time.Time `json:"claim_by"`
	ETicket  bool      `json:"eticket"`
	Delivery string    `json:"delivery"`
	// Set once claimed.
	ClaimedAt *time.Time `json:"claimed_at,omitempty"`
	Ticket    string     `json:"ticket,omitempty"`    // e-ticket code, shown under the QR
	TicketQR  string     `json:"ticket_qr,omitempty"` // the QR as a PNG data URL
	City      string     `json:"city,omitempty"`
	Holder    string     `json:"holder,omitempty"`
}

type Awards struct {
	Awards []Award `json:"awards"`
}

// ClaimRequest is the claim form. The ID photos are base64 (no data: prefix), checked by their bytes server-side.
type ClaimRequest struct {
	Name     string `json:"name" binding:"required,max=60"`
	Email    string `json:"email" binding:"required,max=254"`
	Address1 string `json:"address1" binding:"required,max=120"`
	Address2 string `json:"address2" binding:"required,max=120"`
	Landmark string `json:"landmark" binding:"max=120"`
	Pincode  string `json:"pincode" binding:"required,len=6"`
	City     string `json:"city" binding:"required,max=120"`
	State    string `json:"state" binding:"required,max=120"`
	Consent  bool   `json:"consent"`
	IDFront  string `json:"id_front" binding:"required"`
	IDBack   string `json:"id_back" binding:"required"`
}

// GrantAwardRequest is an ops call awarding a prize to a player by mobile.
type GrantAwardRequest struct {
	Mobile string `json:"mobile" binding:"required"`
	Kind   string `json:"kind" binding:"required"`
	Label  string `json:"label" binding:"max=120"`
}

// ---- WhatsApp journey (Infobip). The contract is TU x RJM's, so the same journey set-up can be reused.

// FlexString accepts a JSON string or number (Infobip sends mobiles and ad IDs either way).
type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return errors.New("must be a string or a number")
	}
	*f = FlexString(n.String())
	return nil
}

type WAAdFields struct {
	CtwaClid FlexString `json:"ctwa_clid"`
	AdID     FlexString `json:"ad_id"`
	Campaign FlexString `json:"campaign"`
}

type WACampaignEntryRequest struct {
	MobileNo FlexString `json:"mobileNo"`
	Message  string     `json:"message"`
	Language string     `json:"language"`
}

type WAContactRequest struct {
	Mobile  FlexString `json:"mobile"`
	WAName  string     `json:"wa_name"`
	Message string     `json:"message"`
	WAAdFields
}

type WARegisterRequest struct {
	Mobile   FlexString `json:"mobile"`
	Consent  bool       `json:"consent"`
	Language string     `json:"language"`
	WAName   string     `json:"wa_name"`
	Message  string     `json:"message"`
	WAAdFields
}

type WALinkRequest struct {
	Mobile FlexString `json:"mobile"`
}

// WAEntryReply is the bot reply inside the WA envelope.
type WAEntryReply struct {
	Phase        string    `json:"phase"`
	MessageKey   string    `json:"messageKey"`
	Send         bool      `json:"send"`
	Text         string    `json:"text"`
	ImageURL     string    `json:"imageUrl"`
	Link         string    `json:"link"`
	SourceID     string    `json:"sourceId"`
	IndianNumber bool      `json:"indianNumber"`
	LaunchAt     time.Time `json:"launchAt"`
}

// WAEnvelope is the envelope the Infobip journeys already parse for JIAB and TU x RJM.
type WAEnvelope struct {
	Data            any    `json:"data"`
	Failed          bool   `json:"failed"`
	Message         string `json:"message"`
	Succeeded       bool   `json:"succeeded"`
	StatusCode      int    `json:"statusCode"`
	Code            string `json:"code,omitempty"`
	Page            int    `json:"page"`
	TotalPages      int    `json:"totalPages"`
	TotalCount      int    `json:"totalCount"`
	HasPreviousPage bool   `json:"hasPreviousPage"`
	HasNextPage     bool   `json:"hasNextPage"`
}

// WAStatus is the flat answer of the contact, register and link APIs.
type WAStatus struct {
	Status string `json:"status"`
	Link   string `json:"link,omitempty"`
}

// WAError is their flat error.
type WAError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// LoginLinkRequest exchanges a Participate Now token for a session (the site's /login/<token> page).
type LoginLinkRequest struct {
	Token string `json:"token" binding:"required,max=128,hexadecimal"`
}
