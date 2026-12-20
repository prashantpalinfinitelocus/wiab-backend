package domain

import (
	"testing"
	"time"
)

func TestExtractSourceID(t *testing.T) {
	cases := []struct{ msg, want string }{
		{"Hi [WIAB-Q1]", "WIAB-Q1"},
		{"hi [wiab-pack-01]", "WIAB-PACK-01"},
		{"[OLD-1] then [NEW-2]", "NEW-2"},
		{"[NEW-2] then [bad id!]", "NEW-2"},
		{"just hello", SourceIDOrganic},
		{"call me [9876543210]", SourceIDOrganic}, // a phone number, not a source
		{"[A]", SourceIDOrganic},                  // too short
		{"", SourceIDOrganic},
	}
	for _, tc := range cases {
		if got := ExtractSourceID(tc.msg); got != tc.want {
			t.Errorf("ExtractSourceID(%q) = %q, want %q", tc.msg, got, tc.want)
		}
	}
}

func TestIndianWAMobile(t *testing.T) {
	cases := []struct {
		in   string
		want Mobile
		ok   bool
	}{
		{"919876543210", "9876543210", true},
		{"+91 98765-43210", "9876543210", true},
		{"915876543210", "", false}, // Indian mobiles start 6-9
		{"9876543210", "", false},   // no country code: not international format
		{"14155550123", "", false},
		{"447700900123", "", false},
	}
	for _, tc := range cases {
		got, ok := IndianWAMobile(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("IndianWAMobile(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidWAMobile(t *testing.T) {
	cases := map[string]bool{
		"919876543210": true, "+1 415 555 0123": true, "1234567": false, "1234567890123456": false, "91987654321O": false, "": false,
	}
	for in, want := range cases {
		if got := ValidWAMobile(in); got != want {
			t.Errorf("ValidWAMobile(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestCampaignWindowPhaseAt(t *testing.T) {
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, IST)
	end := time.Date(2027, 2, 1, 0, 0, 0, 0, IST)
	w := CampaignWindow{Start: start, End: end}
	cases := []struct {
		at   time.Time
		want WAPhase
	}{
		{start.Add(-time.Second), WAPhaseComingSoon},
		{start, WAPhaseLive},
		{end.Add(-time.Second), WAPhaseLive},
		{end, WAPhaseOver},
	}
	for _, tc := range cases {
		if got := w.PhaseAt(tc.at); got != tc.want {
			t.Errorf("PhaseAt(%v) = %s, want %s", tc.at, got, tc.want)
		}
	}
	if got := (CampaignWindow{Start: start}).PhaseAt(end.AddDate(5, 0, 0)); got != WAPhaseLive {
		t.Errorf("no end: phase = %s, want live", got)
	}
}

func TestCleanWAAdAndName(t *testing.T) {
	ad := CleanWAAd(" clid.123 ", "120200000000000", "bad campaign!")
	if ad != (WAAd{CtwaClid: "clid.123", AdID: "120200000000000"}) || !ad.Present() {
		t.Errorf("CleanWAAd = %+v", ad)
	}
	if (WAAd{}).Present() {
		t.Error("empty ad reported present")
	}
	for in, want := range map[string]string{"  Riya   Sharma ": "Riya Sharma", "🙂🙂": "", "12345": "", "R": ""} {
		if got := CleanWAName(in); got != want {
			t.Errorf("CleanWAName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseWALanguage(t *testing.T) {
	for in, want := range map[string]bool{"": true, "en": true, "HI": true, "te": false, "fr": false} {
		if _, ok := ParseWALanguage(in); ok != want {
			t.Errorf("ParseWALanguage(%q) ok = %v, want %v", in, ok, want)
		}
	}
}

func TestCompleteFromWhatsApp(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, IST)
	earlier := now.Add(-time.Hour)
	cases := []struct {
		name        string
		user        User
		waName      string
		wantName    string
		wantAvatar  string
		wantTerms   time.Time
		wantChanged bool
	}{
		{"new user, WhatsApp name", User{}, "Riya", "Riya", WADefaultAvatar, now, true},
		{"new user, no name", User{}, "", "", WADefaultAvatar, now, true},
		{"OTP user mid sign-up keeps their name", User{Name: "Kept", TermsAcceptedAt: &earlier}, "Riya", "Kept", WADefaultAvatar, earlier, true},
		{"finished profile untouched", User{Name: "Kept", Avatar: "face-3", TermsAcceptedAt: &earlier, ProfileCompleted: true}, "Riya", "Kept", "face-3", earlier, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := tc.user
			changed := u.CompleteFromWhatsApp(tc.waName, now)
			if changed != tc.wantChanged || !u.ProfileCompleted || u.Name != tc.wantName || u.Avatar != tc.wantAvatar ||
				u.TermsAcceptedAt == nil || !u.TermsAcceptedAt.Equal(tc.wantTerms) {
				t.Fatalf("changed=%v user=%+v", changed, u)
			}
		})
	}
}
