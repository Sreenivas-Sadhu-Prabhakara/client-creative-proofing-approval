package proof

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 28, 4, 30, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func sha(c byte) string { return strings.Repeat(string(c), 64) }

func img(c byte) File {
	return File{SHA256: sha(c), Size: 1000, Name: "banner.png", Media: "image", Type: "image/png"}
}

// setup: one asset, one version, one link to Asha.
func setup(t *testing.T) *Register {
	t.Helper()
	r := New()
	mustT(t)(r.CreateAsset("a1", "Diwali banner", "Rao Sweets", at(0)))
	mustT(t)(r.AddVersion("a1", img('a'), "first cut", at(1)))
	mustT(t)(r.IssueLink("a1", "l1", strings.Repeat("1", 32), "Asha Rao", "98765 43210", at(2)))
	return r
}

type checker func(Entry, error) Entry

func mustT(t *testing.T) checker {
	return func(e Entry, err error) Entry {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
}

// Mislead 1: an approval of one version must never read as an approval of a
// later one, and a decision made on a stale page must be refused.
func TestApprovalIsOfOneVersionOnly(t *testing.T) {
	r := setup(t)
	tok := strings.Repeat("1", 32)
	mustT(t)(r.Decide(tok, 1, sha('a'), "Asha Rao", Approved, "", nil, at(3)))
	a, _ := r.View().Asset("a1")
	if a.Status.Code != StatusApproved || a.Status.Latest != 1 {
		t.Fatalf("v1 approved should read approved, got %+v", a.Status)
	}

	mustT(t)(r.AddVersion("a1", img('b'), "logo bigger", at(4)))
	a, _ = r.View().Asset("a1")
	if a.Status.Code != StatusAwaiting || a.Status.Latest != 2 || a.Status.EarlierApproved != 1 {
		t.Fatalf("after v2, the asset must await review with v1 noted as approved earlier, got %+v", a.Status)
	}
	if len(a.Status.Approvals) != 0 {
		t.Fatal("v1's approval leaked into v2's status")
	}

	// The reviewer's page still shows v1: deciding is refused, not recorded against v2.
	if _, err := r.Decide(tok, 1, sha('a'), "Asha Rao", Approved, "", nil, at(5)); !errors.Is(err, ErrStale) {
		t.Fatalf("a decision on a stale version must be refused, got %v", err)
	}
	// Right number, wrong fingerprint (a page built before a re-upload) is also stale.
	if _, err := r.Decide(tok, 2, sha('a'), "Asha Rao", Approved, "", nil, at(5)); !errors.Is(err, ErrStale) {
		t.Fatalf("a decision with the wrong fingerprint must be refused, got %v", err)
	}
	e := mustT(t)(r.Decide(tok, 2, sha('b'), "Asha Rao", Approved, "", nil, at(6)))
	if e.Decision.SHA256 != sha('b') || e.Version != 2 {
		t.Fatalf("the decision must carry the approved file's fingerprint and version, got %+v", e)
	}
}

// Mislead 2: a message the tool prepared must never be recorded or shown as
// sent; only the studio's own "I sent it" does that. And a number must go to
// the person it was typed for.
func TestPreparedIsNotSent(t *testing.T) {
	r := setup(t)
	v := r.View()
	a, _ := v.Asset("a1")
	l := a.Links[0]
	m, err := Prepare(a, l, "Pixel & Co", "http://192.168.1.20:25238/r/x", India)
	if err != nil {
		t.Fatal(err)
	}
	if m.Purpose != PurposeReview || m.AlreadySent || len(l.Sent) != 0 {
		t.Fatalf("preparing must not mark anything sent: %+v", m)
	}
	if !strings.HasPrefix(m.URL, "https://wa.me/919876543210?text=Hello%20Asha%20Rao") {
		t.Fatalf("unexpected link %s", m.URL)
	}
	if n := len(r.Entries); n != 3 {
		t.Fatalf("preparing wrote to the record: %d entries", n)
	}
	mustT(t)(r.MarkSent("l1", m.Purpose, m.Version, m.Text, at(3)))
	a, _ = r.View().Asset("a1")
	m2, _ := Prepare(a, a.Links[0], "Pixel & Co", "u", India)
	if !m2.AlreadySent {
		t.Fatal("after the studio marked it sent, the same message should say so")
	}
	// A new version is a new message, not already sent.
	mustT(t)(r.AddVersion("a1", img('b'), "", at(4)))
	a, _ = r.View().Asset("a1")
	m3, _ := Prepare(a, a.Links[0], "", "u", India)
	if m3.AlreadySent || m3.Version != 2 {
		t.Fatalf("the v2 message is not sent yet: %+v", m3)
	}
	// "I sent it" on the v1 message, clicked after v2 arrived, is refused.
	if _, err := r.MarkSent("l1", m.Purpose, 1, m.Text, at(5)); err == nil {
		t.Fatal("a message prepared for v1 must not be recorded as sent for v2")
	}
}

func TestPhoneNumbers(t *testing.T) {
	good := []struct{ in, country, want string }{
		{"98765 43210", India, "919876543210"},
		{"+91 98765-43210", India, "919876543210"},
		{"91 98765 43210", India, "919876543210"},
		{"0091 98765 43210", India, "919876543210"},
		{"6123456789", India, "916123456789"},
		{"0917 123 4567", Philippines, "639171234567"},
		{"(0917) 123-4567", Philippines, "639171234567"},
		{"639171234567", Philippines, "639171234567"},
		{"+63 917 123 4567", Philippines, "639171234567"},
		{"+63 917 123 4567", India, "639171234567"}, // international form wins over the default
		{"+44 7700 900123", Philippines, "447700900123"},
	}
	for _, g := range good {
		got, err := NormalisePhone(g.in, g.country)
		if err != nil || got != g.want {
			t.Errorf("%q (%s) = %q, %v; want %q", g.in, g.country, got, err, g.want)
		}
	}
	bad := []struct{ in, country string }{
		{"", India},
		{"09171234567", India},       // a Philippine 09 number read in India: refused, not turned into +91 9171234567
		{"9876543210", Philippines},  // an Indian mobile read in the Philippines: refused, not +63 987...
		{"5876543210", India},        // Indian mobiles start 6 to 9
		{"98765 4321", India},        // nine digits
		{"98765 43210 ext 2", India}, // letters
		{"+0 123456789", India},      // no country code starts 0
		{"+12345", India},            // too short
		{"917-123-4567", Philippines},
		// Review: a trunk 0 kept after the country code, or an Indian number a digit short,
		// made a wa.me link to a number that does not exist.
		{"+63 (0) 917 123 4567", Philippines},
		{"+630917 123 4567", India},
		{"+91 098765 43210", India},
		{"0091 0 98765 43210", Philippines},
		{"+91 98765 4321", India},
		{"+91 98765 432100", Philippines},
	}
	for _, b := range bad {
		if got, err := NormalisePhone(b.in, b.country); err == nil {
			t.Errorf("%q (%s) should be refused, got %q", b.in, b.country, got)
		}
	}
	if ShowPhone("919876543210") != "+91 98765 43210" || ShowPhone("639171234567") != "+63 917 123 4567" || ShowPhone("447700900123") != "+447700900123" {
		t.Error("ShowPhone")
	}
	if u := WhatsAppURL("919876543210", "a b&c\nd+e"); u != "https://wa.me/919876543210?text=a%20b%26c%0Ad%2Be" {
		t.Errorf("WhatsAppURL = %s", u)
	}
}

// Mislead 3: an approval recorded against a file whose bytes no longer match
// the fingerprint would approve something nobody looked at.
func TestDecisionNeedsTheFileToMatch(t *testing.T) {
	r := setup(t)
	bad := func(string) error { return errors.New("the bytes hash to something else") }
	if _, err := r.Decide(strings.Repeat("1", 32), 1, sha('a'), "Asha", Approved, "", bad, at(3)); err == nil || !strings.Contains(err.Error(), "does not match its fingerprint") {
		t.Fatalf("expected refusal, got %v", err)
	}
	if len(r.Entries) != 3 {
		t.Fatal("a refused decision was written")
	}
}

// Mislead 4: a record edited afterwards must be found, at the entry edited,
// and nothing more may be added on top of it.
func TestTamperIsFoundAndBlocksWrites(t *testing.T) {
	r := setup(t)
	mustT(t)(r.Decide(strings.Repeat("1", 32), 1, sha('a'), "Asha Rao", ChangesRequested, "logo too small", nil, at(3)))
	if b := Verify(r.Entries); b != nil {
		t.Fatalf("fresh chain breaks: %+v", b)
	}
	raw, _ := json.Marshal(r)
	edited := strings.Replace(string(raw), `"outcome":"changes"`, `"outcome":"approved"`, 1)
	if edited == string(raw) {
		t.Fatal("test did not edit anything")
	}
	r2 := New()
	if err := json.Unmarshal([]byte(edited), r2); err != nil {
		t.Fatal(err)
	}
	b := Verify(r2.Entries)
	if b == nil || b.Index != 3 || b.Seq != 4 {
		t.Fatalf("the edit to entry 4 must be found there, got %+v", b)
	}
	if _, err := r2.CreateAsset("a2", "x", "", at(9)); !errors.Is(err, ErrBroken) {
		t.Fatalf("writing on a broken chain must be refused, got %v", err)
	}
	// Deleting an entry is found too.
	r3 := New()
	_ = json.Unmarshal(raw, r3)
	r3.Entries = append(r3.Entries[:1], r3.Entries[2:]...)
	if b := Verify(r3.Entries); b == nil || b.Index != 1 {
		t.Fatalf("a removed entry must be found, got %+v", b)
	}
	// An entry tagged with a canonical form this release does not know is reported, not trusted.
	r4 := New()
	_ = json.Unmarshal(raw, r4)
	r4.Entries[0].V = "proof-entry-v9"
	if b := Verify(r4.Entries); b == nil || !strings.Contains(b.Reason, "cannot verify") {
		t.Fatalf("unknown version tag: %+v", b)
	}
}

// Mislead 5: comments left on an earlier version must not vanish when a new
// version is uploaded, and an approval must record how many were still open.
func TestOpenCommentsCarryAcrossVersions(t *testing.T) {
	r := setup(t)
	tok := strings.Repeat("1", 32)
	c1 := mustT(t)(r.AddComment(tok, 1, "Asha", "price is wrong", Pin{Point: &Point{X: 2500, Y: 8000}}, at(3)))
	c2 := mustT(t)(r.AddComment(tok, 1, "Asha", "use the new logo", Pin{}, at(4)))
	mustT(t)(r.AddVersion("a1", img('b'), "", at(5)))
	mustT(t)(r.Resolve(c1.Seq, "fixed to Rs 499", at(6)))
	a, _ := r.View().Asset("a1")
	if a.Status.OpenEarlier != 1 || a.Status.OpenLatest != 0 {
		t.Fatalf("one comment on v1 is still open: %+v", a.Status)
	}
	d := mustT(t)(r.Decide(tok, 2, sha('b'), "Asha", Approved, "", nil, at(7)))
	if d.Decision.OpenComments != 1 {
		t.Fatalf("the approval must record the open comment, got %d", d.Decision.OpenComments)
	}
	if _, err := r.Resolve(c1.Seq, "again", at(8)); err == nil {
		t.Fatal("a comment cannot be resolved twice")
	}
	mustT(t)(r.Resolve(c2.Seq, "", at(9)))
	a, _ = r.View().Asset("a1")
	if a.OpenComments() != 0 {
		t.Fatal("both resolved")
	}
	// The approval keeps saying 1 open at the time; the later resolution does not rewrite it.
	if a.Status.Approvals[0].OpenComments != 1 {
		t.Fatal("the snapshot changed after the fact")
	}
}

// Mislead 6: a revoked link must stop working at once, and a link must only
// reach its own asset.
func TestRevokedLinkStops(t *testing.T) {
	r := setup(t)
	tok := strings.Repeat("1", 32)
	mustT(t)(r.CreateAsset("a2", "Menu card", "", at(3)))
	mustT(t)(r.AddVersion("a2", img('c'), "", at(4)))
	// The a1 link cannot decide on a2's file even with a2's fingerprint.
	if _, err := r.Decide(tok, 1, sha('c'), "Asha", Approved, "", nil, at(5)); !errors.Is(err, ErrStale) {
		t.Fatalf("a link for a1 must not approve a2, got %v", err)
	}
	mustT(t)(r.RevokeLink("l1", "sent to the wrong person", at(6)))
	if _, err := r.AddComment(tok, 1, "Asha", "hi", Pin{}, at(7)); !errors.Is(err, ErrNoLink) {
		t.Fatalf("comment through a revoked link: %v", err)
	}
	if _, err := r.Decide(tok, 1, sha('a'), "Asha", Approved, "", nil, at(7)); !errors.Is(err, ErrNoLink) {
		t.Fatalf("decision through a revoked link: %v", err)
	}
	if _, err := r.Decide("nope", 1, sha('a'), "Asha", Approved, "", nil, at(7)); !errors.Is(err, ErrNoLink) {
		t.Fatalf("unknown token: %v", err)
	}
	a, _ := r.View().Asset("a1")
	if _, err := Prepare(a, a.Links[0], "", "u", India); err == nil {
		t.Fatal("no message may be prepared for a revoked link")
	}
}

// One reviewer's approval must not hide another's request for changes, and the
// same person typing their name differently is still one person.
func TestReviewersStandingDecisions(t *testing.T) {
	r := setup(t)
	tokA := strings.Repeat("1", 32)
	tokB := strings.Repeat("2", 32)
	mustT(t)(r.IssueLink("a1", "l2", tokB, "Vikram", "+91 91234 56789", at(3)))
	a, _ := r.View().Asset("a1")
	if len(a.Status.Waiting) != 2 {
		t.Fatalf("both contacts are waiting: %+v", a.Status.Waiting)
	}
	mustT(t)(r.Decide(tokA, 1, sha('a'), "Asha Rao", Approved, "", nil, at(4)))
	mustT(t)(r.Decide(tokB, 1, sha('a'), "Vikram", ChangesRequested, "colour is off", nil, at(5)))
	a, _ = r.View().Asset("a1")
	if a.Status.Code != StatusChanges || len(a.Status.Approvals) != 1 || len(a.Status.Changes) != 1 {
		t.Fatalf("a request for changes must outweigh another's approval: %+v", a.Status)
	}
	// Asha changes her mind, typing her name differently: it replaces her approval.
	mustT(t)(r.Decide(tokA, 1, sha('a'), " asha  RAO.", ChangesRequested, "actually no", nil, at(6)))
	a, _ = r.View().Asset("a1")
	if len(a.Status.Approvals) != 0 || len(a.Status.Changes) != 2 {
		t.Fatalf("Asha's later decision replaces her earlier one: %+v", a.Status)
	}
	// Both entries stay in the record.
	if len(a.Versions[0].Decisions) != 3 || len(a.Status.SplitNames) != 0 {
		t.Fatal("decisions are never removed")
	}
	// Review: the same person typing a shorter name leaves the old request for changes
	// standing. That is the cautious reading, but the studio must be shown why.
	mustT(t)(r.Decide(tokA, 1, sha('a'), "Asha", Approved, "", nil, at(6)))
	a, _ = r.View().Asset("a1")
	if a.Status.Code != StatusChanges || len(a.Status.SplitNames) != 1 || a.Status.SplitNames[0].Contact != "Asha Rao" ||
		strings.Join(a.Status.SplitNames[0].Names, "|") != "asha  RAO.|Asha" {
		t.Fatalf("two names standing through one link must be named: %+v", a.Status.SplitNames)
	}
	// Changes with no comment and no note says nothing: refused.
	mustT(t)(r.AddVersion("a1", img('b'), "", at(7)))
	if _, err := r.Decide(tokA, 2, sha('b'), "Asha", ChangesRequested, "  ", nil, at(8)); err == nil {
		t.Fatal("a request for changes must say what")
	}
}

func TestVersionsAndInputs(t *testing.T) {
	r := setup(t)
	if _, err := r.AddVersion("a1", img('a'), "", at(3)); err == nil {
		t.Fatal("the same file as the latest version is not a new version")
	}
	mustT(t)(r.AddVersion("a1", img('b'), "", at(4)))
	e := mustT(t)(r.AddVersion("a1", img('a'), "back to the first", at(5)))
	if e.Version != 3 || !strings.Contains(e.Note, "same file as version 1") {
		t.Fatalf("going back to an older file is a new version, and says so: %+v", e)
	}
	if _, err := r.AddVersion("nope", img('c'), "", at(6)); err == nil {
		t.Fatal("unknown asset")
	}
	if _, err := r.AddVersion("a1", File{SHA256: sha('d'), Size: 5, Media: "svg"}, "", at(6)); err == nil {
		t.Fatal("svg is not a kind of file this tool shows")
	}
	if _, err := r.CreateAsset("a9", "  ", "", at(6)); err == nil {
		t.Fatal("empty title")
	}
	if _, err := r.CreateAsset("a1", "again", "", at(6)); err == nil {
		t.Fatal("duplicate id")
	}
	if _, err := r.IssueLink("a1", "l9", "short", "X", "", at(6)); err == nil {
		t.Fatal("short token")
	}
	if _, err := r.IssueLink("a1", "l9", strings.Repeat("9", 32), "X", "12345", at(6)); err == nil {
		t.Fatal("bad phone")
	}
	tok := strings.Repeat("1", 32)
	ms := int64(1500)
	pins := []struct {
		pin  Pin
		good bool
	}{
		{Pin{Point: &Point{X: 0, Y: 10000}}, true},
		{Pin{Point: &Point{X: 10001, Y: 0}}, false},
		{Pin{Point: &Point{X: -1, Y: 0}}, false},
		{Pin{AtMs: &ms}, false}, // an image has no time
		{Pin{Page: 2}, false},   // nor pages
	}
	for i, p := range pins {
		_, err := r.AddComment(tok, 3, "Asha", "x", p.pin, at(7))
		if (err == nil) != p.good {
			t.Errorf("pin %d: err=%v", i, err)
		}
	}
	if _, err := r.AddComment(tok, 9, "Asha", "x", Pin{}, at(7)); err == nil {
		t.Fatal("no version 9")
	}
	if _, err := r.AddComment(tok, 1, "", "x", Pin{}, at(7)); err == nil {
		t.Fatal("a comment needs a name")
	}
	if _, err := r.AddComment(tok, 1, "Asha", strings.Repeat("x", MaxText+1), Pin{}, at(7)); err == nil {
		t.Fatal("too long")
	}
}

func TestPDFAndVideoPins(t *testing.T) {
	r := setup(t)
	tok := strings.Repeat("1", 32)
	mustT(t)(r.AddVersion("a1", File{SHA256: sha('p'), Size: 9, Name: "brochure.pdf", Media: "pdf", Type: "application/pdf"}, "", at(3)))
	mustT(t)(r.AddComment(tok, 2, "Asha", "typo", Pin{Page: 3}, at(4)))
	if _, err := r.AddComment(tok, 2, "Asha", "typo", Pin{Point: &Point{X: 1, Y: 1}}, at(4)); err == nil {
		t.Fatal("a PDF takes a page, not a point")
	}
	mustT(t)(r.AddVersion("a1", File{SHA256: sha('v'), Size: 9, Name: "reel.mp4", Media: "video", Type: "video/mp4"}, "", at(5)))
	ms := int64(12340)
	mustT(t)(r.AddComment(tok, 3, "Asha", "cut here", Pin{AtMs: &ms, Point: &Point{X: 5000, Y: 5000}}, at(6)))
	neg := int64(-1)
	if _, err := r.AddComment(tok, 3, "Asha", "x", Pin{AtMs: &neg}, at(6)); err == nil {
		t.Fatal("negative time")
	}
}

// Replaying the saved file gives exactly the state the live register had.
func TestReplayFromFile(t *testing.T) {
	r := setup(t)
	tok := strings.Repeat("1", 32)
	c := mustT(t)(r.AddComment(tok, 1, "Asha", "x", Pin{}, at(3)))
	mustT(t)(r.AddVersion("a1", img('b'), "", at(4)))
	mustT(t)(r.Resolve(c.Seq, "done", at(5)))
	mustT(t)(r.Decide(tok, 2, sha('b'), "Asha", Approved, "", nil, at(6)))
	raw, _ := json.Marshal(r)
	r2 := New()
	if err := json.Unmarshal(raw, r2); err != nil {
		t.Fatal(err)
	}
	if b := Verify(r2.Entries); b != nil {
		t.Fatalf("round trip broke the chain: %+v", b)
	}
	v1, _ := json.Marshal(r.View())
	v2, _ := json.Marshal(r2.View())
	if string(v1) != string(v2) {
		t.Fatal("replay of the saved file differs from the live state")
	}
}

func TestSettings(t *testing.T) {
	for _, base := range []string{"http://192.168.1.20:25238", "https://proofs.example.in/", ""} {
		if _, err := ValidateSettings(Settings{ShareBase: base, DefaultCountry: India}); err != nil {
			t.Errorf("%q: %v", base, err)
		}
	}
	for _, base := range []string{"192.168.1.20:25238", "ftp://x", "http://x/r/abc", "http://x?y=1", "javascript:alert(1)"} {
		if _, err := ValidateSettings(Settings{ShareBase: base, DefaultCountry: India}); err == nil {
			t.Errorf("%q should be refused", base)
		}
	}
	if _, err := ValidateSettings(Settings{DefaultCountry: "US"}); err == nil {
		t.Error("US is not a known local format")
	}
}

func TestDecisionMessageTimes(t *testing.T) {
	r := setup(t)
	mustT(t)(r.Decide(strings.Repeat("1", 32), 1, sha('a'), "Asha Rao", Approved, "", nil, at(0)))
	a, _ := r.View().Asset("a1")
	in, _ := Prepare(a, a.Links[0], "", "u", India)
	ph, _ := Prepare(a, a.Links[0], "", "u", Philippines)
	// 04:30 UTC is 10:00 in India and 12:30 in the Philippines.
	if in.Purpose != PurposeDecision || !strings.Contains(in.Text, "28 Dec 2026 at 10:00 IST") || !strings.Contains(in.Text, "approval of version 1") {
		t.Fatalf("India text: %s", in.Text)
	}
	if !strings.Contains(ph.Text, "28 Dec 2026 at 12:30 PHT") || !strings.Contains(ph.Text, sha('a')[:12]) {
		t.Fatalf("PH text: %s", ph.Text)
	}
}
