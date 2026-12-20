// Package httpapi is the inbound HTTP adapter: it translates requests into use-case calls and results into JSON.
package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/dto"
	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/httpapi/middleware"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

func ok(c *gin.Context, data any) { c.JSON(http.StatusOK, dto.Envelope{Success: true, Data: data}) }

func message(c *gin.Context, msg string) { ok(c, dto.Message{Message: msg}) }

// statusByKind maps each domain failure kind to its HTTP status; adding a kind is one entry here.
var statusByKind = map[domain.Kind]int{
	domain.KindValidation:   http.StatusBadRequest,
	domain.KindUnauthorized: http.StatusUnauthorized,
	domain.KindForbidden:    http.StatusForbidden,
	domain.KindNotFound:     http.StatusNotFound,
	domain.KindConflict:     http.StatusConflict,
	domain.KindRateLimited:  http.StatusTooManyRequests,
	domain.KindUnavailable:  http.StatusServiceUnavailable,
	domain.KindBadGateway:   http.StatusBadGateway,
}

func statusFor(k domain.Kind) int {
	if s, ok := statusByKind[k]; ok {
		return s
	}
	return http.StatusInternalServerError
}

// fail renders any error. Unexpected ones are logged with the request ID and shown to the client only as a generic message.
func fail(c *gin.Context, err error) {
	de := domain.AsError(err)
	msg := de.Message
	if de.Kind == domain.KindInternal {
		slog.ErrorContext(c.Request.Context(), "request failed", "request_id", middleware.RequestID(c), "path", domain.LogSafe(c.FullPath()), "error", err)
		msg = "Something went wrong. Please try again."
	}
	c.AbortWithStatusJSON(statusFor(de.Kind), dto.Envelope{Error: &dto.ErrorBody{Code: string(de.Code), Message: msg}})
}

// bind decodes and validates a JSON body, answering 400 itself on failure.
func bind(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		fail(c, domain.Validation(domain.CodeInvalidInput, describeBindError(err)))
		return false
	}
	return true
}

func describeBindError(err error) string {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) && len(verrs) > 0 {
		parts := make([]string, 0, len(verrs))
		for _, fe := range verrs {
			parts = append(parts, fmt.Sprintf("%s is invalid (%s)", strings.ToLower(fe.Field()), fe.Tag()))
		}
		return strings.Join(parts, "; ")
	}
	return "the request body is not valid JSON"
}

func userID(c *gin.Context) string { return middleware.UserID(c) }

func mapSlice[S, D any](in []S, f func(S) D) []D {
	out := make([]D, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func notFound() error { return domain.NotFound("route") }
