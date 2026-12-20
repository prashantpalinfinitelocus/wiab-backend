package domain

import (
	"regexp"
	"strings"
)

// Address is the postal address on the profile (Figma PA1 3805:28673). Every field is optional there; the prize claim
// asks for its own copy (ClaimDetails), so a wrong profile address never blocks a delivery.
type Address struct {
	Line1    string
	Line2    string
	Landmark string
	Pincode  string
	State    string
}

// addressSpecial are the characters the profile form refuses in address text (Figma PA1b 3830:19685).
var addressSpecial = regexp.MustCompile(`[#@!$%^*_+=<>{}\[\]~` + "`" + `|\\]`)

// Normalize tidies the spaces and checks each field; empty fields pass and clear the value.
func (a Address) Normalize() (Address, error) {
	tidy := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	a.Line1, a.Line2, a.Landmark, a.State = tidy(a.Line1), tidy(a.Line2), tidy(a.Landmark), tidy(a.State)
	a.Pincode = strings.TrimSpace(a.Pincode)
	for _, f := range []struct{ v, name string }{{a.Line1, "address line 1"}, {a.Line2, "address line 2"}, {a.Landmark, "landmark"}, {a.State, "state"}} {
		if f.v == "" {
			continue
		}
		if len(f.v) > maxAddressField {
			return a, Validation(CodeInvalidInput, f.name+" is limited to 120 characters")
		}
		if addressSpecial.MatchString(f.v) {
			return a, Validation(CodeInvalidInput, f.name+": special characters like # @ ! are not allowed")
		}
	}
	if a.Pincode != "" && !pincodePattern.MatchString(a.Pincode) {
		return a, Validation(CodeInvalidInput, "pin code must be 6 digits")
	}
	return a, nil
}
