package proof

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on what a person can type, so one paste cannot bloat the record.
const (
	MaxName    = 80
	MaxTitle   = 120
	MaxText    = 2000
	MaxPoint   = 10000
	MaxPDFPage = 10000
)

// ErrStale is returned when a reviewer acts on a version that is no longer the
// latest: a newer one was uploaded while their page was open.
var ErrStale = errors.New("a newer version has been uploaded since this page was opened: reload the page and look at the latest version before deciding")

// ErrBroken is returned for every write while the chain does not verify.
var ErrBroken = errors.New("the record does not verify, so nothing more can be added to it")

// Settings are the studio's own preferences. They are not part of the log:
// nothing already recorded is read against them.
type Settings struct {
	Studio         string `json:"studio"`         // the name clients see on the review page
	ShareBase      string `json:"shareBase"`      // the address clients open, e.g. http://192.168.1.20:25238
	DefaultCountry string `json:"defaultCountry"` // IN or PH: how a number typed without + is read
}

// Register is everything the tool keeps: the settings and the log.
type Register struct {
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
}

// New is an empty register.
func New() *Register {
	return &Register{Settings: Settings{DefaultCountry: India}, Entries: []Entry{}}
}

// Normalise fills what an older or hand-made file may leave out.
func (r *Register) Normalise() {
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Settings.DefaultCountry != Philippines {
		r.Settings.DefaultCountry = India
	}
}

// ValidateSettings checks settings before they are saved.
func ValidateSettings(s Settings) (Settings, error) {
	s.Studio = strings.TrimSpace(s.Studio)
	if utf8.RuneCountInString(s.Studio) > MaxName {
		return s, fmt.Errorf("the studio name is longer than %d characters", MaxName)
	}
	if s.DefaultCountry != India && s.DefaultCountry != Philippines {
		return s, fmt.Errorf("%q is not a country this tool reads local numbers for: use IN or PH", s.DefaultCountry)
	}
	s.ShareBase = strings.TrimRight(strings.TrimSpace(s.ShareBase), "/")
	if s.ShareBase != "" {
		u, err := url.Parse(s.ShareBase)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return s, fmt.Errorf("%q is not an address a client can open: type it like http://192.168.1.20:25238, with no path", s.ShareBase)
		}
	}
	return s, nil
}

// Broken is the first break in the chain, or nil.
func (r *Register) Broken() *Break { return Verify(r.Entries) }

func (r *Register) append(e Entry) (Entry, error) {
	if b := r.Broken(); b != nil {
		return Entry{}, fmt.Errorf("%w (entry %d: %s): put your backup copy of the data file in its place", ErrBroken, b.Seq, b.Reason)
	}
	e.V = EntryVersion
	e.Seq = len(r.Entries) + 1
	e.Recorded = e.Recorded.UTC().Truncate(time.Second)
	if n := len(r.Entries); n > 0 {
		e.Prev = r.Entries[n-1].Hash
	}
	h, err := ComputeHash(e)
	if err != nil {
		return Entry{}, err
	}
	e.Hash = h
	r.Entries = append(r.Entries, e)
	return e, nil
}

func clean(field, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", fmt.Errorf("%s is empty", field)
	}
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("%s is not readable text", field)
	}
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s is longer than %d characters", field, max)
	}
	return s, nil
}

// CreateAsset opens a piece of work for review. id is chosen by the caller.
func (r *Register) CreateAsset(id, title, client string, now time.Time) (Entry, error) {
	title, err := clean("the title", title, MaxTitle, true)
	if err != nil {
		return Entry{}, err
	}
	client, err = clean("the client", client, MaxTitle, false)
	if err != nil {
		return Entry{}, err
	}
	if id == "" {
		return Entry{}, errors.New("no asset id")
	}
	if _, ok := r.View().Asset(id); ok {
		return Entry{}, fmt.Errorf("asset %s already exists", id)
	}
	return r.append(Entry{Kind: KindAsset, Recorded: now, Asset: id, Title: title, Client: client})
}

// AddVersion records an uploaded file as the next version of an asset. The
// file must already be stored under its SHA-256. A file identical to the
// current latest version is refused: it would show the client a "new" version
// that changes nothing.
func (r *Register) AddVersion(asset string, f File, note string, now time.Time) (Entry, error) {
	a, ok := r.View().Asset(asset)
	if !ok {
		return Entry{}, fmt.Errorf("no asset %s", asset)
	}
	if len(f.SHA256) != 64 || f.Size <= 0 {
		return Entry{}, errors.New("the file has no fingerprint or is empty")
	}
	if f.Media != "image" && f.Media != "video" && f.Media != "pdf" {
		return Entry{}, fmt.Errorf("%q is not a kind of file this tool shows", f.Media)
	}
	if v := a.Latest(); v != nil && v.File.SHA256 == f.SHA256 {
		return Entry{}, fmt.Errorf("this file is byte for byte the same as version %d, so it would not be a new version", v.N)
	}
	for _, v := range a.Versions {
		if v.File.SHA256 == f.SHA256 {
			note = strings.TrimSpace(note + " (same file as version " + fmt.Sprint(v.N) + ")")
			break
		}
	}
	name, err := clean("the file name", f.Name, MaxTitle, false)
	if err != nil {
		return Entry{}, err
	}
	f.Name = name
	note, err = clean("the note", note, MaxText, false)
	if err != nil {
		return Entry{}, err
	}
	return r.append(Entry{Kind: KindVersion, Recorded: now, Asset: asset, Version: len(a.Versions) + 1, File: &f, Note: note})
}

// IssueLink gives one named contact a review link for one asset.
func (r *Register) IssueLink(asset, id, token, contact, phone string, now time.Time) (Entry, error) {
	if _, ok := r.View().Asset(asset); !ok {
		return Entry{}, fmt.Errorf("no asset %s", asset)
	}
	contact, err := clean("the contact's name", contact, MaxName, true)
	if err != nil {
		return Entry{}, err
	}
	if len(token) < 32 || id == "" {
		return Entry{}, errors.New("the link needs an id and a token of at least 128 bits")
	}
	if strings.TrimSpace(phone) != "" {
		if phone, err = NormalisePhone(phone, r.Settings.DefaultCountry); err != nil {
			return Entry{}, err
		}
	}
	return r.append(Entry{Kind: KindLink, Recorded: now, Asset: asset, Link: &Link{ID: id, Token: token, Contact: contact, Phone: phone}})
}

// RevokeLink stops a link working. The link and everything done through it
// stay in the record.
func (r *Register) RevokeLink(linkID, reason string, now time.Time) (Entry, error) {
	l, a, ok := r.View().LinkByID(linkID)
	if !ok {
		return Entry{}, fmt.Errorf("no link %s", linkID)
	}
	if l.Revoked != nil {
		return Entry{}, errors.New("that link was already revoked")
	}
	reason, err := clean("the reason", reason, MaxText, false)
	if err != nil {
		return Entry{}, err
	}
	return r.append(Entry{Kind: KindRevoke, Recorded: now, Asset: a.ID, LinkID: linkID, Note: reason})
}

// activeLink finds the asset an open link belongs to.
func (r *Register) activeLink(token string) (*LinkView, *AssetView, error) {
	l, a, ok := r.View().LinkByToken(token)
	if !ok || l.Revoked != nil {
		return nil, nil, ErrNoLink
	}
	return l, a, nil
}

// ErrNoLink is what any request through an unknown or revoked link gets.
var ErrNoLink = errors.New("this review link is not active: ask the studio for a new one")

// AddComment records a reviewer's comment on one version, through a link.
func (r *Register) AddComment(token string, version int, by, text string, pin Pin, now time.Time) (Entry, error) {
	l, a, err := r.activeLink(token)
	if err != nil {
		return Entry{}, err
	}
	v := a.Version(version)
	if v == nil {
		return Entry{}, fmt.Errorf("there is no version %d of this asset", version)
	}
	if by, err = clean("your name", by, MaxName, true); err != nil {
		return Entry{}, err
	}
	if text, err = clean("the comment", text, MaxText, true); err != nil {
		return Entry{}, err
	}
	if err := checkPin(pin, v.File.Media); err != nil {
		return Entry{}, err
	}
	return r.append(Entry{Kind: KindComment, Recorded: now, Asset: a.ID, Version: version, LinkID: l.ID, Comment: &Comment{By: by, Text: text, Pin: pin}})
}

func checkPin(p Pin, media string) error {
	if p.Point != nil {
		if media == "pdf" {
			return errors.New("a PDF comment takes a page number, not a point")
		}
		if p.Point.X < 0 || p.Point.X > MaxPoint || p.Point.Y < 0 || p.Point.Y > MaxPoint {
			return errors.New("the pin is outside the picture")
		}
	}
	if p.AtMs != nil && (media != "video" || *p.AtMs < 0) {
		return errors.New("a time position only applies to a video, and cannot be negative")
	}
	if p.Page != 0 && (media != "pdf" || p.Page < 1 || p.Page > MaxPDFPage) {
		return errors.New("a page number only applies to a PDF, from page 1")
	}
	return nil
}

// Resolve records that the studio has dealt with a comment.
func (r *Register) Resolve(commentSeq int, note string, now time.Time) (Entry, error) {
	view := r.View()
	c, a := view.CommentBySeq(commentSeq)
	if c == nil {
		return Entry{}, fmt.Errorf("entry %d is not a comment", commentSeq)
	}
	if c.Resolved != nil {
		return Entry{}, fmt.Errorf("comment %d was already marked resolved", commentSeq)
	}
	note, err := clean("the note", note, MaxText, false)
	if err != nil {
		return Entry{}, err
	}
	return r.append(Entry{Kind: KindResolve, Recorded: now, Asset: a.ID, Version: c.Version, Resolves: commentSeq, Note: note})
}

// Decide records a reviewer's approval of, or request for changes to, the
// latest version, through a link. version is the version the reviewer was
// looking at and sha256 the fingerprint their page showed; if either is not
// the latest, the decision is refused with ErrStale rather than recorded
// against something they did not see. fileOK re-hashes the stored file, so an
// approval is never recorded against bytes that no longer match the
// fingerprint.
func (r *Register) Decide(token string, version int, sha256, by, outcome, note string, fileOK func(sha string) error, now time.Time) (Entry, error) {
	l, a, err := r.activeLink(token)
	if err != nil {
		return Entry{}, err
	}
	latest := a.Latest()
	if latest == nil {
		return Entry{}, errors.New("there is no version to decide on yet")
	}
	if version != latest.N || sha256 != latest.File.SHA256 {
		return Entry{}, ErrStale
	}
	if outcome != Approved && outcome != ChangesRequested {
		return Entry{}, fmt.Errorf("%q is not a decision: use approved or changes", outcome)
	}
	if by, err = clean("your name", by, MaxName, true); err != nil {
		return Entry{}, err
	}
	if note, err = clean("the note", note, MaxText, false); err != nil {
		return Entry{}, err
	}
	if outcome == ChangesRequested && note == "" && latest.OpenComments() == 0 {
		return Entry{}, errors.New("say what needs changing: leave a comment on the version, or write it in the note")
	}
	if fileOK != nil {
		if err := fileOK(latest.File.SHA256); err != nil {
			return Entry{}, fmt.Errorf("the file for version %d on the studio's computer does not match its fingerprint, so no decision can be recorded against it: %w", latest.N, err)
		}
	}
	d := &Decision{By: by, Outcome: outcome, SHA256: latest.File.SHA256, OpenComments: a.OpenComments(), Note: note}
	return r.append(Entry{Kind: KindDecision, Recorded: now, Asset: a.ID, Version: latest.N, LinkID: l.ID, Decision: d})
}

// MarkSent records the studio's own statement that it sent a prepared message.
// version is the version the message was prepared for: if a newer one was
// uploaded since, the statement is refused rather than recorded against a
// version the message did not mention.
func (r *Register) MarkSent(linkID, purpose string, version int, text string, now time.Time) (Entry, error) {
	l, a, ok := r.View().LinkByID(linkID)
	if !ok {
		return Entry{}, fmt.Errorf("no link %s", linkID)
	}
	if l.Phone == "" {
		return Entry{}, errors.New("that link has no WhatsApp number")
	}
	if version != a.LatestN() {
		return Entry{}, fmt.Errorf("that message was prepared for version %d, but the latest is %d: prepare it again", version, a.LatestN())
	}
	if purpose != PurposeReview && purpose != PurposeDecision {
		return Entry{}, fmt.Errorf("%q is not a kind of message", purpose)
	}
	text, err := clean("the message", text, MaxText*2, true)
	if err != nil {
		return Entry{}, err
	}
	return r.append(Entry{Kind: KindNoticeSent, Recorded: now, Asset: a.ID, Version: version, LinkID: linkID, Notice: &Notice{Purpose: purpose, Phone: l.Phone, Text: text}})
}
