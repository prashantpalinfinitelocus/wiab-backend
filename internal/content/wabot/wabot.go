// Package wabot holds the WhatsApp bot's reply copy: the text Infobip sends back for each message key and language.
// {link} becomes the site link (with the message's source ID) and {launch_date} the campaign's first day.
package wabot

import "github.com/Infinite-Locus-Product/wiab-be/internal/domain"

// Message is one reply. Enabled false keeps the key but tells the journey not to send it.
type Message struct {
	Text     string
	ImageURL string
	Enabled  bool
}

// Copy implements port.WABotCopy from the table below; a missing language falls back to English.
type Copy struct {
	messages map[string]map[domain.WALanguage]Message
}

// Default is the approved copy. Hindi falls back to English until its copy is approved.
func Default() Copy { return Copy{messages: defaultMessages} }

// New builds copy from a custom table (tests, or copy loaded from elsewhere later).
func New(messages map[string]map[domain.WALanguage]Message) Copy { return Copy{messages: messages} }

func (c Copy) Reply(key string, lang domain.WALanguage) (string, string, bool) {
	byLang, ok := c.messages[key]
	if !ok {
		return "", "", false
	}
	m, ok := byLang[lang]
	if !ok {
		m = byLang[domain.WALangEnglish]
	}
	return m.Text, m.ImageURL, m.Enabled
}

// Keys match app.WAReply*; kept as literals here so content stays free of app imports.
var defaultMessages = map[string]map[domain.WALanguage]Message{
	"coming_soon_reply": {domain.WALangEnglish: {
		Text:    "Sprite What's in a Bottle starts on {launch_date}! Win Lollapalooza tickets, a meet & greet and Spotify subscriptions. Get ready here: {link}",
		Enabled: true,
	}},
	"live_reply": {domain.WALangEnglish: {
		Text:    "Sprite What's in a Bottle is live! Play Fresh Tap, collect Chill Points and win Lollapalooza tickets, a meet & greet and Spotify subscriptions: {link}",
		Enabled: true,
	}},
	"over_reply": {domain.WALangEnglish: {
		Text:    "Sprite What's in a Bottle has ended. Thank you for playing! Check your wins here: {link}",
		Enabled: true,
	}},
	"non_indian_reply": {domain.WALangEnglish: {
		Text:    "Sorry, Sprite What's in a Bottle is open to Indian mobile numbers only.",
		Enabled: true,
	}},
}
