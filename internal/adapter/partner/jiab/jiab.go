// Package jiab signs a WIAB player in to Sprite Joke in a Bottle through its partner SSO API: WIAB posts the
// player's mobile and name with its partner API key, JIAB answers with a single-use, 5-minute sso_token link.
package jiab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/partner"
	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	initiatePath     = "/auth/sso/initiate"
	apiKeyHeader     = "x-api-key"
	tokenParam       = "sso_token"
	defaultTimeout   = 5 * time.Second
	maxResponseBytes = 64 << 10
)

type Config struct {
	APIBaseURL string // e.g. https://sprite-joke-in-a-bottle.coke2home.com/main/api/v1
	SiteURL    string // the JIAB frontend; the only place a returned redirect may point
	APIKey     string
	Timeout    time.Duration
}

type Client struct {
	endpoint string
	site     *url.URL
	apiKey   string
	http     *http.Client
}

var _ port.PartnerSSO = (*Client)(nil)

// New checks the URLs and builds the client. An empty key is a wiring mistake: use partner.Off instead.
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("jiab: API key is empty")
	}
	if _, err := partner.ParseSiteURL(cfg.APIBaseURL); err != nil {
		return nil, fmt.Errorf("jiab: API base URL %w", err)
	}
	site, err := partner.ParseSiteURL(cfg.SiteURL)
	if err != nil {
		return nil, fmt.Errorf("jiab: site URL %w", err)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &Client{
		endpoint: strings.TrimRight(cfg.APIBaseURL, "/") + initiatePath,
		site:     site,
		apiKey:   cfg.APIKey,
		http: &http.Client{
			Timeout: cfg.Timeout,
			// Never follow redirects: they would carry the API key to wherever JIAB (or a proxy) points.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type initiateRequest struct {
	PhoneNumber string `json:"phone_number"`
	Name        string `json:"name"`
}

type initiateData struct {
	SSOToken    string `json:"sso_token"`
	RedirectURL string `json:"redirect_url"`
}

// initiateResponse reads JIAB's envelope {success, status, message, data:{...}}; a bare {...} is accepted too.
type initiateResponse struct {
	Success *bool         `json:"success"`
	Data    *initiateData `json:"data"`
	initiateData
}

func (r initiateResponse) payload() initiateData {
	if r.Data != nil && r.Data.RedirectURL != "" {
		return *r.Data
	}
	return r.initiateData
}

func (c *Client) Login(ctx context.Context, mobile domain.Mobile, name string) (string, error) {
	log := slog.With("partner", domain.PartnerJIAB, "mobile", mobile.Masked())
	body, err := json.Marshal(initiateRequest{PhoneNumber: mobile.String(), Name: name})
	if err != nil {
		return "", domain.Internal("jiab sso request", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", domain.Internal("jiab sso request", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set(apiKeyHeader, c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		log.ErrorContext(ctx, "jiab sso unreachable", "error", err)
		return "", domain.ErrPartnerUnavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		log.ErrorContext(ctx, "jiab sso response unreadable", "status", resp.StatusCode, "error", err)
		return "", domain.ErrPartnerUnavailable
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		log.ErrorContext(ctx, "jiab rejected the partner API key; check JIAB_SSO_API_KEY", "status", resp.StatusCode)
		return "", domain.ErrPartnerSSOOff
	case resp.StatusCode != http.StatusOK:
		log.ErrorContext(ctx, "jiab sso failed", "status", resp.StatusCode)
		return "", domain.ErrPartnerUnavailable
	}

	var out initiateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		log.ErrorContext(ctx, "jiab sso response is not JSON", "error", err)
		return "", domain.ErrPartnerUnavailable
	}
	if out.Success != nil && !*out.Success {
		log.ErrorContext(ctx, "jiab sso answered success=false")
		return "", domain.ErrPartnerUnavailable
	}
	redirect := out.payload().RedirectURL
	if err := partner.CheckRedirect(c.site, redirect, tokenParam); err != nil {
		// The error names the scheme and host only, never the token.
		log.ErrorContext(ctx, "jiab sso redirect rejected", "error", err)
		return "", domain.ErrPartnerUnavailable
	}
	return redirect, nil
}
