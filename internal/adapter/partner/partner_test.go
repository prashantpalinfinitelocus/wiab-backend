package partner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckRedirect(t *testing.T) {
	site, err := ParseSiteURL("https://jiab.example")
	require.NoError(t, err)
	for raw, ok := range map[string]bool{
		"https://jiab.example?sso_token=x":         true,
		"https://jiab.example/a/b?sso_token=x&l=1": true,
		"https://jiab.example:8443?sso_token=x":    false,
		"https://evil.example?sso_token=x":         false,
		"//evil.example?sso_token=x":               false,
		"https://jiab.example":                     false,
		"https://u:p@jiab.example?sso_token=x":     false,
		"%zz":                                      false,
	} {
		err := CheckRedirect(site, raw, "sso_token")
		assert.Equal(t, ok, err == nil, "%q: %v", raw, err)
	}
}

func TestCheckRedirectErrorHidesToken(t *testing.T) {
	site, _ := ParseSiteURL("https://jiab.example")
	err := CheckRedirect(site, "https://jiab.example/%zz?sso_token=secret", "sso_token")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")
}
