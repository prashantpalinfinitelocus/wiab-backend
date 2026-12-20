// Package config reads the process configuration from the environment and refuses to start on an unsafe one.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env      string
	LogLevel string

	HTTPPort       string
	BasePath       string
	CORSOrigins    []string
	TrustedProxies []string
	EdgeIPEnabled  bool
	EdgeIPHeader   string

	DB       DB
	RedisURL string // empty: rate limits are kept in memory (fine for one instance)

	JWTSecret string
	JWTIssuer string
	// GameDaySecret keys each Fresh Tap run's card set; empty derives one from JWTSecret.
	GameDaySecret string
	// UploadDir is where private uploads (claim ID photos) are kept; a volume in deployment.
	UploadDir string
	// AdminAPIKey guards ops endpoints (granting prizes); empty turns them off.
	AdminAPIKey string
	// CampaignStart is the first campaign day (IST): past leaderboards and winners never reach before it.
	CampaignStart time.Time
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
	OTPPepper     string

	OTPProvider  string
	OTPFixedCode string
	OTPBypass    string // "mobile:otp,mobile:otp"; see domain.ParseOTPBypass
	Infobip      Infobip

	Referral Referral

	JIAB JIAB

	WhatsApp WhatsApp

	CaptchaProvider string // none | recaptcha
	Recaptcha       Recaptcha

	Limits Limits

	RunMigrations bool
}

type DB struct {
	Host, Port, User, Password, Name, SSLMode string
	MaxOpen, MaxIdle                          int
}

type Infobip struct {
	BaseURL, APIKey, Sender, PrincipalEntityID, TemplateID, Message string
	// DLT content templates of the referral SMS; jiab-be's referral template until TCCC registers WIAB's own.
	ReferralTemplateID, ReminderTemplateID string
}

// Referral is the Refer a friend SMS copy ({name}, {link}, {code}) and the site the invite link opens.
type Referral struct {
	SiteURL, InviteSMS, ReminderSMS string
}

// JIAB is Sprite Joke in a Bottle's partner SSO. An empty APIKey turns the hand-off off; the banner then just opens SiteURL.
type JIAB struct {
	APIBaseURL, SiteURL, APIKey string
	Timeout                     time.Duration
}

// WhatsApp is the Infobip WhatsApp journey's partner API (same contract as TU x RJM's). An empty APIKey turns it off.
type WhatsApp struct {
	// APIKey guards the bot reply and contact APIs; AccountAPIKey guards the ones that mint login links (falls back to APIKey).
	APIKey, AccountAPIKey string
	// BasePath is where the partner APIs sit, beside the versioned API (TU x RJM: /backend/api).
	BasePath string
	// StoreContacts off: no contact is stored and every Indian number is "new" (WA_CONTACT_STORE_ENABLED).
	StoreContacts bool
	// CampaignEnd is the day after the last campaign day; zero means no end yet.
	CampaignEnd time.Time
	Limits      WALimits
}

// WALimits are per-number limits on the partner APIs, so one chat can't flood the database or mint links in bulk.
type WALimits struct {
	CampaignEntry, Entry, Register, Link Limit
}

// AccountKey is the key for the APIs that mint login links.
func (w WhatsApp) AccountKey() string {
	if w.AccountAPIKey != "" {
		return w.AccountAPIKey
	}
	return w.APIKey
}

type Recaptcha struct {
	Secret   string
	MinScore float64
	FailOpen bool
}

// Limit is "requests per window" from an env value like 30/1m.
type Limit struct {
	Requests int
	Window   time.Duration
}

type Limits struct {
	GlobalPerIP, OTPPerIP, VerifyPerIP, GameStart, GameSync, ReadsPerUser Limit
}

// The Sprite Joke-in-a-Bottle OTP template is DLT-approved; WIAB reuses it until its own template is registered.
const (
	jiabOTPMessage    = "Please use the One Time Password %s to login on Sprite Promotion Website. Please do not share it with anyone - SPRITE"
	jiabPrincipalID   = "1101393580000056521"
	jiabOTPTemplateID = "1107172732827908608"
	// jiab-be's registered referral template, used for WIAB invites until TCCC registers WIAB's own.
	jiabReferralTemplateID = "1107175179828005661"
)

// Default referral SMS copy: jiab-be's DLT-registered referral text, word for word (DLT drops any message that differs
// from its template outside the variable), with the code as the one variable. Invites and reminders share it, as in
// jiab-be. WIAB's own wording needs its own DLT template from TCCC.
const (
	jiabReferralSMS    = "Hi User, laughter is best when shared! Join Sprite Joke-In-A-Bottle using your friend's code {code}. Check T&Cs: sprite-joke-in-a-bottle.coke2home.com"
	defaultReferralSMS = jiabReferralSMS
	defaultReminderSMS = jiabReferralSMS
	defaultSiteURL     = "http://localhost:3000"
)

const (
	defaultJIABAPIBaseURL = "https://sprite-joke-in-a-bottle.coke2home.com/main/api/v1"
	defaultJIABSiteURL    = "https://sprite-joke-in-a-bottle.coke2home.com"
	defaultJIABTimeout    = 5 * time.Second
	defaultCampaignStart  = "2026-12-01"
)

func defaultBypass(env string) string {
	if env == "production" {
		return ""
	}
	return "9999222200:808080,9999222201:808080"
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// Load reads the environment. Call it once at start; it returns every problem it finds, not just the first.
func Load() (Config, error) {
	e := &reader{}
	env := e.str("APP_ENV", "development")
	c := Config{
		Env:            env,
		LogLevel:       e.str("LOG_LEVEL", "info"),
		HTTPPort:       e.str("PORT", "8080"),
		BasePath:       e.str("API_BASE_PATH", "/backend/api/v1"),
		CORSOrigins:    e.list("CORS_ALLOWED_ORIGINS", "http://localhost:3000"),
		TrustedProxies: e.list("TRUSTED_PROXIES", ""),
		EdgeIPEnabled:  e.boolean("EDGE_IP_ENABLED", false),
		EdgeIPHeader:   e.str("CLIENT_IP_HEADER", "X-Client-IP"),
		DB: DB{
			Host: e.str("DB_HOST", "localhost"), Port: e.str("DB_PORT", "5432"), User: e.str("DB_USER", "wiab"),
			Password: e.str("DB_PASSWORD", ""), Name: e.str("DB_NAME", "wiab"), SSLMode: e.str("DB_SSL", "disable"),
			MaxOpen: e.integer("DB_MAX_OPEN_CONNS", 40), MaxIdle: e.integer("DB_MAX_IDLE_CONNS", 10),
		},
		RedisURL:      e.str("REDIS_URL", ""),
		JWTSecret:     e.str("JWT_SECRET_KEY", ""),
		JWTIssuer:     e.str("JWT_ISSUER", "wiab"),
		GameDaySecret: e.str("GAME_DAY_SECRET", ""),
		CampaignStart: e.day("CAMPAIGN_START_DAY", defaultCampaignStart),
		UploadDir:     e.str("UPLOAD_DIR", "data/uploads"),
		AdminAPIKey:   strings.TrimSpace(e.str("ADMIN_API_KEY", "")),
		AccessTTL:     e.duration("JWT_ACCESS_TOKEN_EXPIRY", time.Hour),
		RefreshTTL:    e.duration("JWT_REFRESH_TOKEN_EXPIRY", 30*24*time.Hour),
		OTPPepper:     e.str("OTP_PEPPER", ""),
		OTPProvider:   e.str("OTP_PROVIDER", "log"),
		OTPFixedCode:  e.str("OTP_FIXED_CODE", ""),
		OTPBypass:     e.str("OTP_BYPASS", defaultBypass(env)),
		Infobip: Infobip{
			BaseURL: e.str("INFOBIP_BASE_URL", ""), APIKey: e.str("INFOBIP_API_KEY", ""), Sender: e.str("INFOBIP_SENDER", "SPRITE"),
			PrincipalEntityID:  e.str("INFOBIP_PRINCIPAL_ENTITY_ID", jiabPrincipalID),
			TemplateID:         e.str("INFOBIP_OTP_TEMPLATE_ID", jiabOTPTemplateID),
			Message:            e.str("INFOBIP_OTP_MESSAGE", jiabOTPMessage),
			ReferralTemplateID: e.str("INFOBIP_REFERRAL_TEMPLATE_ID", jiabReferralTemplateID),
			ReminderTemplateID: e.str("INFOBIP_REFERRAL_REMINDER_TEMPLATE_ID", jiabReferralTemplateID),
		},
		Referral: Referral{
			SiteURL:     strings.TrimRight(e.str("PUBLIC_SITE_URL", defaultSiteURL), "/"),
			InviteSMS:   e.str("REFERRAL_SMS_TEXT", defaultReferralSMS),
			ReminderSMS: e.str("REFERRAL_REMINDER_SMS_TEXT", defaultReminderSMS),
		},
		JIAB: JIAB{
			APIBaseURL: strings.TrimRight(e.str("JIAB_API_BASE_URL", defaultJIABAPIBaseURL), "/"),
			SiteURL:    strings.TrimRight(e.str("JIAB_SITE_URL", defaultJIABSiteURL), "/"),
			APIKey:     strings.TrimSpace(e.str("JIAB_SSO_API_KEY", "")),
			Timeout:    e.duration("JIAB_SSO_TIMEOUT", defaultJIABTimeout),
		},
		CaptchaProvider: e.str("CAPTCHA_PROVIDER", "none"),
		Recaptcha: Recaptcha{
			Secret: e.str("RECAPTCHA_SECRET_KEY", ""), MinScore: e.float("RECAPTCHA_MIN_SCORE", 0.5),
			FailOpen: e.boolean("RECAPTCHA_FAIL_OPEN", false),
		},
		WhatsApp: WhatsApp{
			APIKey:        strings.TrimSpace(e.str("WA_API_KEY", "")),
			AccountAPIKey: strings.TrimSpace(e.str("WA_ACCOUNT_API_KEY", "")),
			BasePath:      strings.TrimRight(e.str("WA_API_BASE_PATH", "/backend/api"), "/"),
			StoreContacts: e.boolean("WA_CONTACT_STORE_ENABLED", true),
			CampaignEnd:   e.optionalDay("CAMPAIGN_END_DAY"),
			Limits: WALimits{
				CampaignEntry: e.limit("WA_CAMPAIGN_ENTRY_PER_NUMBER", "20/10m"),
				Entry:         e.limit("WA_ENTRY_PER_NUMBER", "20/10m"),
				Register:      e.limit("WA_REGISTER_PER_NUMBER", "5/10m"),
				Link:          e.limit("WA_LINK_PER_NUMBER", "10/10m"),
			},
		},
		Limits: Limits{
			GlobalPerIP:  e.limit("RATE_GLOBAL_PER_IP", "600/1m"),
			OTPPerIP:     e.limit("RATE_OTP_PER_IP", "10/10m"),
			VerifyPerIP:  e.limit("RATE_VERIFY_PER_IP", "30/10m"),
			GameStart:    e.limit("RATE_GAME_START_PER_USER", "12/10m"),
			GameSync:     e.limit("RATE_GAME_SYNC_PER_USER", "400/1m"),
			ReadsPerUser: e.limit("RATE_READS_PER_USER", "120/1m"),
		},
		RunMigrations: e.boolean("RUN_MIGRATIONS", true),
	}
	errs := append(e.errs, c.validate()...)
	return c, errors.Join(errs...)
}

func (c Config) validate() []error {
	var errs []error
	need := func(name, v string) {
		if strings.TrimSpace(v) == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	need("DB_PASSWORD", c.DB.Password)
	need("JWT_SECRET_KEY", c.JWTSecret)
	need("OTP_PEPPER", c.OTPPepper)
	if c.AdminAPIKey != "" && len(c.AdminAPIKey) < 24 {
		errs = append(errs, errors.New("ADMIN_API_KEY must be at least 24 characters (or empty to turn ops endpoints off)"))
	}
	for name, key := range map[string]string{"WA_API_KEY": c.WhatsApp.APIKey, "WA_ACCOUNT_API_KEY": c.WhatsApp.AccountAPIKey} {
		if key != "" && len(key) < 24 {
			errs = append(errs, fmt.Errorf("%s must be at least 24 characters (or empty)", name))
		}
	}
	if c.WhatsApp.AccountAPIKey != "" && c.WhatsApp.APIKey == "" {
		errs = append(errs, errors.New("WA_ACCOUNT_API_KEY needs WA_API_KEY: the journey APIs are off without it"))
	}
	if !c.WhatsApp.CampaignEnd.IsZero() && !c.WhatsApp.CampaignEnd.After(c.CampaignStart) {
		errs = append(errs, errors.New("CAMPAIGN_END_DAY must be after CAMPAIGN_START_DAY"))
	}
	if c.OTPProvider != "log" && c.OTPProvider != "infobip" {
		errs = append(errs, fmt.Errorf("OTP_PROVIDER must be log or infobip, got %q", c.OTPProvider))
	}
	if c.OTPProvider == "infobip" {
		need("INFOBIP_BASE_URL", c.Infobip.BaseURL)
		need("INFOBIP_API_KEY", c.Infobip.APIKey)
		if strings.Count(c.Infobip.Message, "%s") != 1 {
			errs = append(errs, errors.New("INFOBIP_OTP_MESSAGE must contain exactly one %s"))
		}
	}
	httpURL := func(name, v string) {
		if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("%s must be an http(s) URL, got %q", name, v))
		}
	}
	httpURL("PUBLIC_SITE_URL", c.Referral.SiteURL)
	httpURL("JIAB_API_BASE_URL", c.JIAB.APIBaseURL)
	httpURL("JIAB_SITE_URL", c.JIAB.SiteURL)
	if c.JIAB.Timeout <= 0 {
		errs = append(errs, errors.New("JIAB_SSO_TIMEOUT must be positive"))
	}
	if !strings.Contains(c.Referral.InviteSMS, "{code}") || !strings.Contains(c.Referral.ReminderSMS, "{code}") {
		errs = append(errs, errors.New("REFERRAL_SMS_TEXT and REFERRAL_REMINDER_SMS_TEXT must contain {code}"))
	}
	if c.CaptchaProvider != "none" && c.CaptchaProvider != "recaptcha" {
		errs = append(errs, fmt.Errorf("CAPTCHA_PROVIDER must be none or recaptcha, got %q", c.CaptchaProvider))
	}
	if c.CaptchaProvider == "recaptcha" {
		need("RECAPTCHA_SECRET_KEY", c.Recaptcha.Secret)
	}
	if c.OTPFixedCode != "" && len(c.OTPFixedCode) != 6 {
		errs = append(errs, errors.New("OTP_FIXED_CODE must be 6 digits"))
	}
	if c.IsProduction() {
		if len(c.JWTSecret) < 32 {
			errs = append(errs, errors.New("production JWT_SECRET_KEY must be at least 32 characters"))
		}
		if c.OTPProvider == "log" {
			errs = append(errs, errors.New("OTP_PROVIDER=log would expose OTPs; use infobip in production"))
		}
		if c.OTPFixedCode != "" {
			errs = append(errs, errors.New("OTP_FIXED_CODE must not be set in production"))
		}
	}
	return errs
}

// reader collects parse errors so Load can report them all at once.
type reader struct{ errs []error }

func (r *reader) str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func (r *reader) list(key, def string) []string {
	var out []string
	for _, p := range strings.Split(r.str(key, def), ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// day reads a calendar date (YYYY-MM-DD) as UTC midnight of that date.
func (r *reader) day(key, def string) time.Time {
	v := r.str(key, def)
	t, err := time.Parse(time.DateOnly, v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a date as YYYY-MM-DD: %w", key, err))
	}
	return t
}

// optionalDay is a YYYY-MM-DD date, or the zero time when the variable is unset.
func (r *reader) optionalDay(key string) time.Time {
	if r.str(key, "") == "" {
		return time.Time{}
	}
	return r.day(key, "")
}

func (r *reader) integer(key string, def int) int {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be an integer: %w", key, err))
		return def
	}
	return n
}

func (r *reader) float(key string, def float64) float64 {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a number: %w", key, err))
		return def
	}
	return f
}

func (r *reader) boolean(key string, def bool) bool {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be true or false: %w", key, err))
		return def
	}
	return b
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a duration like 15m or 720h: %w", key, err))
		return def
	}
	return d
}

func (r *reader) limit(key, def string) Limit {
	v := r.str(key, def)
	n, w, ok := strings.Cut(v, "/")
	reqs, err1 := strconv.Atoi(n)
	win, err2 := time.ParseDuration(w)
	if !ok || err1 != nil || err2 != nil || reqs <= 0 || win <= 0 {
		r.errs = append(r.errs, fmt.Errorf("%s must look like 30/1m, got %q", key, v))
		return Limit{Requests: 1, Window: time.Minute}
	}
	return Limit{Requests: reqs, Window: win}
}
