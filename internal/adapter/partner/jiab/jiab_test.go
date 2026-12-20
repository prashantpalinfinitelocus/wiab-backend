package jiab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const (
	testKey    = "test-partner-key"
	testMobile = domain.Mobile("9876543210")
	testName   = "Asha Verma"
	testSite   = "https://jiab.example"
	testToken  = "abcDEF123"
)

type fakeJIAB struct {
	t       *testing.T
	status  int
	body    string
	delay   time.Duration
	gotReq  initiateRequest
	gotKey  string
	gotPath string
}

func (f *fakeJIAB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.gotKey, f.gotPath = r.Header.Get(apiKeyHeader), r.URL.Path
	require.NoError(f.t, json.NewDecoder(r.Body).Decode(&f.gotReq))
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if f.gotKey != testKey {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Unauthorized Access"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.status)
	_, _ = w.Write([]byte(f.body))
}

func envelope(redirect string) string {
	return fmt.Sprintf(`{"success":true,"status":200,"message":"Request successful","data":{"sso_token":%q,"redirect_url":%q,"expires_in":300,"expires_at":"2027-01-01T00:05:00Z"}}`,
		testToken, redirect)
}

func newClient(t *testing.T, f *fakeJIAB, key string, timeout time.Duration) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(Config{APIBaseURL: srv.URL + "/main/api/v1/", SiteURL: testSite, APIKey: key, Timeout: timeout})
	require.NoError(t, err)
	return c
}

func TestLogin(t *testing.T) {
	good := testSite + "?sso_token=" + testToken
	cases := []struct {
		name    string
		key     string
		status  int
		body    string
		delay   time.Duration
		want    string
		wantErr error
	}{
		{name: "envelope", status: 200, body: envelope(good), want: good},
		{name: "envelope with path", status: 200, body: envelope(testSite + "/home?sso_token=" + testToken), want: testSite + "/home?sso_token=" + testToken},
		{name: "bare object", status: 200, body: fmt.Sprintf(`{"sso_token":%q,"redirect_url":%q}`, testToken, good), want: good},
		{name: "host case differs", status: 200, body: envelope("https://JIAB.example?sso_token=" + testToken), want: "https://JIAB.example?sso_token=" + testToken},
		{name: "wrong key", key: "nope", wantErr: domain.ErrPartnerSSOOff},
		{name: "server error", status: 500, body: `{"success":false}`, wantErr: domain.ErrPartnerUnavailable},
		{name: "validation error", status: 400, body: `{"success":false,"code":"VALIDATION"}`, wantErr: domain.ErrPartnerUnavailable},
		{name: "timeout", status: 200, body: envelope(good), delay: 200 * time.Millisecond, wantErr: domain.ErrPartnerUnavailable},
		{name: "success false", status: 200, body: `{"success":false,"data":{"redirect_url":"` + good + `"}}`, wantErr: domain.ErrPartnerUnavailable},
		{name: "not json", status: 200, body: `<html>`, wantErr: domain.ErrPartnerUnavailable},
		{name: "empty data", status: 200, body: `{"success":true,"data":{}}`, wantErr: domain.ErrPartnerUnavailable},
		{name: "other host", status: 200, body: envelope("https://evil.example?sso_token=" + testToken), wantErr: domain.ErrPartnerUnavailable},
		{name: "lookalike host", status: 200, body: envelope("https://jiab.example.evil.example?sso_token=" + testToken), wantErr: domain.ErrPartnerUnavailable},
		{name: "userinfo", status: 200, body: envelope("https://jiab.example@evil.example?sso_token=" + testToken), wantErr: domain.ErrPartnerUnavailable},
		{name: "downgraded scheme", status: 200, body: envelope("http://jiab.example?sso_token=" + testToken), wantErr: domain.ErrPartnerUnavailable},
		{name: "relative", status: 200, body: envelope("/?sso_token=" + testToken), wantErr: domain.ErrPartnerUnavailable},
		{name: "javascript", status: 200, body: envelope("javascript:alert(1)//?sso_token=x"), wantErr: domain.ErrPartnerUnavailable},
		{name: "missing token", status: 200, body: envelope(testSite + "/"), wantErr: domain.ErrPartnerUnavailable},
		{name: "empty token", status: 200, body: envelope(testSite + "?sso_token="), wantErr: domain.ErrPartnerUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := testKey
			if tc.key != "" {
				key = tc.key
			}
			f := &fakeJIAB{t: t, status: tc.status, body: tc.body, delay: tc.delay}
			c := newClient(t, f, key, 100*time.Millisecond)
			got, err := c.Login(context.Background(), testMobile, testName)
			assert.Equal(t, "/main/api/v1"+initiatePath, f.gotPath)
			assert.Equal(t, initiateRequest{PhoneNumber: "9876543210", Name: testName}, f.gotReq)
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
				assert.Empty(t, got)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestLoginDoesNotFollowRedirects(t *testing.T) {
	var leaked string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = r.Header.Get(apiKeyHeader) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c, err := New(Config{APIBaseURL: srv.URL, SiteURL: testSite, APIKey: testKey})
	require.NoError(t, err)

	_, err = c.Login(context.Background(), testMobile, testName)
	assert.ErrorIs(t, err, domain.ErrPartnerUnavailable)
	assert.Empty(t, leaked)
}

func TestNewRejectsBadConfig(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no key":       {APIBaseURL: "https://api.example", SiteURL: testSite},
		"bad base":     {APIBaseURL: "api.example", SiteURL: testSite, APIKey: testKey},
		"bad site":     {APIBaseURL: "https://api.example", SiteURL: "ftp://jiab.example", APIKey: testKey},
		"site no host": {APIBaseURL: "https://api.example", SiteURL: "https://", APIKey: testKey},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(cfg)
			assert.Error(t, err)
		})
	}
}
