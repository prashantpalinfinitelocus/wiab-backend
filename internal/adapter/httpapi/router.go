package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
)

type appGameView = app.GameView

// Services is the set of use cases the HTTP layer can call.
type Services struct {
	Auth      *app.AuthService
	Profile   *app.ProfileService
	Game      *app.GameService
	Wins      *app.WinsService
	Referrals *app.ReferralService
	Partners  *app.PartnerService
	Awards    *app.AwardService
}

// Limit is one rate-limit rule: limit requests per window.
type Limit struct {
	Requests int
	Window   time.Duration
}

// Limits are the per-route rate limits; config fills them so they can be tuned per environment.
type Limits struct {
	GlobalPerIP  Limit
	OTPPerIP     Limit
	VerifyPerIP  Limit
	GameStart    Limit // per user
	GameSync     Limit // per user
	ReadsPerUser Limit
}

type Options struct {
	BasePath       string
	CORSOrigins    []string
	TrustedProxies []string
	EdgeIPEnabled  bool
	EdgeIPHeader   string
	Tokens         port.TokenIssuer
	Limiter        port.RateLimiter
	Limits         Limits
	Ready          func(ctx context.Context) error
	ReleaseMode    bool
	AdminAPIKey    string // empty: no ops routes
	// WhatsApp turns on the Infobip WhatsApp journey's partner APIs; nil leaves them off.
	WhatsApp *WAOptions
}

const maxBodyBytes = 16 << 10

// claimPath is the claim route, which alone takes a large body (two ID photos).
const claimPath = "/me/awards/:id/claim"

func NewRouter(s Services, o Options) (*gin.Engine, error) {
	if o.ReleaseMode {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	if err := r.SetTrustedProxies(o.TrustedProxies); err != nil {
		return nil, err
	}
	r.Use(middleware.WithRequestID(), middleware.Recover(), middleware.EdgeIP(o.EdgeIPEnabled, o.EdgeIPHeader),
		middleware.AccessLog(), middleware.SecurityHeaders(), middleware.CORS(o.CORSOrigins), middleware.BodyLimit(maxBodyBytes, map[string]int64{o.BasePath + claimPath: maxClaimBodyBytes}))

	r.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/readyz", func(c *gin.Context) {
		if err := o.Ready(c.Request.Context()); err != nil {
			c.String(http.StatusServiceUnavailable, "not ready")
			return
		}
		c.String(http.StatusOK, "ready")
	})

	h := handlers{s: s}
	lim := func(name string, by middleware.LimitBy, l Limit) gin.HandlerFunc {
		return middleware.RateLimit(o.Limiter, name, by, l.Requests, l.Window)
	}
	user := middleware.RequireUser(o.Tokens)
	player := middleware.RequirePlayer(o.Tokens)

	api := r.Group(o.BasePath, lim("global", middleware.ByIP, o.Limits.GlobalPerIP))
	{
		auth := api.Group("/auth")
		auth.POST("/otp/request", lim("otp", middleware.ByIP, o.Limits.OTPPerIP), h.requestOTP)
		auth.POST("/otp/verify", lim("verify", middleware.ByIP, o.Limits.VerifyPerIP), h.verifyOTP)
		auth.POST("/refresh", lim("verify", middleware.ByIP, o.Limits.VerifyPerIP), h.refresh)
		auth.POST("/logout", h.logout)
		auth.POST("/guest", lim("guest", middleware.ByIP, o.Limits.VerifyPerIP), h.guestPass)
		// The site's /login/<token> page: a WhatsApp Participate Now link becomes a session.
		auth.POST("/login-link", lim("verify", middleware.ByIP, o.Limits.VerifyPerIP), h.loginLink)

		api.GET("/game/config", h.gameConfig)
		api.GET("/leaderboard", middleware.OptionalUser(o.Tokens), h.leaderboard)
		api.GET("/leaderboard/winners", middleware.OptionalUser(o.Tokens), h.leaderboardWinners)

		me := api.Group("/me", user, lim("reads", middleware.ByUser, o.Limits.ReadsPerUser))
		me.GET("", h.me)
		me.POST("/signup", h.signUp)
		me.PUT("/profile", h.updateProfile)
		me.PUT("/preferences", h.savePreferences)
		me.GET("/wins", h.wins)
		me.GET("/awards", h.awards)
		me.POST(claimPath[len("/me"):], lim("claim", middleware.ByUser, o.Limits.GameStart), h.claimAward)

		refs := api.Group("/referrals", user, lim("reads", middleware.ByUser, o.Limits.ReadsPerUser))
		refs.GET("", h.referrals)
		refs.POST("", h.refer)
		refs.POST("/apply", h.applyInvite)
		refs.POST("/seen", h.referralsSeen)
		refs.POST("/:id/remind", h.remind)

		// Mints a one-time sign-in link on the partner; PartnerService also caps it per user.
		api.POST("/partners/:partner/sso", user, lim("reads", middleware.ByUser, o.Limits.ReadsPerUser), h.partnerSSO)

		game := api.Group("/game", player)
		game.GET("/lobby", lim("reads", middleware.ByUser, o.Limits.ReadsPerUser), h.lobby)
		game.POST("/sessions", lim("game_start", middleware.ByUser, o.Limits.GameStart), h.startGame)
		play := game.Group("/sessions/:id", lim("game_sync", middleware.ByUser, o.Limits.GameSync))
		play.GET("", h.getGame)
		play.POST("/sync", h.syncGame)
		play.POST("/pause", h.pauseGame)
		play.POST("/resume", h.resumeGame)
		play.POST("/finish", h.finishGame)

		if o.AdminAPIKey != "" {
			admin := api.Group("/admin", middleware.AdminKey(o.AdminAPIKey))
			admin.POST("/awards", h.grantAward)
		}
	}
	if wa := o.WhatsApp; wa != nil {
		w := waHandlers{o: *wa, limiter: o.Limiter}
		journey := r.Group(wa.BasePath, middleware.PartnerAPIKey(wa.APIKey))
		journey.POST("/WACampaign/Entry", w.campaignEntry)
		journey.POST("/wiab/wa/entry", w.contact)
		// These mint login links, so they may take their own key (WA_ACCOUNT_API_KEY).
		account := r.Group(wa.BasePath, middleware.PartnerAPIKey(wa.AccountKey))
		account.POST("/wiab/wa/register", w.register)
		account.POST("/wiab/wa/link", w.link)
	}

	r.NoRoute(func(c *gin.Context) { fail(c, notFound()) })
	return r, nil
}

func itoa(n int) string { return strconv.Itoa(n) }
