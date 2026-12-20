// Package bootstrap is the composition root: the one place that knows every concrete adapter and wires it into the use cases.
package bootstrap

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/captcha"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/files"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/partner"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/partner/jiab"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/postgres"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/ratelimit"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/sms"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/content/music"
	"github.com/Infinite-Locus-Product/wiab-be/internal/content/wabot"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
	"github.com/Infinite-Locus-Product/wiab-be/internal/platform/config"
	"github.com/Infinite-Locus-Product/wiab-be/internal/platform/database"
)

type App struct {
	Config   config.Config
	DB       *gorm.DB
	Services httpapi.Services
	Tokens   port.TokenIssuer
	Limiter  port.RateLimiter
	// WhatsApp is the Infobip journey's service; nil when WA_API_KEY is empty (its routes are then off).
	WhatsApp *app.WhatsAppService
}

// New connects the database and builds every use case with its adapters.
func New(ctx context.Context, cfg config.Config) (*App, error) {
	db, err := database.Open(ctx, cfg.DB, 60*time.Second)
	if err != nil {
		return nil, err
	}
	if cfg.RunMigrations {
		if err := postgres.Migrate(db); err != nil {
			return nil, err
		}
	}
	limiter, err := rateLimiter(ctx, cfg)
	if err != nil {
		return nil, err
	}

	var (
		clock   = security.SystemClock{}
		ids     = security.UUIDGenerator{}
		secrets = security.Secrets{}
		tokens  = security.NewJWTIssuer(cfg.JWTSecret, cfg.JWTIssuer)
		store   = postgres.NewStore(db)
		bot     = captchaVerifier(cfg)
	)
	referrals := app.NewReferralService(store, referralSender(cfg), bot, clock, ids, app.ReferralConfig{
		SiteURL: cfg.Referral.SiteURL, InviteSMS: cfg.Referral.InviteSMS, ReminderSMS: cfg.Referral.ReminderSMS,
	})

	partners, err := partnerRegistry(cfg)
	if err != nil {
		return nil, err
	}
	musicCatalog, err := music.Catalog()
	if err != nil {
		return nil, err
	}
	uploads, err := files.NewDisk(cfg.UploadDir)
	if err != nil {
		return nil, err
	}

	authOpts := []app.AuthOption{}
	if cfg.OTPFixedCode != "" {
		slog.Warn("OTP_FIXED_CODE is set: every OTP is the same fixed code. Never use this outside testing.")
		fixed := cfg.OTPFixedCode
		authOpts = append(authOpts, app.WithOTPGenerator(func() (string, error) { return fixed, nil }))
	}
	bypass, err := domain.ParseOTPBypass(cfg.OTPBypass)
	if err != nil {
		return nil, fmt.Errorf("OTP_BYPASS: %w", err)
	}
	if len(bypass) > 0 {
		slog.Warn("OTP bypass numbers are active: they log in with a fixed OTP and send no SMS", "numbers", bypass.Masked(), "env", cfg.Env)
		authOpts = append(authOpts, app.WithOTPBypass(bypass))
	}

	loginLinks := postgres.NewLoginLinks(db)
	authOpts = append(authOpts, app.WithLoginLinks(loginLinks))
	whatsapp, err := whatsAppService(cfg, store, postgres.NewWAContacts(db), loginLinks, secrets, clock)
	if err != nil {
		return nil, err
	}

	return &App{
		Config: cfg, DB: db, Tokens: tokens, Limiter: limiter, WhatsApp: whatsapp,
		Services: httpapi.Services{
			Auth: app.NewAuthService(store, otpSender(cfg), tokens, secrets, bot, clock, ids,
				app.AuthConfig{OTPPepper: cfg.OTPPepper, AccessTTL: cfg.AccessTTL, RefreshTTL: cfg.RefreshTTL}, authOpts...),
			Profile: app.NewProfileService(store, clock, app.WithInvites(referrals)),
			Game: app.NewGameService(store, bot, secrets, clock, ids, domain.DefaultGameRules(),
				app.WithDaySecret(gameDaySecret(cfg)), app.WithMusic(musicCatalog)),
			Wins:      app.NewWinsService(store, clock, app.WithCampaignStart(cfg.CampaignStart)),
			Referrals: referrals,
			Partners:  app.NewPartnerService(store, limiter, partners),
			Awards:    app.NewAwardService(store, uploads, clock, ids),
		},
	}, nil
}

// whatsAppService builds the Infobip WhatsApp journey's service, or nil (routes off) without WA_API_KEY.
func whatsAppService(cfg config.Config, store port.Store, contacts port.WAContactStore, links port.LoginLinkStore,
	secrets port.Secrets, clock port.Clock) (*app.WhatsAppService, error) {
	if cfg.WhatsApp.APIKey == "" {
		slog.Warn("WhatsApp journey APIs off (WA_API_KEY is empty)")
		return nil, nil
	}
	start, err := domain.ParseISTDay(cfg.CampaignStart.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("campaign start: %w", err)
	}
	window := domain.CampaignWindow{Start: start}
	if !cfg.WhatsApp.CampaignEnd.IsZero() {
		if window.End, err = domain.ParseISTDay(cfg.WhatsApp.CampaignEnd.Format(time.DateOnly)); err != nil {
			return nil, fmt.Errorf("campaign end: %w", err)
		}
	}
	slog.Info("WhatsApp journey APIs on", "base_path", cfg.WhatsApp.BasePath, "store_contacts", cfg.WhatsApp.StoreContacts,
		"separate_account_key", cfg.WhatsApp.AccountAPIKey != "")
	return app.NewWhatsAppService(store, contacts, links, wabot.Default(), secrets, clock, app.WhatsAppConfig{
		SiteURL: cfg.Referral.SiteURL, Window: window, StoreContacts: cfg.WhatsApp.StoreContacts,
	}), nil
}

// gameDaySecret keys each run's card set. Without GAME_DAY_SECRET it is derived from the JWT secret, so it is
// stable across restarts and instances and never the JWT key itself.
func gameDaySecret(cfg config.Config) []byte {
	if cfg.GameDaySecret != "" {
		return []byte(cfg.GameDaySecret)
	}
	mac := hmac.New(sha256.New, []byte(cfg.JWTSecret))
	mac.Write([]byte("fresh-tap-day-set"))
	return mac.Sum(nil)
}

// partnerRegistry wires every partner site a player can sign in to. A partner without an API key is registered as
// off, so its route answers PARTNER_SSO_OFF and the web falls back to the partner's home page.
func partnerRegistry(cfg config.Config) (*app.PartnerRegistry, error) {
	reg := app.NewPartnerRegistry()
	if cfg.JIAB.APIKey == "" {
		slog.Warn("partner SSO: JIAB off (JIAB_SSO_API_KEY is empty); the banner opens the JIAB site without sign-in")
		return reg.Register(domain.PartnerJIAB, partner.Off{}), nil
	}
	c, err := jiab.New(jiab.Config{APIBaseURL: cfg.JIAB.APIBaseURL, SiteURL: cfg.JIAB.SiteURL, APIKey: cfg.JIAB.APIKey, Timeout: cfg.JIAB.Timeout})
	if err != nil {
		return nil, err
	}
	slog.Info("partner SSO: JIAB on", "api", cfg.JIAB.APIBaseURL, "site", cfg.JIAB.SiteURL)
	return reg.Register(domain.PartnerJIAB, c), nil
}

func otpSender(cfg config.Config) port.OTPSender {
	if cfg.OTPProvider == "infobip" {
		slog.Info("OTP: Infobip SMS", "sender", cfg.Infobip.Sender, "template_id", cfg.Infobip.TemplateID)
		return infobip(cfg)
	}
	slog.Warn("OTP: using the log sender; codes are written to the log, not sent")
	return sms.LogSender{}
}

// referralSender follows OTP_PROVIDER: the same Infobip account, or the log in development.
func referralSender(cfg config.Config) port.ReferralSMSSender {
	if cfg.OTPProvider == "infobip" {
		slog.Info("referral SMS: Infobip", "invite_template_id", cfg.Infobip.ReferralTemplateID,
			"reminder_template_id", cfg.Infobip.ReminderTemplateID)
		return sms.NewInfobipReferralSender(infobip(cfg), cfg.Infobip.ReferralTemplateID, cfg.Infobip.ReminderTemplateID)
	}
	slog.Warn("referral SMS: using the log sender; invites are written to the log, not sent")
	return sms.LogReferralSender{}
}

func infobip(cfg config.Config) *sms.InfobipSender {
	return sms.NewInfobipSender(sms.InfobipConfig{
		BaseURL: cfg.Infobip.BaseURL, APIKey: cfg.Infobip.APIKey, Sender: cfg.Infobip.Sender,
		PrincipalEntityID: cfg.Infobip.PrincipalEntityID, TemplateID: cfg.Infobip.TemplateID, Message: cfg.Infobip.Message,
	})
}

func captchaVerifier(cfg config.Config) port.CaptchaVerifier {
	if cfg.CaptchaProvider == "recaptcha" {
		slog.Info("captcha: reCAPTCHA v3", "min_score", cfg.Recaptcha.MinScore, "fail_open", cfg.Recaptcha.FailOpen)
		return captcha.NewRecaptcha(captcha.RecaptchaConfig{Secret: cfg.Recaptcha.Secret, MinScore: cfg.Recaptcha.MinScore, FailOpen: cfg.Recaptcha.FailOpen})
	}
	slog.Warn("captcha: off (CAPTCHA_PROVIDER=none); login and game start are protected by rate limits only")
	return captcha.Off{}
}

func rateLimiter(ctx context.Context, cfg config.Config) (port.RateLimiter, error) {
	if cfg.RedisURL == "" {
		slog.Info("rate limits: in memory (single instance)")
		return ratelimit.NewMemory(), nil
	}
	r, err := ratelimit.NewRedis(cfg.RedisURL)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := r.Ping(pingCtx); err != nil {
		return nil, fmt.Errorf("redis: %w", err)
	}
	slog.Info("rate limits: shared in Redis")
	return r, nil
}

func (a *App) Router() (*gin.Engine, error) {
	l := a.Config.Limits
	conv := func(x config.Limit) httpapi.Limit { return httpapi.Limit{Requests: x.Requests, Window: x.Window} }
	return httpapi.NewRouter(a.Services, httpapi.Options{
		BasePath: a.Config.BasePath, CORSOrigins: a.Config.CORSOrigins, TrustedProxies: a.Config.TrustedProxies,
		EdgeIPEnabled: a.Config.EdgeIPEnabled, EdgeIPHeader: a.Config.EdgeIPHeader, Tokens: a.Tokens, Limiter: a.Limiter,
		Limits: httpapi.Limits{
			GlobalPerIP: conv(l.GlobalPerIP), OTPPerIP: conv(l.OTPPerIP), VerifyPerIP: conv(l.VerifyPerIP),
			GameStart: conv(l.GameStart), GameSync: conv(l.GameSync), ReadsPerUser: conv(l.ReadsPerUser),
		},
		Ready: func(ctx context.Context) error {
			sqlDB, err := a.DB.DB()
			if err != nil {
				return err
			}
			pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return sqlDB.PingContext(pingCtx)
		},
		ReleaseMode: a.Config.Env != "development",
		AdminAPIKey: a.Config.AdminAPIKey,
		WhatsApp:    a.waOptions(conv),
	})
}

// waOptions turns the WhatsApp journey routes on when the service was built (WA_API_KEY set).
func (a *App) waOptions(conv func(config.Limit) httpapi.Limit) *httpapi.WAOptions {
	if a.WhatsApp == nil {
		return nil
	}
	wa := a.Config.WhatsApp
	return &httpapi.WAOptions{
		Service: a.WhatsApp, APIKey: wa.APIKey, AccountKey: wa.AccountKey(), BasePath: wa.BasePath,
		Limits: httpapi.WALimits{
			CampaignEntry: conv(wa.Limits.CampaignEntry), Entry: conv(wa.Limits.Entry),
			Register: conv(wa.Limits.Register), Link: conv(wa.Limits.Link),
		},
	}
}

func (a *App) Close() {
	if sqlDB, err := a.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
