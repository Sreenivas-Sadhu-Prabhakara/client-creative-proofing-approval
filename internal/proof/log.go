// Package proof is the creative proofing record: assets, their versions, the
// review links handed to clients, the comments pinned on each version, the
// decisions recorded against them and the messages the studio says it sent.
//
// Everything is one append-only log. Nothing is edited or deleted: a new
// version supersedes the old one, a resolution answers a comment, a later
// decision follows an earlier one. Every entry is hashed together with the one
// before it, so an entry changed in the data file afterwards is found by
// Verify, which names the entry where the chain breaks.
package proof

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// EntryVersion tags the canonical form an entry is hashed under. A later
// release that adds a field gives new entries a new tag and keeps hashing the
// old ones under this one, so an old chain does not read as broken.
const EntryVersion = "proof-entry-v1"

// Kinds of entry.
const (
	KindAsset      = "asset"       // a piece of creative work is opened for review
	KindVersion    = "version"     // a file is uploaded as the next version
	KindLink       = "link"        // a review link is issued to one client contact
	KindRevoke     = "revoke"      // a review link stops working
	KindComment    = "comment"     // a reviewer left a comment on one version
	KindResolve    = "resolve"     // the studio says a comment has been dealt with
	KindDecision   = "decision"    // a reviewer approved a version or asked for changes
	KindNoticeSent = "notice-sent" // the studio says it sent a prepared message
)

// Decision outcomes.
const (
	Approved         = "approved"
	ChangesRequested = "changes"
)

// File is one uploaded version's file, identified by the SHA-256 of its bytes.
type File struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`  // bytes
	Name   string `json:"name"`  // the name it had on the studio's computer
	Media  string `json:"media"` // image, video or pdf
	Type   string `json:"type"`  // the content type it is served as
}

// Link is a review link for one asset, held by one named contact.
type Link struct {
	ID      string `json:"id"`
	Token   string `json:"token"` // the secret part of the address
	Contact string `json:"contact"`
	Phone   string `json:"phone,omitempty"` // WhatsApp number, digits only, country code first
}

// Point is a position on an image or video frame, in hundredths of a per cent
// of its width and height (0 = left/top edge, 10000 = right/bottom edge), so
// a pin stays on the same spot at any display size.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Pin is where a comment is attached. All parts are optional: a comment with
// no pin is about the version as a whole.
type Pin struct {
	Point *Point `json:"point,omitempty"`
	AtMs  *int64 `json:"atMs,omitempty"` // video position in milliseconds
	Page  int    `json:"page,omitempty"` // PDF page, from 1
}

// Comment is what a reviewer wrote.
type Comment struct {
	By   string `json:"by"` // the name the reviewer typed; not a verified identity
	Text string `json:"text"`
	Pin  Pin    `json:"pin"`
}

// Decision is a reviewer's approval of, or request for changes to, one
// version. The version's file fingerprint and the number of comments still
// open are copied in, so the record says exactly what was approved and in
// what state, whatever happens to the asset afterwards.
type Decision struct {
	By           string `json:"by"`
	Outcome      string `json:"outcome"`
	SHA256       string `json:"sha256"`
	OpenComments int    `json:"openComments"`
	Note         string `json:"note,omitempty"`
}

// Notice is a message the studio says it sent by hand. The tool never sends
// anything; it only records that the studio told it so.
type Notice struct {
	Purpose string `json:"purpose"` // review or decision
	Phone   string `json:"phone"`
	Text    string `json:"text"`
}

// Entry is one line of the log.
type Entry struct {
	V        string    `json:"v"`
	Seq      int       `json:"seq"`
	Kind     string    `json:"kind"`
	Recorded time.Time `json:"recorded"` // the tool's own clock, UTC, when the entry was written
	Asset    string    `json:"asset"`
	Title    string    `json:"title,omitempty"`
	Client   string    `json:"client,omitempty"`
	Version  int       `json:"version,omitempty"`
	File     *File     `json:"file,omitempty"`
	Link     *Link     `json:"link,omitempty"`
	LinkID   string    `json:"linkId,omitempty"` // the link a comment or decision came through, or the link revoked or messaged
	Comment  *Comment  `json:"comment,omitempty"`
	Resolves int       `json:"resolves,omitempty"` // seq of the comment a resolution answers
	Decision *Decision `json:"decision,omitempty"`
	Notice   *Notice   `json:"notice,omitempty"`
	Note     string    `json:"note,omitempty"`
	Prev     string    `json:"prev"`
	Hash     string    `json:"hash"`
}

// ComputeHash is the entry's hash: SHA-256 over the version tag, the previous
// hash and the entry's own JSON with the hash field left empty.
func ComputeHash(e Entry) (string, error) {
	if e.V != EntryVersion {
		return "", fmt.Errorf("entry %d has version %q, which this release cannot verify", e.Seq, e.V)
	}
	e.Hash = ""
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	sum.Write([]byte(EntryVersion + "\n" + e.Prev + "\n"))
	sum.Write(raw)
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Break says where a chain stops verifying.
type Break struct {
	Index  int    `json:"index"` // position in the file, from 0
	Seq    int    `json:"seq"`
	Reason string `json:"reason"`
}

// Verify re-walks the chain from the first entry and returns the first place
// it breaks, or nil when every entry hashes to what it says and links to the
// one before it.
//
// It proves the file was not edited without the hashes being recomputed. It
// cannot stop someone who rewrites the whole chain from the point they changed
// onwards; a copy of the log kept elsewhere (the exported JSON, a client's
// copy) is what catches that.
func Verify(entries []Entry) *Break {
	prev := ""
	for i, e := range entries {
		if e.Seq != i+1 {
			return &Break{Index: i, Seq: e.Seq, Reason: fmt.Sprintf("entry at position %d says it is number %d", i+1, e.Seq)}
		}
		if e.Prev != prev {
			return &Break{Index: i, Seq: e.Seq, Reason: "it does not link to the entry before it"}
		}
		h, err := ComputeHash(e)
		if err != nil {
			return &Break{Index: i, Seq: e.Seq, Reason: err.Error()}
		}
		if h != e.Hash {
			return &Break{Index: i, Seq: e.Seq, Reason: "its content no longer matches its hash: it was changed after it was written"}
		}
		prev = e.Hash
	}
	return nil
}
