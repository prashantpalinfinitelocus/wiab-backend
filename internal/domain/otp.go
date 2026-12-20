package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"
)

// OTP limits keep the login pop-up from being used as an SMS cannon or a guessing oracle.
const (
	OTPLength         = 6
	OTPTTL            = 5 * time.Minute
	OTPMaxAttempts    = 5
	OTPResendCooldown = 30 * time.Second
	OTPMaxPerHour     = 5
	OTPRateWindow     = time.Hour
)

type OTPChallenge struct {
	ID         string
	Mobile     Mobile
	CodeHash   string
	ExpiresAt  time.Time
	Attempts   int
	ConsumedAt *time.Time
	CreatedAt  time.Time
}

// NewOTPCode returns a uniformly random numeric code of OTPLength digits.
func NewOTPCode() (string, error) {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(OTPLength), nil)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", OTPLength, n), nil
}

func HashOTP(pepper string, mobile Mobile, code string) string {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(mobile.String() + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// CheckResend rejects a new request that comes too soon after the last one.
func CheckResend(last *OTPChallenge, sentInWindow int, now time.Time) error {
	if last != nil && now.Sub(last.CreatedAt) < OTPResendCooldown {
		return RateLimited(CodeOTPRateLimited, "please wait before requesting another OTP")
	}
	if sentInWindow >= OTPMaxPerHour {
		return RateLimited(CodeOTPRateLimited, "too many OTP requests, try again later")
	}
	return nil
}

// Verify checks a submitted code against the challenge. The caller persists the attempt count either way.
func (c *OTPChallenge) Verify(pepper, code string, now time.Time) error {
	switch {
	case c.ConsumedAt != nil || now.After(c.ExpiresAt):
		return Validation(CodeOTPExpired, "this OTP has expired, request a new one")
	case c.Attempts >= OTPMaxAttempts:
		return RateLimited(CodeOTPTooManyAttempts, "too many wrong attempts, request a new OTP")
	}
	c.Attempts++
	want := HashOTP(pepper, c.Mobile, code)
	if subtle.ConstantTimeCompare([]byte(want), []byte(c.CodeHash)) != 1 {
		return Validation(CodeOTPInvalid, "the OTP you entered is incorrect")
	}
	c.ConsumedAt = &now
	return nil
}

// OTPBypass maps QA test numbers to a fixed OTP. Logging in with one needs no SMS and no rate limit, like the
// Thunderzone test number. It is configuration, so it can be switched off or changed without a code change.
type OTPBypass map[Mobile]string

// ParseOTPBypass reads "mobile:otp,mobile:otp". An empty spec means no bypass numbers.
func ParseOTPBypass(spec string) (OTPBypass, error) {
	out := OTPBypass{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		rawMobile, otp, ok := strings.Cut(pair, ":")
		if !ok {
			return nil, fmt.Errorf("bypass entry %q must look like mobile:otp", pair)
		}
		mobile, err := ParseMobile(rawMobile)
		if err != nil {
			return nil, fmt.Errorf("bypass entry %q: %w", pair, err)
		}
		if len(otp) != OTPLength || strings.Trim(otp, "0123456789") != "" {
			return nil, fmt.Errorf("bypass entry %q: the OTP must be %d digits", pair, OTPLength)
		}
		out[mobile] = otp
	}
	return out, nil
}

// Code returns the fixed OTP for a bypass number.
func (b OTPBypass) Code(m Mobile) (string, bool) {
	code, ok := b[m]
	return code, ok
}

// Matches reports whether the mobile is a bypass number and code is its fixed OTP.
func (b OTPBypass) Matches(m Mobile, code string) bool {
	want, ok := b[m]
	return ok && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1
}

// Masked lists the bypass numbers safely, for the startup log.
func (b OTPBypass) Masked() []string {
	out := make([]string, 0, len(b))
	for m := range b {
		out = append(out, m.Masked())
	}
	return out
}
