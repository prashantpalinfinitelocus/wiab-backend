package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPartnerDisplayName(t *testing.T) {
	long := strings.Repeat("ab", PartnerNameMaxRunes)
	for in, want := range map[string]string{
		"Asha Verma":       "Asha Verma",
		"  Asha   Verma  ": "Asha Verma",
		"Al":               "Al",
		"A":                PartnerFallbackName,
		"  ":               PartnerFallbackName,
		"":                 PartnerFallbackName,
		"अ":                PartnerFallbackName,
		"अआ":               "अआ",
		long:               long[:PartnerNameMaxRunes],
	} {
		assert.Equal(t, want, PartnerDisplayName(in), "name %q", in)
	}
}
