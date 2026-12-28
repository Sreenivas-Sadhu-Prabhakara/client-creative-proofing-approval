package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/client-creative-proofing-approval/internal/proof"
)

const (
	maxBodyBytes   = 1 << 20   // every JSON request
	maxUploadBytes = 300 << 20 // one uploaded version: 300 MiB
)

// Server wires the two faces of the tool over one Store.
//
// The studio face (Studio) is everything: assets, uploads, links, messages,
// the record. It answers only requests that come from this computer and name
// it as the host, so a page on another site or another machine on the network
// cannot read or change it.
//
// The review face (Share) is what a client's link opens: one asset, its
// versions, its comments, and the comment and decision forms. Nothing else is
// routed on it. It can be put on the network with -share-addr while the studio
// stays on this computer.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	// shareListening is the -share-addr the review face is also served on, if any.
	shareListening string
}

// NewServer builds the server. now is the clock every entry is stamped with.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	return &Server{store: store, ui: ui, now: now}
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// sameOrigin refuses a state-changing request sent by a page from somewhere
// else (cross-site request forgery). A browser always sends Origin on such
// requests; a script without a browser does not need protecting against.
func sameOrigin(r *http.Request) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
		return errors.New("refused: the request came from another site")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		host := origin
		if i := strings.Index(host, "://"); i >= 0 {
			host = host[i+3:]
		}
		if host != r.Host {
			return errors.New("refused: the request came from another site")
		}
	}
	return nil
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Studio is the full tool, for this computer only.
func (s *Server) Studio() http.Handler {
	mux := http.NewServeMux()
	s.reviewRoutes(mux)
	mux.Handle("GET /", http.FileServerFS(s.ui))
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/verify", s.handleVerify)
	mux.HandleFunc("GET /api/log.json", s.handleLog)
	mux.HandleFunc("POST /api/assets", s.handleCreateAsset)
	mux.HandleFunc("POST /api/assets/{id}/versions", s.handleUpload)
	mux.HandleFunc("GET /api/assets/{id}/versions/{n}/file", s.handleStudioFile)
	mux.HandleFunc("POST /api/assets/{id}/links", s.handleIssueLink)
	mux.HandleFunc("POST /api/links/{id}/revoke", s.handleRevoke)
	mux.HandleFunc("GET /api/links/{id}/message", s.handleMessage)
	mux.HandleFunc("POST /api/links/{id}/sent", s.handleSent)
	mux.HandleFunc("POST /api/comments/{seq}/resolve", s.handleResolve)
	mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return headers(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The Host check stops DNS rebinding (a web page whose name is made to point at
		// 127.0.0.1); the address check stops another machine on the network.
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !loopbackHost(r.Host) || !loopbackHost(ip) {
			writeError(w, http.StatusForbidden, errors.New("the studio only answers on this computer; clients use their review link"))
			return
		}
		if err := sameOrigin(r); err != nil {
			writeError(w, http.StatusForbidden, err)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

// Share is the review face alone, for -share-addr.
func (s *Server) Share() http.Handler {
	mux := http.NewServeMux()
	s.reviewRoutes(mux)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, proof.ErrNoLink)
	})
	return headers(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := sameOrigin(r); err != nil {
			writeError(w, http.StatusForbidden, err)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func (s *Server) reviewRoutes(mux *http.ServeMux) {
	assets, _ := fs.Sub(s.ui, "assets")
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(assets)))
	mux.HandleFunc("GET /r/{token}", s.handleReviewPage)
	mux.HandleFunc("GET /api/r/{token}", s.handleReview)
	mux.HandleFunc("GET /api/r/{token}/file/{n}", s.handleReviewFile)
	mux.HandleFunc("POST /api/r/{token}/comments", s.handleReviewComment)
	mux.HandleFunc("POST /api/r/{token}/decision", s.handleReviewDecision)
}

func randomHex(bytes int) string {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on any supported platform
	}
	return hex.EncodeToString(b)
}

// ---------- studio reads ----------

type stateResponse struct {
	DataFile    string             `json:"dataFile"`
	Settings    proof.Settings     `json:"settings"`
	Assets      []*proof.AssetView `json:"assets"`
	Broken      *proof.Break       `json:"broken"`
	Entries     int                `json:"entries"`
	ReviewBase  string             `json:"reviewBase"`  // what review links start with
	BaseIsLocal bool               `json:"baseIsLocal"` // true when only this computer can open them
	ShareAddr   string             `json:"shareAddr"`   // -share-addr, or empty
	Zone        string             `json:"zone"`
	MaxUpload   int64              `json:"maxUpload"`
}

func (s *Server) reviewBase(r *http.Request, settings proof.Settings) (string, bool) {
	if settings.ShareBase != "" {
		u := settings.ShareBase
		return u, loopbackHost(strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://"))
	}
	return "http://" + r.Host, true
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{DataFile: s.store.Path(), ShareAddr: s.shareListening, MaxUpload: maxUploadBytes}
	s.store.Read(func(reg *proof.Register) {
		out.Settings = reg.Settings
		out.Assets = reg.View().Assets
		out.Broken = reg.Broken()
		out.Entries = len(reg.Entries)
	})
	out.ReviewBase, out.BaseIsLocal = s.reviewBase(r, out.Settings)
	_, out.Zone = proof.Zone(out.Settings.DefaultCountry)
	writeJSON(w, http.StatusOK, out)
}

type fileCheck struct {
	Asset   string `json:"asset"`
	Title   string `json:"title"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
}

type verifyResponse struct {
	Entries int          `json:"entries"`
	Broken  *proof.Break `json:"broken"`
	Files   []fileCheck  `json:"files"`
	Bad     int          `json:"bad"`
	Checked time.Time    `json:"checked"`
}

// handleVerify re-walks the hash chain and re-hashes every stored file.
func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	out := verifyResponse{Files: []fileCheck{}, Checked: s.now().UTC()}
	s.store.Read(func(reg *proof.Register) {
		out.Entries = len(reg.Entries)
		out.Broken = reg.Broken()
		for _, a := range reg.View().Assets {
			for _, v := range a.Versions {
				out.Files = append(out.Files, fileCheck{Asset: a.ID, Title: a.Title, Version: v.N, SHA256: v.File.SHA256})
			}
		}
	})
	for i := range out.Files {
		if err := s.store.CheckFile(out.Files[i].SHA256); err != nil {
			out.Files[i].Problem = err.Error()
			out.Bad++
		} else {
			out.Files[i].OK = true
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="proofing-record.json"`)
	s.store.Read(func(reg *proof.Register) {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(reg) // the status line is already out; a failed export is simply downloaded again
	})
}

func (s *Server) handleStudioFile(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("not a version number"))
		return
	}
	var file *proof.File
	s.store.Read(func(reg *proof.Register) {
		if a, ok := reg.View().Asset(r.PathValue("id")); ok {
			if v := a.Version(n); v != nil {
				f := v.File
				file = &f
			}
		}
	})
	s.serveFile(w, r, file)
}

// serveFile sends a stored file as the type it was sniffed as on upload, with
// range support so a video can be scrubbed.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, file *proof.File) {
	if file == nil {
		writeError(w, http.StatusNotFound, errors.New("no such version"))
		return
	}
	f, err := s.store.OpenFile(file.SHA256)
	if err != nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("the file for this version is missing from the files folder (%s…)", file.SHA256[:12]))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", file.Type)
	if file.Media != "pdf" { // a sandboxed PDF will not open in Chrome's viewer
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.Header().Set("Content-Disposition", "inline")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// ---------- studio writes ----------

type createAssetRequest struct {
	Title  string `json:"title"`
	Client string `json:"client"`
}

func (s *Server) handleCreateAsset(w http.ResponseWriter, r *http.Request) {
	var in createAssetRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.CreateAsset("a"+randomHex(5), in.Title, in.Client, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	exists := false
	s.store.Read(func(reg *proof.Register) { _, exists = reg.View().Asset(id) })
	if !exists {
		writeError(w, http.StatusNotFound, fmt.Errorf("no asset %s", id))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("send the file as a form upload"))
		return
	}
	var file proof.File
	var note string
	got := false
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the upload stopped or is over %d MiB: %w", maxUploadBytes>>20, err))
			return
		}
		switch part.FormName() {
		case "note":
			b, _ := io.ReadAll(io.LimitReader(part, proof.MaxText*4+1))
			note = string(b)
		case "file":
			if got {
				writeError(w, http.StatusBadRequest, errors.New("one file per version"))
				return
			}
			file, err = s.store.SaveFile(io.LimitReader(part, maxUploadBytes+1), part.FileName())
			if err != nil {
				writeError(w, http.StatusBadRequest, err)
				return
			}
			if file.Size > maxUploadBytes {
				writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the file is over %d MiB", maxUploadBytes>>20))
				return
			}
			got = true
		}
		part.Close()
	}
	if !got {
		writeError(w, http.StatusBadRequest, errors.New("no file was chosen"))
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.AddVersion(id, file, note, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

type issueLinkRequest struct {
	Contact string `json:"contact"`
	Phone   string `json:"phone"`
}

func (s *Server) handleIssueLink(w http.ResponseWriter, r *http.Request) {
	var in issueLinkRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.IssueLink(r.PathValue("id"), "l"+randomHex(5), randomHex(16), in.Contact, in.Phone, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

type noteRequest struct {
	Note string `json:"note"`
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	var in noteRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.RevokeLink(r.PathValue("id"), in.Note, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	var m proof.Message
	var err error
	s.store.Read(func(reg *proof.Register) {
		l, a, ok := reg.View().LinkByID(r.PathValue("id"))
		if !ok {
			err = errors.New("no such link")
			return
		}
		base, _ := s.reviewBase(r, reg.Settings)
		m, err = proof.Prepare(a, l, reg.Settings.Studio, base+"/r/"+l.Token, reg.Settings.DefaultCountry)
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

type sentRequest struct {
	Purpose string `json:"purpose"`
	Version int    `json:"version"`
	Text    string `json:"text"`
}

func (s *Server) handleSent(w http.ResponseWriter, r *http.Request) {
	var in sentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.MarkSent(r.PathValue("id"), in.Purpose, in.Version, in.Text, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("not a comment number"))
		return
	}
	var in noteRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e proof.Entry
	if err := s.store.Write(func(reg *proof.Register) error {
		var err error
		e, err = reg.Resolve(seq, in.Note, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in proof.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	clean, err := proof.ValidateSettings(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *proof.Register) error {
		reg.Settings = clean
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}
