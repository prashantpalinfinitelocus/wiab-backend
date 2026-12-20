package security

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
)

func TestParseKeepsTheTokenKind(t *testing.T) {
	j := NewJWTIssuer("test-secret-test-secret-test-secret", "wiab")
	for _, kind := range []port.TokenKind{port.TokenUser, port.TokenGuest} {
		raw, err := j.Issue("p1", kind, time.Hour)
		require.NoError(t, err)
		claims, err := j.Parse(raw)
		require.NoError(t, err)
		assert.Equal(t, kind, claims.Kind)
		assert.Equal(t, "p1", claims.Subject)
	}
	raw, err := j.Issue("p1", port.TokenKind("admin"), time.Hour)
	require.NoError(t, err)
	_, err = j.Parse(raw)
	assert.Error(t, err, "a kind this issuer never signs is refused")
}
