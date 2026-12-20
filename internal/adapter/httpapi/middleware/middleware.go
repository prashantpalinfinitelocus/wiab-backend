// Package middleware holds the cross-cutting HTTP concerns: request IDs, logging, recovery, CORS, security headers,
// authentication and rate limiting.
package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	requestIDKey = "request_id"
	userIDKey    = "user_id"
	guestKey     = "guest"
)

func RequestID(c *gin.Context) string { return domain.LogSafe(c.GetString(requestIDKey)) }

func UserID(c *gin.Context) string { return c.GetString(userIDKey) }

// Player is who is playing: the user, or a guest on a guest pass (RequirePlayer routes only).
func Player(c *gin.Context) domain.Player {
	return domain.Player{ID: c.GetString(userIDKey), Guest: c.GetBool(guestKey)}
}

// WithRequestID accepts a sane inbound X-Request-ID (the load balancer's) or mints one, and echoes it back.
func WithRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-ID")
		if l := len(id); l < 8 || l > 64 {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		c.Set(requestIDKey, id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}

// AccessLog writes one structured line per request. It logs the route pattern, never the query string or body.
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := domain.LogSafe(c.FullPath())
		if route == "" {
			route = "unmatched"
		}
		level := slog.LevelInfo
		if c.Writer.Status() >= 500 {
			level = slog.LevelError
		}
		slog.Log(c.Request.Context(), level, "http", "method", c.Request.Method, "route", route, "status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(), "ip", ClientIP(c), "request_id", RequestID(c))
	}
}

// Recover turns a panic into a 500 that leaks nothing.
func Recover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(c.Request.Context(), "panic", "panic", r, "request_id", RequestID(c), "route", domain.LogSafe(c.FullPath()))
				c.AbortWithStatusJSON(http.StatusInternalServerError, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeInternal), Message: "Something went wrong. Please try again."}})
			}
		}()
		c.Next()
	}
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		c.Next()
	}
}

// CORS allows only the listed origins. The web app calls the API from its own server, so browsers normally never do.
func CORS(allowed []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && (slices.Contains(allowed, origin) || slices.Contains(allowed, "*")) {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-ID")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After")
			h.Set("Access-Control-Max-Age", "600")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func unauthorized(c *gin.Context, msg string) {
	c.AbortWithStatusJSON(http.StatusUnauthorized, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeUnauthorized), Message: msg}})
}

func bearer(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// OptionalUser reads a valid token if one is sent, for endpoints that show more to a logged-in viewer.
func OptionalUser(tokens port.TokenIssuer) gin.HandlerFunc {
	return func(c *gin.Context) {
		if raw := bearer(c); raw != "" {
			if claims, err := tokens.Parse(raw); err == nil && claims.Kind == port.TokenUser {
				c.Set(userIDKey, claims.Subject)
			}
		}
		c.Next()
	}
}

// RequireUser admits only valid, unexpired user tokens.
func RequireUser(tokens port.TokenIssuer) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, err := tokens.Parse(bearer(c))
		if err != nil || claims.Kind != port.TokenUser {
			unauthorized(c, "please log in again")
			return
		}
		c.Set(userIDKey, claims.Subject)
		c.Next()
	}
}

// playerKinds are the tokens that may play Fresh Tap, and whether each is a guest.
var playerKinds = map[port.TokenKind]bool{port.TokenUser: false, port.TokenGuest: true}

// RequirePlayer admits user tokens and guest passes: the game routes, playable without logging in.
func RequirePlayer(tokens port.TokenIssuer) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, err := tokens.Parse(bearer(c))
		guest, known := false, false
		if err == nil {
			guest, known = playerKinds[claims.Kind]
		}
		if !known {
			unauthorized(c, "please log in again")
			return
		}
		c.Set(userIDKey, claims.Subject)
		c.Set(guestKey, guest)
		c.Next()
	}
}

// LimitBy says what a rate limit counts against.
type LimitBy int

const (
	ByIP LimitBy = iota
	ByUser
)

// RateLimit allows limit requests per window per key (client IP or user) on the routes it wraps. The limiter is
// shared across instances when Redis is configured. A limiter outage lets the request through rather than taking
// the API down; the domain limits (OTP, runs per day, taps per second) still hold.
func RateLimit(l port.RateLimiter, name string, by LimitBy, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := name + ":ip:" + ClientIP(c)
		if by == ByUser {
			if uid := UserID(c); uid != "" {
				key = name + ":u:" + uid
			}
		}
		ok, retry, err := l.Allow(c.Request.Context(), key, limit, window)
		if err != nil {
			slog.WarnContext(c.Request.Context(), "rate limiter unavailable", "error", err)
		}
		if !ok {
			c.Header("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, dto.Envelope{Error: &dto.ErrorBody{Code: string(domain.CodeTooManyRequests), Message: "too many requests, please slow down"}})
			return
		}
		c.Next()
	}
}

// BodyLimit caps request bodies. Almost every request is small JSON; routes listed in larger (by route pattern, as
// gin's FullPath gives it) get their own cap, such as a claim carrying ID photos.
func BodyLimit(maxBytes int64, larger map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := maxBytes
		if n, ok := larger[c.FullPath()]; ok {
			limit = n
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

// AdminKey lets a request through only with the X-Admin-Key header equal to key (compared in constant time).
func AdminKey(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		got := c.GetHeader("X-Admin-Key")
		if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "error": gin.H{"code": "UNAUTHORIZED", "message": "admin key required"}})
			return
		}
		c.Next()
	}
}

// PartnerAPIKey guards partner APIs called server to server (the Infobip WhatsApp journey) with the x-api-key header.
// The 401 body is TU x RJM's, which the journey already handles.
func PartnerAPIKey(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		got := c.GetHeader("x-api-key")
		if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "error": "Invalid or missing API key"})
			return
		}
		c.Next()
	}
}
