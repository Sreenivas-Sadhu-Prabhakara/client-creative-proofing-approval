package proof

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Kinds of prepared message.
const (
	PurposeReview   = "review"   // a version is ready: here is the link
	PurposeDecision = "decision" // we have recorded what you decided
)

// Message is a WhatsApp message the tool has prepared. It is never sent by
// the tool: URL opens WhatsApp on the studio's own device with the text filled
// in, and the person there presses send. Prepared is not sent.
type Message struct {
	Purpose    string `json:"purpose"`
	LinkID     string `json:"linkId"`
	Version    int    `json:"version"`
	Phone      string `json:"phone"`      // digits, country code first
	PhoneShown string `json:"phoneShown"` // the same, written for a person to check
	Text       string `json:"text"`
	URL        string `json:"url"`
	// AlreadySent is true when the studio has marked this very purpose and
	// version as sent through this link before.
	AlreadySent bool `json:"alreadySent"`
}

// Zone is the clock a message's times are written in: India Standard Time or
// Philippine Standard Time, neither of which has daylight saving.
func Zone(country string) (*time.Location, string) {
	if country == Philippines {
		return time.FixedZone("PHT", 8*3600), "Philippine time (UTC+08:00)"
	}
	return time.FixedZone("IST", 5*3600+1800), "India time (UTC+05:30)"
}

// Prepare writes the message the link's contact should get next: if they have
// decided on the latest version, an acknowledgement of exactly what was
// recorded; otherwise a request to review the latest version.
func Prepare(a *AssetView, l *LinkView, studio, reviewURL, country string) (Message, error) {
	if l.Revoked != nil {
		return Message{}, errors.New("that link has been revoked; issue a new one before sending anything")
	}
	if l.Phone == "" {
		return Message{}, errors.New("that link has no WhatsApp number: copy the link and send it yourself")
	}
	latest := a.Latest()
	if latest == nil {
		return Message{}, errors.New("nothing has been uploaded yet, so there is nothing to review")
	}
	sign := ""
	if s := strings.TrimSpace(studio); s != "" {
		sign = "\n— " + s
	}
	var mine *DecisionView
	for _, d := range latest.Decisions {
		if d.LinkID == l.ID {
			mine = d
		}
	}
	m := Message{LinkID: l.ID, Version: latest.N, Phone: l.Phone, PhoneShown: ShowPhone(l.Phone)}
	if mine == nil {
		m.Purpose = PurposeReview
		m.Text = fmt.Sprintf("Hello %s, version %d of \"%s\" is ready for your review:\n%s\nYou can pin comments on it and approve it or ask for changes on that page.%s",
			l.Contact, latest.N, a.Title, reviewURL, sign)
	} else {
		zone, _ := Zone(country)
		what := "approval"
		if mine.Decision.Outcome == ChangesRequested {
			what = "request for changes"
		}
		m.Purpose = PurposeDecision
		m.Text = fmt.Sprintf("Hello %s, we have recorded your %s of version %d of \"%s\", made as %s on %s. File fingerprint %s.%s",
			l.Contact, what, latest.N, a.Title, mine.Decision.By,
			mine.Recorded.In(zone).Format("2 Jan 2006 at 15:04 MST"), latest.File.SHA256[:12], sign)
	}
	m.URL = WhatsAppURL(m.Phone, m.Text)
	for _, s := range l.Sent {
		if s.Version == m.Version && s.Notice.Purpose == m.Purpose {
			m.AlreadySent = true
		}
	}
	return m, nil
}
