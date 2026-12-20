// Package sms delivers OTP codes: a logging sender for development and Infobip for real delivery.
package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Infinite-Locus-Product/wiab-be/internal/app/port"
	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

// LogSender writes the code to the log instead of sending it. Never use it in production: it exposes OTPs.
type LogSender struct{}

var _ port.OTPSender = LogSender{}

func (LogSender) Send(ctx context.Context, mobile domain.Mobile, code string) error {
	slog.WarnContext(ctx, "OTP (log sender, not delivered)", "mobile", mobile.Masked(), "otp", code)
	return nil
}

// InfobipConfig is the DLT-registered SMS. For now it reuses the Sprite Joke-in-a-Bottle OTP template, so Message must
// match that approved text exactly and contain one %s for the OTP.
type InfobipConfig struct {
	BaseURL           string
	APIKey            string
	Sender            string
	PrincipalEntityID string
	TemplateID        string
	Message           string
	Timeout           time.Duration
}

type InfobipSender struct {
	cfg    InfobipConfig
	client *http.Client
}

var _ port.OTPSender = (*InfobipSender)(nil)

func NewInfobipSender(cfg InfobipConfig) *InfobipSender {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &InfobipSender{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}
}

type infobipMessage struct {
	From         string              `json:"from"`
	Destinations []map[string]string `json:"destinations"`
	Content      map[string]string   `json:"content"`
	Options      map[string]any      `json:"options"`
}

func (s *InfobipSender) Send(ctx context.Context, mobile domain.Mobile, code string) error {
	return s.sendText(ctx, mobile, fmt.Sprintf(s.cfg.Message, code), s.cfg.TemplateID, time.Time{})
}

// infobipSendAtLayout is Infobip's yyyy-MM-dd'T'HH:mm:ss.SSSZ.
const infobipSendAtLayout = "2006-01-02T15:04:05.000-0700"

// sendText sends one SMS under a DLT content template. An empty templateID leaves it out, for templates not yet
// registered (Infobip then applies the account's default DLT handling). A non-zero sendAt has Infobip hold the message
// and send it then (options.schedule.sendAt, up to 180 days ahead).
func (s *InfobipSender) sendText(ctx context.Context, mobile domain.Mobile, text, templateID string, sendAt time.Time) error {
	dlt := map[string]string{"principalEntityId": s.cfg.PrincipalEntityID}
	if templateID != "" {
		dlt["contentTemplateId"] = templateID
	}
	msg := infobipMessage{
		From:         s.cfg.Sender,
		Destinations: []map[string]string{{"to": "91" + mobile.String()}},
		Content:      map[string]string{"text": text},
		Options:      map[string]any{"regional": map[string]any{"indiaDlt": dlt}},
	}
	payload := map[string]any{"messages": []infobipMessage{msg}}
	if !sendAt.IsZero() {
		payload["options"] = map[string]any{"schedule": map[string]string{"sendAt": sendAt.UTC().Format(infobipSendAtLayout)}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode infobip payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.BaseURL+"/sms/3/messages", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build infobip request: %w", err)
	}
	req.Header.Set("Authorization", "App "+s.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("infobip request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("infobip status %d: %s", resp.StatusCode, detail)
	}
	return checkInfobipAccepted(resp.Body)
}

// infobipRejected is Infobip's status group for a message it refused up front (bad DLT template, sender, number).
const infobipRejected = "REJECTED"

// checkInfobipAccepted reads the per-message statuses: Infobip answers 200 even when it rejects a message.
func checkInfobipAccepted(body io.Reader) error {
	var out struct {
		Messages []struct {
			Status struct {
				GroupName   string `json:"groupName"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"status"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&out); err != nil {
		return nil // accepted with an unexpected body; nothing to report
	}
	for _, m := range out.Messages {
		if m.Status.GroupName == infobipRejected {
			return fmt.Errorf("infobip rejected the message: %s (%s)", m.Status.Name, m.Status.Description)
		}
	}
	return nil
}
