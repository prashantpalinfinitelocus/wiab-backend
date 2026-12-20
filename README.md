# wiab-be

Go API for the Sprite "What's in a Bottle" campaign and its Fresh Tap game. Hexagonal layout:
`internal/domain` (rules, no I/O) → `internal/app` (use cases, ports) → `internal/adapter/*`
(Postgres via GORM, HTTP via Gin, Infobip SMS, reCAPTCHA, rate limits) → `internal/bootstrap`.
`internal/architecture_test.go` enforces the layering.

## Run

    cp .env.example .env      # set DB_PASSWORD, JWT_SECRET_KEY, OTP_PEPPER
    docker compose up -d --build
    curl localhost:8130/healthz

Routes live under `/backend/api/v1` (see `internal/adapter/httpapi/router.go`).

## Fresh Tap is server-authoritative

A run is 17 rule cards, about 5:13. Two plain learning rounds open it (tap one sticker, then tap a lane); the other
15 kinds come in a new order every run, each with two modifiers. The cards, beat patterns and modifiers are dealt from
the run's secret seed, so playing again never repeats a set. The day's music sequence is keyed by a server secret
(`GAME_DAY_SECRET`, else derived from the JWT secret). Every bubble (its path, any gravity flip) comes from a secret per-run seed
and is never sent ahead: the client only sees bubbles 2.5 s ahead, with opaque HMAC ids. The client reports taps
`{b, t}`; the server checks each (known, revealed, on screen, not too fast, not too many, not
replayed: `seq` must be last+1), settles hits and misses in time order 1.5 s behind, and owns score,
lives, streaks, pauses and the end. Runs that look automated are flagged and earn nothing.

## Refer a friend

Routes (bearer token, signed-up players only), under `/backend/api/v1`:

| Method | Path | Body | Data |
| --- | --- | --- | --- |
| GET | `/referrals` | | `code`, `daily_limit`, `left_today`, `reward_points`, `unseen_accepted`, `invite {applied, code}`, `referrals[]` (newest first) |
| POST | `/referrals` | `{mobile, captcha_token}` | `code`, `sms_sent`, `left_today`, `referral` |
| POST | `/referrals/{id}/remind` | | `sms_sent`, `referral` |
| POST | `/referrals/apply` | `{code}` | `applied` |
| POST | `/referrals/seen` | | `ok` |

`POST /me/signup` also takes an optional `invite_code`, applied in the same transaction (a wrong code fails the sign up
with the invite error). Rules live in `internal/domain/referral.go`: one 8-character code per referrer
(`ABCDEFGHJKMNPQRSTUVWXYZ23456789`, case-insensitive), 5 referrals per referrer per IST day, a number can be referred
once by anyone and not if it's already a signed-up player, up to 3 reminders per friend at most one per 24 h, up to 5
wrong codes per user per IST day, and 10 Chill Points (ledger reason `referral`) to the referrer when the friend applies
the code. There's no location check. Captcha action `refer`. SMS copy: `REFERRAL_SMS_TEXT`,
`REFERRAL_REMINDER_SMS_TEXT` (`{name}`, `{link}`, `{code}`), link base `PUBLIC_SITE_URL`; DLT template IDs
`INFOBIP_REFERRAL_TEMPLATE_ID` / `INFOBIP_REFERRAL_REMINDER_TEMPLATE_ID`. A failed SMS keeps the referral and returns
`sms_sent: false`. Tables `referrals`, `invite_codes` and `invite_failures` are created by the start-up auto-migration.

## Sign in to Joke in a Bottle (partner SSO)

`POST /partners/{partner}/sso` (bearer token, signed-up players only; partner `jiab`) calls JIAB's
`POST /auth/sso/initiate` with the player's mobile and name (`x-api-key: JIAB_SSO_API_KEY`) and answers
`{"redirect_url": "<JIAB_SITE_URL>?sso_token=…"}`, a single-use 5-minute link the web server redirects the browser to.
The redirect is accepted only on JIAB_SITE_URL's scheme and host and with a non-empty `sso_token`. Errors:
`PARTNER_UNKNOWN` 404, `PARTNER_SSO_OFF` 503 (no key, or JIAB rejected it), `PARTNER_UNAVAILABLE` 502, 10 per user
per minute. Env: `JIAB_API_BASE_URL`, `JIAB_SITE_URL`, `JIAB_SSO_API_KEY` (empty = off), `JIAB_SSO_TIMEOUT`.
A new partner is one adapter under `internal/adapter/partner/` and one `Register` in `bootstrap.partnerRegistry`.

## Test

    go test ./...
    WIAB_TEST_DB_DSN="host=127.0.0.1 port=5450 user=wiab password=... dbname=wiab_scratch sslmode=disable" \
        go test ./internal/adapter/postgres/   # repository tests; they drop every table, so use a scratch database
    PLAY_SECONDS=30 python3 scripts/e2e.py    # against a running API (BASE_URL, default http://localhost:8130)
