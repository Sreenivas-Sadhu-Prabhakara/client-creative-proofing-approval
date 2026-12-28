package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/client-creative-proofing-approval/internal/proof"
)

// What a review link shows. It is built field by field from the record, so
// nothing the client should not see — another contact's link, any phone
// number, any other asset — can reach the page by accident.

type reviewComment struct {
	Seq      int               `json:"seq"`
	Recorded time.Time         `json:"recorded"`
	By       string            `json:"by"`
	Text     string            `json:"text"`
	Pin      proof.Pin         `json:"pin"`
	Resolved *proof.Resolution `json:"resolved,omitempty"`
}

type reviewDecision struct {
	Recorded     time.Time `json:"recorded"`
	By           string    `json:"by"`
	Outcome      string    `json:"outcome"`
	Note         string    `json:"note,omitempty"`
	OpenComments int       `json:"openComments"`
	SHA256       string    `json:"sha256"`
}

type reviewVersion struct {
	N         int              `json:"n"`
	Recorded  time.Time        `json:"recorded"`
	Media     string           `json:"media"`
	Type      string           `json:"type"`
	Size      int64            `json:"size"`
	SHA256    string           `json:"sha256"`
	Note      string           `json:"note,omitempty"`
	Comments  []reviewComment  `json:"comments"`
	Decisions []reviewDecision `json:"decisions"`
}

type reviewResponse struct {
	Studio   string          `json:"studio"`
	Title    string          `json:"title"`
	Client   string          `json:"client"`
	Contact  string          `json:"contact"`
	Latest   int             `json:"latest"`
	Status   string          `json:"status"`
	Versions []reviewVersion `json:"versions"`
}

func reviewOf(reg *proof.Register, token string) (reviewResponse, bool) {
	l, a, ok := reg.View().LinkByToken(token)
	if !ok || l.Revoked != nil {
		return reviewResponse{}, false
	}
	out := reviewResponse{Studio: reg.Settings.Studio, Title: a.Title, Client: a.Client, Contact: l.Contact, Latest: a.LatestN(), Status: a.Status.Code, Versions: []reviewVersion{}}
	for _, v := range a.Versions {
		rv := reviewVersion{N: v.N, Recorded: v.Recorded, Media: v.File.Media, Type: v.File.Type, Size: v.File.Size, SHA256: v.File.SHA256, Note: v.Note, Comments: []reviewComment{}, Decisions: []reviewDecision{}}
		for _, c := range v.Comments {
			rv.Comments = append(rv.Comments, reviewComment{Seq: c.Seq, Recorded: c.Recorded, By: c.Comment.By, Text: c.Comment.Text, Pin: c.Comment.Pin, Resolved: c.Resolved})
		}
		for _, d := range v.Decisions {
			rv.Decisions = append(rv.Decisions, reviewDecision{Recorded: d.Recorded, By: d.Decision.By, Outcome: d.Decision.Outcome, Note: d.Decision.Note, OpenComments: d.Decision.OpenComments, SHA256: d.Decision.SHA256})
		}
		out.Versions = append(out.Versions, rv)
	}
	return out, true
}

func (s *Server) handleReviewPage(w http.ResponseWriter, r *http.Request) {
	page, err := fs.ReadFile(s.ui, "review.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	var out reviewResponse
	var ok bool
	s.store.Read(func(reg *proof.Register) { out, ok = reviewOf(reg, r.PathValue("token")) })
	if !ok {
		writeError(w, http.StatusNotFound, proof.ErrNoLink)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReviewFile(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("not a version number"))
		return
	}
	var file *proof.File
	found := false
	s.store.Read(func(reg *proof.Register) {
		l, a, ok := reg.View().LinkByToken(r.PathValue("token"))
		if !ok || l.Revoked != nil {
			return
		}
		found = true
		if v := a.Version(n); v != nil {
			f := v.File
			file = &f
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, proof.ErrNoLink)
		return
	}
	s.serveFile(w, r, file)
}

type reviewCommentRequest struct {
	Version int       `json:"version"`
	By      string    `json:"by"`
	Text    string    `json:"text"`
	Pin     proof.Pin `json:"pin"`
}

func (s *Server) handleReviewComment(w http.ResponseWriter, r *http.Request) {
	var in reviewCommentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.AddComment(r.PathValue("token"), in.Version, in.By, in.Text, in.Pin, s.now())
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": e.Seq, "recorded": e.Recorded})
}

type reviewDecisionRequest struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
	By      string `json:"by"`
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

func (s *Server) handleReviewDecision(w http.ResponseWriter, r *http.Request) {
	var in reviewDecisionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.Decide(r.PathValue("token"), in.Version, in.SHA256, in.By, in.Outcome, in.Note, s.store.CheckFile, s.now())
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": e.Seq, "recorded": e.Recorded, "version": e.Version, "outcome": e.Decision.Outcome, "sha256": e.Decision.SHA256, "hash": e.Hash})
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, proof.ErrNoLink):
		return http.StatusNotFound
	case errors.Is(err, proof.ErrStale):
		return http.StatusConflict
	case errors.Is(err, proof.ErrBroken):
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
