# WhatsApp journey API (Infobip) — Sprite What's in a Bottle

These are the APIs the Infobip WhatsApp journey calls, plus the site's sign-in for the **Participate Now** link.
The request and response shapes match TU x RJM's (`turjm-be`), so one journey set-up serves both.
The only change is that `rjm` becomes `wiab` in the paths.

| | Dev |
|---|---|
| Base URL | `https://www.spritewiab-dev.coke2home.com/backend/api` |
| Journey key (`x-api-key`) | Secret Manager `WA_API_KEY` (project `ai0017376-wia-wiab-dev`) |
| Account key (`x-api-key`) | Secret Manager `WA_ACCOUNT_API_KEY` (register and link only) |

The routes exist only when `WA_API_KEY` is set. `WA_ACCOUNT_API_KEY` falls back to `WA_API_KEY` when it is unset.

## The journey

```
user messages the bot ──► POST /WACampaign/Entry      bot reply text for the phase (+ site link with ?src=)
                     └──► POST /wiab/wa/entry         new | repeat | registered | non_indian
"Participate Now"    ──► POST /wiab/wa/register      consent → account → one-time login link
returning user       ──► POST /wiab/wa/link          fresh one-time login link (or "new": no account)
user taps the link   ──► site /login/<token> ──► POST /v1/auth/login-link ──► signed in
                          straight home, signed in (no sign-up screen), sso_login_success sent
```

## Common rules

- **Mobile numbers:** international format, as a string or a JSON number. `+`, spaces and `-` are ignored, so
  `919876543210`, `+91 98765-43210` and `919876543210` (number) are the same number.
  - The number must have 8–15 digits and no letters. Otherwise the answer is 400 `invalid_mobile`.
  - Only Indian mobiles take part: 12 digits, starting `91`, then a digit from 6 to 9. Anything else answers
    `non_indian`. A 10-digit number without `91` is **non_indian**.
- **Source ID:** the last bracketed tag in the message, such as `Hi [WIAB-QR1]` → `WIAB-QR1`.
  - The tag is 2–32 characters of `A-Z 0-9 -`, case-insensitive, with at most 6 digits, so a phone number isn't
    mistaken for a tag.
  - With no tag, the source ID is `WA-ORGANIC`.
- **Ad fields** (`ctwa_clid`, `ad_id`, `campaign`): from Click-to-WhatsApp ads, as a string or a number.
  - Values are kept when they are at most 128 characters of `A-Z a-z 0-9 . _ : -`.
  - An invalid value is dropped, never an error.
- **Per-number limits** use a fixed window of 10 minutes:

  | API | Calls per number |
  |---|---|
  | `/WACampaign/Entry` | 20 |
  | `/wiab/wa/entry` | 20 |
  | `/wiab/wa/register` | 5 |
  | `/wiab/wa/link` | 10 |

  - Over the limit, the answer is 429 `too_many_requests` with a `Retry-After` header.
  - If the limit can't be checked, register and link answer 503 `unavailable`. Entry and contact let the call
    through, because they issue nothing.
- **401 for a missing or wrong key:** `{"success": false, "error": "Invalid or missing API key"}`.

## POST /WACampaign/Entry  (journey key)

The bot's reply for the current campaign phase. It stores nothing.

```json
{ "mobileNo": "919876543210", "message": "Hi [WIAB-QR1]", "language": "en" }
```

`language` is `en` or `hi`; any other value falls back to `en`. Hindi copy falls back to English until it is approved.

**200**, in the envelope the journeys already parse:

```json
{
  "data": {
    "phase": "live",
    "messageKey": "live_reply",
    "send": true,
    "text": "Sprite What's in a Bottle is live! … https://www.spritewiab-dev.coke2home.com/?src=WIAB-QR1&utm_source=whatsapp&utm_medium=bot",
    "imageUrl": "",
    "link": "https://www.spritewiab-dev.coke2home.com/?src=WIAB-QR1&utm_source=whatsapp&utm_medium=bot",
    "sourceId": "WIAB-QR1",
    "indianNumber": true,
    "launchAt": "2026-12-01T00:00:00+05:30"
  },
  "failed": false, "message": "OK", "succeeded": true, "statusCode": 200,
  "page": 0, "totalPages": 0, "totalCount": 0, "hasPreviousPage": false, "hasNextPage": false
}
```

- `phase` is one of:
  - `coming_soon`: before `CAMPAIGN_START_DAY`.
  - `live`.
  - `over`: from `CAMPAIGN_END_DAY`, if it is set.
- `messageKey` is `coming_soon_reply`, `live_reply`, `over_reply`, or `non_indian_reply`.
  - For `non_indian_reply`, `link` is `""` and `indianNumber` is false.
- `send: false` means the message is switched off: the journey should send nothing.

**Errors** use the same envelope, with `data: null`:

| Status | Fields |
|---|---|
| 400 | `failed: true`, plus a `message` |
| 429 | adds `"code": "too_many_requests"` |

## POST /wiab/wa/entry  (journey key)

Says who the sender is and records the contact: first and last source, last ad, and message count.

```json
{ "mobile": "919876543210", "wa_name": "Riya", "message": "Hi [WIAB-QR1]",
  "ctwa_clid": "ARAk…", "ad_id": 120200000000001, "campaign": "wiab_launch" }
```

**200**: `{"status": "new" | "repeat" | "registered" | "non_indian", "link": "<site link with ?src=>"}`

| Status | Meaning |
|---|---|
| `new` | First message from this number. |
| `repeat` | The number has messaged before but has no account. |
| `registered` | The number has an account. `link` is the plain site link, never a login link. |
| `non_indian` | No `link`; nothing is stored. |

If the contact can't be stored, the answer is still `new` with the link: a welcome beats silence.
With `WA_CONTACT_STORE_ENABLED=false`, nothing is stored and every Indian number is `new`.

**Errors:** `{"error": "...", "code": "invalid_request" | "invalid_mobile" | "too_many_requests"}`

## POST /wiab/wa/register  (account key)

The user said yes to consent (18+ and the terms) in the chat. This creates the account, or reuses an existing one,
and returns the one-time Participate Now link.

```json
{ "mobile": "919876543210", "consent": true, "language": "en", "wa_name": "Riya",
  "message": "Hi [WIAB-QR1]", "ctwa_clid": "…", "ad_id": "…", "campaign": "…" }
```

**200**:

```json
{ "status": "registered",
  "link": "https://www.spritewiab-dev.coke2home.com/login/<64 hex>?utm_source=whatsapp&utm_medium=bot&utm_campaign=wiab&utm_content=sso_success" }
```

Or `{"status": "non_indian"}`.

- Sign-up is complete after this call, as in TU x RJM, so the link signs the user straight in with no sign-up screen.
  - Consent is recorded as the terms acceptance.
  - The name is set from `wa_name`, or else the name the contact came in with. A name the user already has is never
    changed. With no name, the user shows as "Player" on the leaderboard and can add one on their profile.
  - The avatar is `face-1` unless the user already has one; they can change it on their profile.

**Errors:** `{"error": "...", "code": "..."}`

| Status | Code |
|---|---|
| 400 | `invalid_request`, `invalid_mobile`, `consent_required`, `invalid_language` |
| 403 | `phase_not_live` (only open in the live phase) |
| 403 | `account_blocked` |
| 429 | `too_many_requests` |
| 503 | `unavailable` |

## POST /wiab/wa/link  (account key)

A fresh login link for a returning user.

```json
{ "mobile": "919876543210" }
```

**200** is one of:

- `{"status": "registered", "link": "…/login/<token>?…"}`
- `{"status": "new"}`: there is no account, so the journey should go to register.
- `{"status": "non_indian"}`

Each call mints a new token; older unused tokens keep working until they expire.
Errors are as for register, except that `phase_not_live` is only before launch: after the campaign ends, users can
still sign in to see their wins.

## Login links (SSO)

- **Token:** 32 random bytes in hex (64 characters). Hex because base64url's `--` trips Cloud Armor rule 942440.
- **Single use and short-lived:** the token is good for one sign-in within **10 minutes**.
- **Stored hashed:** only the SHA-256 hash is kept (table `login_links`). The token itself exists only in the link.
- **Why a path:** the token is a path segment because WhatsApp template buttons don't accept `#`.

### Site: `/login/<token>`

The page only renders. After the page loads, the browser trades the token for a session. That way WhatsApp's link
preview, which fetches every link it shows, can't use up the token.

- The token is taken out of the address bar first, so analytics never sees it.
- **Success:** the user goes straight home, signed in. The site records the login as `sso` and sends the GA4 event
  `sso_login_success`, as TU x RJM does.
- **Expired, used or malformed token:** the user goes to the OTP login (`/login`), as TU x RJM sends them home to
  log in with OTP.

### POST /backend/api/v1/auth/login-link  (no key: called by the site)

```json
{ "token": "<64 hex>" }
```

**200**: the same session as an OTP sign-in:

```json
{ "success": true, "data": { "access_token": "…", "refresh_token": "…", "is_new_user": true, "user": { … } } }
```

| Status | Response |
|---|---|
| 400 | `INVALID_INPUT` (not hex) |
| 401 | `LINK_INVALID_OR_USED` (unknown, used or expired; the same answer for all three) |
| 403 | the account is blocked |

## Configuration

| Variable | Default | |
|---|---|---|
| `WA_API_KEY` | (off) | Journey key; at least 24 characters. Unset turns every WhatsApp route off. |
| `WA_ACCOUNT_API_KEY` | `WA_API_KEY` | Key for register and link. |
| `WA_API_BASE_PATH` | `/backend/api` | |
| `PUBLIC_SITE_URL` | | The site the links open. |
| `CAMPAIGN_START_DAY` | `2026-12-01` | Start of the `live` phase (IST). |
| `CAMPAIGN_END_DAY` | (none) | Start of the `over` phase (IST). |
| `WA_CONTACT_STORE_ENABLED` | `true` | |
| `WA_CAMPAIGN_ENTRY_PER_NUMBER`, `WA_ENTRY_PER_NUMBER`, `WA_REGISTER_PER_NUMBER`, `WA_LINK_PER_NUMBER` | `20/10m`, `20/10m`, `5/10m`, `10/10m` | Per-number limits. |

The bot copy lives in `internal/content/wabot` (keys × language). `{link}` and `{launch_date}` are filled in.
