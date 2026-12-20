package domain

import "testing"

func TestValidatePreferences(t *testing.T) {
	cases := []struct {
		name    string
		answers map[string]string
		ok      bool
	}{
		{"all three", map[string]string{"first_pick": VibeYes, "weekly": VibeNo, "lemon_lime": VibeYes}, true},
		{"one card answered", map[string]string{"weekly": VibeNo}, true},
		{"empty", map[string]string{}, false},
		{"unknown question", map[string]string{"q1": "music"}, false},
		{"old question ID", map[string]string{"frequency": "weekly"}, false},
		{"answer label instead of ID", map[string]string{"first_pick": "Yes"}, false},
		{"not yes or no", map[string]string{"lemon_lime": "maybe"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePreferences(tc.answers); (err == nil) != tc.ok {
				t.Fatalf("ValidatePreferences(%v) = %v, want ok=%v", tc.answers, err, tc.ok)
			}
		})
	}
}
