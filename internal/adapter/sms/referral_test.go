package sms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// captureInfobip answers like Infobip and keeps the request body.
func captureInfobip(t *testing.T) (*InfobipReferralSender, *map[string]any) {
	t.Helper()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"messages":[{"status":{"groupName":"PENDING"}}]}`))
	}))
	t.Cleanup(srv.Close)
	infobip := NewInfobipSender(InfobipConfig{BaseURL: srv.URL, APIKey: "k", Sender: "SPRITE", PrincipalEntityID: "e"})
	return NewInfobipReferralSender(infobip, "invite-tpl", "reminder-tpl"), &got
}

func TestInfobipReferralSenderSchedules(t *testing.T) {
	tests := []struct {
		name   string
		sendAt time.Time
		want   string // options.schedule.sendAt, "" for none
	}{
		{"now: no schedule", time.Time{}, ""},
		{"held until 9 AM IST", time.Date(2026, 12, 18, 9, 0, 0, 0, domain.IST), "2026-12-18T03:30:00.000+0000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, got := captureInfobip(t)
			if err := s.SendInvite(context.Background(), domain.Mobile("9000000003"), "hi", tt.sendAt); err != nil {
				t.Fatalf("SendInvite: %v", err)
			}
			options, _ := (*got)["options"].(map[string]any)
			schedule, _ := options["schedule"].(map[string]any)
			if sendAt, _ := schedule["sendAt"].(string); sendAt != tt.want {
				t.Fatalf("options.schedule.sendAt = %q, want %q (body %v)", sendAt, tt.want, *got)
			}
		})
	}
}
