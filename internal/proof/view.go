package proof

import (
	"sort"
	"strings"
	"time"
	"unicode"
)

// View is the state of every asset, derived by replaying the log from the
// first entry. Nothing in it is stored; it is rebuilt every time, so it can
// never drift from the record.
type View struct {
	Assets []*AssetView `json:"assets"`
	byID   map[string]*AssetView
}

// AssetView is one piece of work and everything recorded against it.
type AssetView struct {
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Client   string         `json:"client"`
	Created  time.Time      `json:"created"`
	Versions []*VersionView `json:"versions"`
	Links    []*LinkView    `json:"links"`
	Status   Status         `json:"status"`
}

// VersionView is one uploaded version.
type VersionView struct {
	N         int             `json:"n"`
	Seq       int             `json:"seq"`
	Recorded  time.Time       `json:"recorded"`
	File      File            `json:"file"`
	Note      string          `json:"note,omitempty"`
	Comments  []*CommentView  `json:"comments"`
	Decisions []*DecisionView `json:"decisions"`
}

// CommentView is a comment and, once the studio has dealt with it, the
// resolution.
type CommentView struct {
	Seq      int         `json:"seq"`
	Version  int         `json:"version"`
	Recorded time.Time   `json:"recorded"`
	LinkID   string      `json:"linkId"`
	Contact  string      `json:"contact"` // who the link was issued to
	Comment  Comment     `json:"comment"`
	Resolved *Resolution `json:"resolved,omitempty"`
}

// Resolution is the studio's answer to a comment.
type Resolution struct {
	Seq      int       `json:"seq"`
	Recorded time.Time `json:"recorded"`
	Note     string    `json:"note,omitempty"`
}

// DecisionView is a recorded decision.
type DecisionView struct {
	Seq      int       `json:"seq"`
	Version  int       `json:"version"`
	Recorded time.Time `json:"recorded"`
	LinkID   string    `json:"linkId"`
	Contact  string    `json:"contact"`
	Decision Decision  `json:"decision"`
}

// LinkView is a review link and what the studio says it sent through it.
type LinkView struct {
	Link
	Seq        int        `json:"seq"`
	Issued     time.Time  `json:"issued"`
	Revoked    *time.Time `json:"revoked,omitempty"`
	RevokeNote string     `json:"revokeNote,omitempty"`
	Sent       []SentView `json:"sent"`
}

// SentView is one message the studio marked as sent.
type SentView struct {
	Seq      int       `json:"seq"`
	Recorded time.Time `json:"recorded"`
	Version  int       `json:"version"`
	Notice   Notice    `json:"notice"`
}

// Status codes, worst first.
const (
	StatusChanges  = "changes"  // someone asked for changes to the latest version
	StatusAwaiting = "awaiting" // the latest version has no decision yet
	StatusNoFile   = "no-file"  // nothing uploaded yet
	StatusApproved = "approved" // the latest version is approved and nobody has asked for changes to it
)

// Verdict is one reviewer's standing decision on the latest version.
type Verdict struct {
	By           string    `json:"by"`
	Contact      string    `json:"contact"`
	Recorded     time.Time `json:"recorded"`
	Seq          int       `json:"seq"`
	OpenComments int       `json:"openComments"`
	Note         string    `json:"note,omitempty"`
}

// Status is the asset's position, always about the latest version. An
// approval of an earlier version is reported as exactly that, and never makes
// a later version read as approved.
type Status struct {
	Code            string    `json:"code"`
	Latest          int       `json:"latest"`
	Approvals       []Verdict `json:"approvals"`
	Changes         []Verdict `json:"changes"`
	Waiting         []string  `json:"waiting"`         // contacts with an active link and no decision on the latest version
	EarlierApproved int       `json:"earlierApproved"` // the newest earlier version someone approved, or 0
	OpenLatest      int       `json:"openLatest"`      // unresolved comments on the latest version
	OpenEarlier     int       `json:"openEarlier"`     // unresolved comments on earlier versions
	ActiveLinks     int       `json:"activeLinks"`
	// Links whose latest-version decisions stand under more than one typed name
	// ("Asha Rao" and "Asha"): each counts as its own reviewer, so the studio is shown them.
	SplitNames []NameSplit `json:"splitNames"`
}

// NameSplit is one link with standing decisions under several typed names.
type NameSplit struct {
	Contact string   `json:"contact"`
	Names   []string `json:"names"`
}

// View replays the log.
func (r *Register) View() *View {
	v := &View{Assets: []*AssetView{}, byID: map[string]*AssetView{}}
	links := map[string]*LinkView{}
	comments := map[int]*CommentView{}
	for _, e := range r.Entries {
		a := v.byID[e.Asset]
		if e.Kind != KindAsset && a == nil {
			continue // cannot happen through the API; a hand-made file is caught by Verify or ignored here
		}
		switch e.Kind {
		case KindAsset:
			a = &AssetView{ID: e.Asset, Title: e.Title, Client: e.Client, Created: e.Recorded, Versions: []*VersionView{}, Links: []*LinkView{}}
			v.byID[e.Asset] = a
			v.Assets = append(v.Assets, a)
		case KindVersion:
			if e.File != nil {
				a.Versions = append(a.Versions, &VersionView{N: e.Version, Seq: e.Seq, Recorded: e.Recorded, File: *e.File, Note: e.Note, Comments: []*CommentView{}, Decisions: []*DecisionView{}})
			}
		case KindLink:
			if e.Link != nil {
				l := &LinkView{Link: *e.Link, Seq: e.Seq, Issued: e.Recorded, Sent: []SentView{}}
				links[l.ID] = l
				a.Links = append(a.Links, l)
			}
		case KindRevoke:
			if l := links[e.LinkID]; l != nil && l.Revoked == nil {
				at := e.Recorded
				l.Revoked, l.RevokeNote = &at, e.Note
			}
		case KindComment:
			if ver := a.Version(e.Version); ver != nil && e.Comment != nil {
				c := &CommentView{Seq: e.Seq, Version: e.Version, Recorded: e.Recorded, LinkID: e.LinkID, Contact: contactOf(links, e.LinkID), Comment: *e.Comment}
				comments[e.Seq] = c
				ver.Comments = append(ver.Comments, c)
			}
		case KindResolve:
			if c := comments[e.Resolves]; c != nil && c.Resolved == nil {
				c.Resolved = &Resolution{Seq: e.Seq, Recorded: e.Recorded, Note: e.Note}
			}
		case KindDecision:
			if ver := a.Version(e.Version); ver != nil && e.Decision != nil {
				ver.Decisions = append(ver.Decisions, &DecisionView{Seq: e.Seq, Version: e.Version, Recorded: e.Recorded, LinkID: e.LinkID, Contact: contactOf(links, e.LinkID), Decision: *e.Decision})
			}
		case KindNoticeSent:
			if l := links[e.LinkID]; l != nil && e.Notice != nil {
				l.Sent = append(l.Sent, SentView{Seq: e.Seq, Recorded: e.Recorded, Version: e.Version, Notice: *e.Notice})
			}
		}
	}
	for _, a := range v.Assets {
		a.Status = a.status()
	}
	sort.SliceStable(v.Assets, func(i, j int) bool {
		return rank(v.Assets[i].Status.Code) < rank(v.Assets[j].Status.Code)
	})
	return v
}

func contactOf(links map[string]*LinkView, id string) string {
	if l := links[id]; l != nil {
		return l.Contact
	}
	return ""
}

func rank(code string) int {
	switch code {
	case StatusChanges:
		return 0
	case StatusAwaiting:
		return 1
	case StatusNoFile:
		return 2
	}
	return 3
}

// Asset finds an asset by id.
func (v *View) Asset(id string) (*AssetView, bool) {
	a, ok := v.byID[id]
	return a, ok
}

// LinkByToken finds a link, active or not, by its secret.
func (v *View) LinkByToken(token string) (*LinkView, *AssetView, bool) {
	if token == "" {
		return nil, nil, false
	}
	for _, a := range v.Assets {
		for _, l := range a.Links {
			if l.Token == token {
				return l, a, true
			}
		}
	}
	return nil, nil, false
}

// LinkByID finds a link by its id.
func (v *View) LinkByID(id string) (*LinkView, *AssetView, bool) {
	for _, a := range v.Assets {
		for _, l := range a.Links {
			if l.ID == id {
				return l, a, true
			}
		}
	}
	return nil, nil, false
}

// CommentBySeq finds a comment by the seq of its entry.
func (v *View) CommentBySeq(seq int) (*CommentView, *AssetView) {
	for _, a := range v.Assets {
		for _, ver := range a.Versions {
			for _, c := range ver.Comments {
				if c.Seq == seq {
					return c, a
				}
			}
		}
	}
	return nil, nil
}

// Version returns version n, or nil.
func (a *AssetView) Version(n int) *VersionView {
	if n < 1 || n > len(a.Versions) {
		return nil
	}
	return a.Versions[n-1]
}

// Latest is the newest version, or nil when nothing is uploaded.
func (a *AssetView) Latest() *VersionView {
	if len(a.Versions) == 0 {
		return nil
	}
	return a.Versions[len(a.Versions)-1]
}

// LatestN is the newest version's number, or 0.
func (a *AssetView) LatestN() int { return len(a.Versions) }

// OpenComments counts unresolved comments on every version.
func (a *AssetView) OpenComments() int {
	n := 0
	for _, v := range a.Versions {
		n += v.OpenComments()
	}
	return n
}

// OpenComments counts unresolved comments on this version.
func (v *VersionView) OpenComments() int {
	n := 0
	for _, c := range v.Comments {
		if c.Resolved == nil {
			n++
		}
	}
	return n
}

// reviewerKey is who a decision belongs to: the link, and the typed name with
// case, spacing and punctuation removed, so "Asha Rao" and "asha  rao." count
// as one person and their later decision replaces their earlier one.
func reviewerKey(linkID, by string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(by) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return linkID + "\n" + b.String()
}

// standing is each reviewer's latest decision on a version, in the order the
// reviewers first decided.
func (v *VersionView) standing() []*DecisionView {
	order := []string{}
	last := map[string]*DecisionView{}
	for _, d := range v.Decisions {
		k := reviewerKey(d.LinkID, d.Decision.By)
		if _, seen := last[k]; !seen {
			order = append(order, k)
		}
		last[k] = d
	}
	out := make([]*DecisionView, 0, len(order))
	for _, k := range order {
		out = append(out, last[k])
	}
	return out
}

func (a *AssetView) status() Status {
	s := Status{Approvals: []Verdict{}, Changes: []Verdict{}, Waiting: []string{}, SplitNames: []NameSplit{}}
	decided := map[string]bool{}
	latest := a.Latest()
	for _, l := range a.Links {
		if l.Revoked == nil {
			s.ActiveLinks++
		}
	}
	if latest == nil {
		s.Code = StatusNoFile
		return s
	}
	s.Latest = latest.N
	s.OpenLatest = latest.OpenComments()
	s.OpenEarlier = a.OpenComments() - s.OpenLatest
	names := map[string][]string{}
	for _, d := range latest.standing() {
		decided[d.LinkID] = true
		names[d.LinkID] = append(names[d.LinkID], d.Decision.By)
		v := Verdict{By: d.Decision.By, Contact: d.Contact, Recorded: d.Recorded, Seq: d.Seq, OpenComments: d.Decision.OpenComments, Note: d.Decision.Note}
		if d.Decision.Outcome == Approved {
			s.Approvals = append(s.Approvals, v)
		} else {
			s.Changes = append(s.Changes, v)
		}
	}
	for _, l := range a.Links {
		if l.Revoked == nil && !decided[l.ID] {
			s.Waiting = append(s.Waiting, l.Contact)
		}
		if len(names[l.ID]) > 1 {
			s.SplitNames = append(s.SplitNames, NameSplit{Contact: l.Contact, Names: names[l.ID]})
		}
	}
	for i := len(a.Versions) - 2; i >= 0 && s.EarlierApproved == 0; i-- {
		for _, d := range a.Versions[i].standing() {
			if d.Decision.Outcome == Approved {
				s.EarlierApproved = a.Versions[i].N
				break
			}
		}
	}
	switch {
	case len(s.Changes) > 0:
		s.Code = StatusChanges
	case len(s.Approvals) > 0:
		s.Code = StatusApproved
	default:
		s.Code = StatusAwaiting
	}
	return s
}
