package httpapi

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// The WhatsApp journey's partner APIs answer in TU x RJM's shapes (the WA envelope for the bot reply, flat
// {status, link} / {error, code} for the rest) with lowercase codes, so the same Infobip journey can call either.
const (
	waCodeInvalidRequest  = "invalid_request"
	waCodeInvalidMobile   = "invalid_mobile"
	waCodeTooManyRequests = "too_many_requests"
	waCodeUnavailable     = "unavailable"

	waMsgInvalidMobile = "mobile must be a mobile number in international format"
	waMsgTooMany       = "Too many requests for this number. Please try again later."
	waMsgUnavailable   = "Service temporarily unavailable. Please try again shortly."
)

// WAOptions turns the WhatsApp journey APIs on. Nil (no WA_API_KEY) leaves them off.
type WAOptions struct {
	Service    *app.WhatsAppService
	APIKey     string // bot reply and contact
	AccountKey string // register and link (they mint login links)
	BasePath   string
	Limits     WALimits
}

// WALimits are per-number allowances, one per API.
type WALimits struct{ CampaignEntry, Entry, Register, Link Limit }

type waHandlers struct {
	o       WAOptions
	limiter port.RateLimiter
}

// waLimitFailure says what a per-number limit does when it can't be counted: the read-only APIs let the call through
// (they issue nothing), the ones that mint links refuse it.
type waLimitFailure int

const (
	waLimitFailOpen waLimitFailure = iota
	waLimitFailClosed
)

// ---- POST {base}/WACampaign/Entry

func (h waHandlers) campaignEntry(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req dto.WACampaignEntryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		waEnvelopeFail(c, http.StatusBadRequest, "the request body is not valid JSON", "")
		return
	}
	mobile := string(req.MobileNo)
	if !domain.ValidWAMobile(mobile) {
		waEnvelopeFail(c, http.StatusBadRequest, "mobileNo must be a mobile number in international format", "")
		return
	}
	if ok, retry := h.allow(c, "wa_campaign_entry", mobile, h.o.Limits.CampaignEntry, waLimitFailOpen); !ok {
		setRetryAfter(c, retry)
		waEnvelopeFail(c, http.StatusTooManyRequests, waMsgTooMany, waCodeTooManyRequests)
		return
	}
	r := h.o.Service.Reply(c.Request.Context(), app.WAReplyRequest{Mobile: mobile, Message: req.Message, Language: req.Language})
	slog.InfoContext(c.Request.Context(), "whatsapp campaign entry", "request_id", middleware.RequestID(c),
		"phase", r.Phase, "message_key", r.MessageKey, "source_id", r.SourceID, "indian", r.IndianNumber)
	c.PureJSON(http.StatusOK, waEnvelope(http.StatusOK, dto.WAEntryReply{
		Phase: string(r.Phase), MessageKey: r.MessageKey, Send: r.Send, Text: r.Text, ImageURL: r.ImageURL, Link: r.Link,
		SourceID: r.SourceID, IndianNumber: r.IndianNumber, LaunchAt: r.LaunchAt,
	}, "OK", ""))
}

// ---- POST {base}/wiab/wa/entry

func (h waHandlers) contact(c *gin.Context) {
	var req dto.WAContactRequest
	if !h.bindFlat(c, &req) || !validWAMobile(c, string(req.Mobile)) {
		return
	}
	if ok, retry := h.allow(c, "wa_entry", string(req.Mobile), h.o.Limits.Entry, waLimitFailOpen); !ok {
		waTooMany(c, retry)
		return
	}
	r, err := h.o.Service.Contact(c.Request.Context(), app.WAContactRequest{
		Mobile: string(req.Mobile), WAName: req.WAName, Message: req.Message, Ad: waAd(req.WAAdFields),
	})
	if err != nil {
		// The service still answered (new, with the link): a welcome beats silence in the chat.
		slog.ErrorContext(c.Request.Context(), "whatsapp contact: could not record, answered anyway",
			"request_id", middleware.RequestID(c), "error", err)
	}
	slog.InfoContext(c.Request.Context(), "whatsapp contact", "request_id", middleware.RequestID(c),
		"status", r.Status, "source_id", r.SourceID)
	c.PureJSON(http.StatusOK, dto.WAStatus{Status: string(r.Status), Link: r.Link})
}

// ---- POST {base}/wiab/wa/register

func (h waHandlers) register(c *gin.Context) {
	var req dto.WARegisterRequest
	if !h.bindFlat(c, &req) || !validWAMobile(c, string(req.Mobile)) {
		return
	}
	if !h.allowAccount(c, "wa_register", string(req.Mobile), h.o.Limits.Register) {
		return
	}
	r, err := h.o.Service.Register(c.Request.Context(), app.WARegisterRequest{
		Mobile: string(req.Mobile), WAName: req.WAName, Language: req.Language, Message: req.Message,
		Consent: req.Consent, Ad: waAd(req.WAAdFields),
	})
	h.accountReply(c, "whatsapp register", r, err)
}

// ---- POST {base}/wiab/wa/link

func (h waHandlers) link(c *gin.Context) {
	var req dto.WALinkRequest
	if !h.bindFlat(c, &req) || !validWAMobile(c, string(req.Mobile)) {
		return
	}
	if !h.allowAccount(c, "wa_link", string(req.Mobile), h.o.Limits.Link) {
		return
	}
	r, err := h.o.Service.Link(c.Request.Context(), string(req.Mobile))
	h.accountReply(c, "whatsapp link", r, err)
}

// ---- helpers

func (h waHandlers) bindFlat(c *gin.Context, req any) bool {
	c.Header("Cache-Control", "no-store")
	if err := c.ShouldBindJSON(req); err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, dto.WAError{Error: "the request body is not valid JSON", Code: waCodeInvalidRequest})
		return false
	}
	return true
}

func validWAMobile(c *gin.Context, mobile string) bool {
	if domain.ValidWAMobile(mobile) {
		return true
	}
	c.AbortWithStatusJSON(http.StatusBadRequest, dto.WAError{Error: waMsgInvalidMobile, Code: waCodeInvalidMobile})
	return false
}

func (h waHandlers) allowAccount(c *gin.Context, api, mobile string, l Limit) bool {
	ok, retry := h.allow(c, api, mobile, l, waLimitFailClosed)
	if ok {
		return true
	}
	if retry < 0 {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, dto.WAError{Error: waMsgUnavailable, Code: waCodeUnavailable})
		return false
	}
	waTooMany(c, retry)
	return false
}

// allow counts one call for this number. retry < 0 means the limit could not be counted and the call is refused.
// 9876543210, 919876543210 and +91 98765-43210 are one number.
func (h waHandlers) allow(c *gin.Context, api, mobile string, l Limit, onFailure waLimitFailure) (allowed bool, retryAfterSeconds int) {
	key := domain.WAMobileDigits(mobile)
	if m, ok := domain.IndianWAMobile(mobile); ok {
		key = m.String()
	}
	ok, retry, err := h.limiter.Allow(c.Request.Context(), api+":"+key, l.Requests, l.Window)
	if err != nil {
		slog.WarnContext(c.Request.Context(), "whatsapp per-number limit unavailable", "api", api, "error", err)
		return onFailure == waLimitFailOpen, -1
	}
	return ok, int(retry.Seconds()) + 1
}

func (h waHandlers) accountReply(c *gin.Context, event string, r app.WAAccountResult, err error) {
	if err != nil {
		de := domain.AsError(err)
		status, body := statusFor(de.Kind), dto.WAError{Error: de.Message, Code: strings.ToLower(string(de.Code))}
		if de.Kind == domain.KindInternal {
			slog.ErrorContext(c.Request.Context(), event+" failed", "request_id", middleware.RequestID(c), "error", err)
			body = dto.WAError{Error: "Internal server error"}
		}
		if de.Kind == domain.KindUnavailable {
			body.Code = waCodeUnavailable
		}
		c.AbortWithStatusJSON(status, body)
		return
	}
	slog.InfoContext(c.Request.Context(), event, "request_id", middleware.RequestID(c), "status", r.Status)
	c.PureJSON(http.StatusOK, dto.WAStatus{Status: string(r.Status), Link: r.Link})
}

func waTooMany(c *gin.Context, retry int) {
	setRetryAfter(c, retry)
	c.AbortWithStatusJSON(http.StatusTooManyRequests, dto.WAError{Error: waMsgTooMany, Code: waCodeTooManyRequests})
}

func setRetryAfter(c *gin.Context, seconds int) {
	if seconds > 0 {
		c.Header("Retry-After", strconv.Itoa(seconds))
	}
}

func waAd(f dto.WAAdFields) domain.WAAd {
	return domain.CleanWAAd(string(f.CtwaClid), string(f.AdID), string(f.Campaign))
}

func waEnvelope(status int, data any, message, code string) dto.WAEnvelope {
	ok := status >= 200 && status < 300
	return dto.WAEnvelope{Data: data, Failed: !ok, Message: message, Succeeded: ok, StatusCode: status, Code: code}
}

func waEnvelopeFail(c *gin.Context, status int, message, code string) {
	c.AbortWithStatusJSON(status, waEnvelope(status, nil, message, code))
}

// ---- POST /backend/api/v1/auth/login-link: the site's side of the Participate Now link

func (h handlers) loginLink(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req dto.LoginLinkRequest
	if !bind(c, &req) {
		return
	}
	s, err := h.s.Auth.LoginWithLink(c.Request.Context(), strings.ToLower(req.Token))
	if err != nil {
		fail(c, err)
		return
	}
	ok(c, sessionDTO(s))
}
