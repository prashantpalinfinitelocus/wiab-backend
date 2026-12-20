package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// kindTokens parses a token string as its own kind ("user", "guest", ...), subject "p1"; "" is invalid.
type kindTokens struct{}

func (kindTokens) Issue(string, port.TokenKind, time.Duration) (string, error) { return "", nil }
func (kindTokens) Parse(raw string) (port.Claims, error) {
	if raw == "" {
		return port.Claims{}, errors.New("no token")
	}
	return port.Claims{Subject: "p1", Kind: port.TokenKind(raw)}, nil
}

func TestRequirePlayerAdmitsUsersAndGuests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		token  string
		status int
		want   domain.Player
	}{
		{"user", http.StatusOK, domain.Player{ID: "p1"}},
		{"guest", http.StatusOK, domain.Player{ID: "p1", Guest: true}},
		{"refresh", http.StatusUnauthorized, domain.Player{}},
		{"", http.StatusUnauthorized, domain.Player{}},
	}
	for _, tc := range cases {
		t.Run(tc.token, func(t *testing.T) {
			var got domain.Player
			r := gin.New()
			r.GET("/", RequirePlayer(kindTokens{}), func(c *gin.Context) { got = Player(c); c.Status(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.want, got)
		})
	}
}
