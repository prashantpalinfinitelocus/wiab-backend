package domain

import "errors"

// Kind classifies a failure so adapters can map it to a transport status without knowing business rules.
type Kind int

const (
	KindInternal Kind = iota
	KindValidation
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	KindRateLimited
	KindUnavailable
	// KindBadGateway is a failure of a partner service this API calls, not of this API.
	KindBadGateway
)

// Code is the stable, machine-readable reason the web client switches on.
type Code string

const (
	CodeInternal           Code = "INTERNAL_ERROR"
	CodeInvalidInput       Code = "INVALID_INPUT"
	CodeUnauthorized       Code = "UNAUTHORIZED"
	CodeForbidden          Code = "FORBIDDEN"
	CodeNotFound           Code = "NOT_FOUND"
	CodeConflict           Code = "CONFLICT"
	CodeTooManyRequests    Code = "TOO_MANY_REQUESTS"
	CodeServiceUnavailable Code = "SERVICE_UNAVAILABLE"
	CodeCaptchaFailed      Code = "CAPTCHA_FAILED"

	CodeOTPInvalid         Code = "OTP_INVALID"
	CodeOTPExpired         Code = "OTP_EXPIRED"
	CodeOTPTooManyAttempts Code = "OTP_TOO_MANY_ATTEMPTS"
	CodeOTPRateLimited     Code = "OTP_RATE_LIMITED"
	CodeTermsRequired      Code = "TERMS_REQUIRED"
	CodeProfileIncomplete  Code = "PROFILE_INCOMPLETE"
	CodeAccountBlocked     Code = "ACCOUNT_BLOCKED"
	CodeTokenInvalid       Code = "TOKEN_INVALID"
	CodeEmailTaken         Code = "EMAIL_TAKEN"

	CodeGameNotActive    Code = "GAME_NOT_ACTIVE"
	CodeGameOver         Code = "GAME_OVER"
	CodeGameDailyLimit   Code = "GAME_DAILY_LIMIT"
	CodeGameSyncOutOfSeq Code = "GAME_SYNC_OUT_OF_SEQUENCE"
	CodeGamePauseLimit   Code = "GAME_PAUSE_LIMIT"
	CodeGameTooManyTaps  Code = "GAME_TOO_MANY_TAPS"
)

// Error is the only error type that crosses the use-case boundary on purpose.
type Error struct {
	Kind    Kind
	Code    Code
	Message string
	cause   error
}

func (e *Error) Error() string {
	if e.cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.cause }

// Is lets errors.Is match two Errors by code, so sentinels compare cleanly after wrapping.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func newError(kind Kind, code Code, msg string) *Error {
	return &Error{Kind: kind, Code: code, Message: msg}
}

func Validation(code Code, msg string) *Error { return newError(KindValidation, code, msg) }
func Unauthorized(code Code, msg string) *Error {
	return newError(KindUnauthorized, code, msg)
}
func Forbidden(code Code, msg string) *Error   { return newError(KindForbidden, code, msg) }
func NotFound(what string) *Error              { return newError(KindNotFound, CodeNotFound, what+" not found") }
func Conflict(code Code, msg string) *Error    { return newError(KindConflict, code, msg) }
func RateLimited(code Code, msg string) *Error { return newError(KindRateLimited, code, msg) }
func Unavailable(msg string) *Error {
	return newError(KindUnavailable, CodeServiceUnavailable, msg)
}

// Internal wraps an unexpected failure; the cause is logged, never shown to the client.
func Internal(msg string, cause error) *Error {
	return &Error{Kind: KindInternal, Code: CodeInternal, Message: msg, cause: cause}
}

// AsError returns the domain error inside err, or wraps it as an internal one.
func AsError(err error) *Error {
	var de *Error
	if errors.As(err, &de) {
		return de
	}
	return Internal("unexpected error", err)
}
