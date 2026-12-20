package sms

import (
	"strings"
	"testing"
)

func TestCheckInfobipAccepted(t *testing.T) {
	cases := []struct {
		name, body string
		wantErr    bool
	}{
		{"pending", `{"messages":[{"status":{"groupName":"PENDING","name":"PENDING_ACCEPTED"}}]}`, false},
		{"rejected", `{"messages":[{"status":{"groupName":"REJECTED","name":"REJECTED_DESTINATION","description":"bad number"}}]}`, true},
		{"odd body", `not json`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkInfobipAccepted(strings.NewReader(c.body))
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, want error %v", err, c.wantErr)
			}
		})
	}
}
