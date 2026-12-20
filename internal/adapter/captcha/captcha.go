// Package captcha verifies bot-protection tokens. Off is a no-op until the reCAPTCHA keys are issued; Recaptcha checks
// a v3 token with Google, including the action and a minimum score.
package captcha

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// Off accepts every request. bootstrap refuses it in production unless CAPTCHA_PROVIDER=none is set on purpose.
type Off struct{}

var _ port.CaptchaVerifier = Off{}

func (Off) Verify(context.Context, string, port.CaptchaAction, string) error { return nil }

const verifyURL = "https://www.google.com/recaptcha/api/siteverify"

type RecaptchaConfig struct {
	Secret   string
	MinScore float64
	Timeout  time.Duration
	// FailOpen lets requests through when Google cannot be reached, so an outage at Google is not an outage here.
	FailOpen bool
}

type Recaptcha struct {
	cfg    RecaptchaConfig
	client *http.Client
}

var _ port.CaptchaVerifier = (*Recaptcha)(nil)

func NewRecaptcha(cfg RecaptchaConfig) *Recaptcha {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	return &Recaptcha{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}
}

type siteverify struct {
	Success bool     `json:"success"`
	Score   float64  `json:"score"`
	Action  string   `json:"action"`
	Errors  []string `json:"error-codes"`
}

func (r *Recaptcha) Verify(ctx context.Context, token string, action port.CaptchaAction, remoteIP string) error {
	failed := domain.Forbidden(domain.CodeCaptchaFailed, "we couldn't verify you're human, please try again")
	if strings.TrimSpace(token) == "" || len(token) > 4096 {
		return failed
	}
	form := url.Values{"secret": {r.cfg.Secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return domain.Internal("captcha request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.client.Do(req)
	if err != nil {
		return r.unreachable(ctx, err)
	}
	defer resp.Body.Close()
	var out siteverify
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return r.unreachable(ctx, fmt.Errorf("decode siteverify: %w", err))
	}
	if !out.Success || out.Action != string(action) || out.Score < r.cfg.MinScore {
		slog.WarnContext(ctx, "captcha rejected", "action", action, "score", out.Score, "errors", out.Errors)
		return failed
	}
	return nil
}

func (r *Recaptcha) unreachable(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "captcha verification unavailable", "error", err, "fail_open", r.cfg.FailOpen)
	if r.cfg.FailOpen {
		return nil
	}
	return domain.Unavailable("please try again in a moment")
}
