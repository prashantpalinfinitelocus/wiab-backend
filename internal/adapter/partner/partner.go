// Package partner holds what every partner sign-in adapter shares; each partner lives in its own subpackage.
package partner

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// Off is a partner whose sign-in is not configured (no API key yet): every login is domain.ErrPartnerSSOOff.
type Off struct{}

var _ port.PartnerSSO = Off{}

func (Off) Login(context.Context, domain.Mobile, string) (string, error) {
	return "", domain.ErrPartnerSSOOff
}

// ParseSiteURL parses a partner site URL, which must be absolute http(s) with a host.
func ParseSiteURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("must be an absolute http(s) URL, got %q", raw)
	}
	return u, nil
}

// CheckRedirect accepts a partner redirect only when it stays on the partner's own site (same scheme and host) and
// carries a non-empty tokenParam, so a compromised or misconfigured partner response can't make this an open redirect.
func CheckRedirect(site *url.URL, raw, tokenParam string) error {
	u, err := url.Parse(raw)
	if err != nil {
		// Not wrapped: url.Error repeats the whole URL, token included.
		return errors.New("redirect is not a URL")
	}
	if !strings.EqualFold(u.Scheme, site.Scheme) || !strings.EqualFold(u.Host, site.Host) || u.User != nil {
		return fmt.Errorf("redirect leaves the partner site (scheme %q host %q)", u.Scheme, u.Host)
	}
	if strings.TrimSpace(u.Query().Get(tokenParam)) == "" {
		return fmt.Errorf("redirect has no %s", tokenParam)
	}
	return nil
}
