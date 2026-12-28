package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/client-creative-proofing-approval/internal/proof"
)

// A real 1x1 PNG, and a second one that differs by a byte of its pixel data.
var (
	png1, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	png2, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
)

type harness struct {
	t      *testing.T
	srv    *Server
	studio http.Handler
	share  http.Handler
	store  *Store
	clock  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	h := &harness{t: t, store: store, clock: time.Date(2026, 12, 28, 4, 30, 0, 0, time.UTC)}
	h.srv = NewServer(store, ui, func() time.Time { h.clock = h.clock.Add(time.Minute); return h.clock })
	h.studio, h.share = h.srv.Studio(), h.srv.Share()
	return h
}

// do sends a request as this computer's own browser would.
func (h *harness) do(handler http.Handler, method, path string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Host = "127.0.0.1:20238"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://127.0.0.1:20238")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (h *harness) json(handler http.Handler, method, path string, in any, want int) map[string]any {
	h.t.Helper()
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	rec := h.do(handler, method, path, body, "application/json")
	if rec.Code != want {
		h.t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (h *harness) upload(asset string, file []byte, name string, want int) map[string]any {
	h.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("note", "from the test")
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(file)
	_ = mw.Close()
	rec := h.do(h.studio, http.MethodPost, "/api/assets/"+asset+"/versions", &buf, mw.FormDataContentType())
	if rec.Code != want {
		h.t.Fatalf("upload %s = %d, want %d: %s", name, rec.Code, want, rec.Body.String())
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// setup: one asset with a v1, and a link for Asha.
func (h *harness) setup() (asset, linkID, token, sha string) {
	a := h.json(h.studio, "POST", "/api/assets", map[string]string{"title": "Diwali banner", "client": "Rao Sweets"}, 200)
	asset = a["asset"].(string)
	v := h.upload(asset, png1, "banner.png", 200)
	sha = v["file"].(map[string]any)["sha256"].(string)
	l := h.json(h.studio, "POST", "/api/assets/"+asset+"/links", map[string]string{"contact": "Asha Rao", "phone": "98765 43210"}, 200)
	link := l["link"].(map[string]any)
	return asset, link["id"].(string), link["token"].(string), sha
}

func TestFullReviewFlow(t *testing.T) {
	h := newHarness(t)
	asset, linkID, token, sha := h.setup()

	// The review page and its data, through the share face.
	if rec := h.do(h.share, "GET", "/r/"+token, nil, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<") {
		t.Fatalf("review page: %d", rec.Code)
	}
	review := h.json(h.share, "GET", "/api/r/"+token, nil, 200)
	raw, _ := json.Marshal(review)
	if strings.Contains(string(raw), "9876543210") || strings.Contains(string(raw), token) || strings.Contains(string(raw), linkID) {
		t.Fatalf("the review payload leaks the phone, the token or the link id: %s", raw)
	}
	if rec := h.do(h.share, "GET", "/api/r/"+token+"/file/1", nil, ""); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), png1) || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("file through the link: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	h.json(h.share, "POST", "/api/r/"+token+"/comments", map[string]any{"version": 1, "by": "Asha", "text": "bigger logo", "pin": map[string]any{"point": map[string]int{"x": 5000, "y": 2500}}}, 200)
	d := h.json(h.share, "POST", "/api/r/"+token+"/decision", map[string]any{"version": 1, "sha256": sha, "by": "Asha", "outcome": "approved"}, 200)
	if d["sha256"] != sha || d["version"].(float64) != 1 {
		t.Fatalf("decision receipt: %v", d)
	}

	state := h.json(h.studio, "GET", "/api/state", nil, 200)
	st := state["assets"].([]any)[0].(map[string]any)["status"].(map[string]any)
	if st["code"] != proof.StatusApproved || st["openLatest"].(float64) != 1 {
		t.Fatalf("status after approval: %v", st)
	}

	// v2 arrives while the client's page still shows v1: their approve is refused with 409.
	h.upload(asset, png2, "banner-v2.png", 200)
	h.json(h.share, "POST", "/api/r/"+token+"/decision", map[string]any{"version": 1, "sha256": sha, "by": "Asha", "outcome": "approved"}, http.StatusConflict)
	state = h.json(h.studio, "GET", "/api/state", nil, 200)
	st = state["assets"].([]any)[0].(map[string]any)["status"].(map[string]any)
	if st["code"] != proof.StatusAwaiting || st["earlierApproved"].(float64) != 1 {
		t.Fatalf("v2 must await review: %v", st)
	}
}

func TestUploadsRefused(t *testing.T) {
	h := newHarness(t)
	asset, _, _, _ := h.setup()
	h.upload(asset, png1, "same.png", http.StatusBadRequest) // same as v1
	h.upload(asset, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "logo.svg", http.StatusBadRequest)
	h.upload(asset, []byte("<html><script>alert(1)</script></html>"), "x.png", http.StatusBadRequest)
	h.upload(asset, []byte{}, "empty.png", http.StatusBadRequest)
	h.upload("nope", png2, "x.png", http.StatusNotFound)
	var n int
	h.store.Read(func(r *proof.Register) { n = len(r.Entries) })
	if n != 3 {
		t.Fatalf("refused uploads were recorded: %d entries", n)
	}
}

func TestStudioAnswersThisComputerOnly(t *testing.T) {
	h := newHarness(t)
	try := func(remote, host, origin, site string) int {
		req := httptest.NewRequest("POST", "/api/assets", strings.NewReader(`{"title":"x"}`))
		req.RemoteAddr, req.Host = remote, host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		rec := httptest.NewRecorder()
		h.studio.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := try("192.168.1.30:4000", "192.168.1.20:20238", "", ""); c != http.StatusForbidden {
		t.Errorf("another machine reached the studio: %d", c)
	}
	if c := try("127.0.0.1:4000", "evil.example:20238", "", ""); c != http.StatusForbidden {
		t.Errorf("a rebound host name reached the studio: %d", c)
	}
	if c := try("127.0.0.1:4000", "127.0.0.1:20238", "http://evil.example", ""); c != http.StatusForbidden {
		t.Errorf("a cross-site form reached the studio: %d", c)
	}
	if c := try("127.0.0.1:4000", "127.0.0.1:20238", "", "cross-site"); c != http.StatusForbidden {
		t.Errorf("a cross-site fetch reached the studio: %d", c)
	}
	if c := try("[::1]:4000", "localhost:20238", "http://localhost:20238", "same-origin"); c != http.StatusOK {
		t.Errorf("this computer was refused: %d", c)
	}
}

func TestShareCarriesReviewPagesOnly(t *testing.T) {
	h := newHarness(t)
	_, _, token, _ := h.setup()
	for _, path := range []string{"/", "/api/state", "/api/log.json", "/api/verify", "/index.html", "/api/assets/x/versions/1/file"} {
		if rec := h.do(h.share, "GET", path, nil, ""); rec.Code != http.StatusNotFound {
			t.Errorf("share face answered %s with %d", path, rec.Code)
		}
	}
	if rec := h.do(h.share, "POST", "/api/assets", strings.NewReader(`{"title":"x"}`), "application/json"); rec.Code == http.StatusOK {
		t.Error("share face created an asset")
	}
	if rec := h.do(h.share, "GET", "/assets/style.css", nil, ""); rec.Code != 200 {
		t.Errorf("share face must serve the page's stylesheet: %d", rec.Code)
	}
	if rec := h.do(h.share, "GET", "/api/r/"+token, nil, ""); rec.Code != 200 {
		t.Errorf("share face must serve the review: %d", rec.Code)
	}
}

func TestRevokedLinkAndUnknownToken(t *testing.T) {
	h := newHarness(t)
	_, linkID, token, sha := h.setup()
	h.json(h.studio, "POST", "/api/links/"+linkID+"/revoke", map[string]string{"note": "wrong person"}, 200)
	for _, tok := range []string{token, "0123456789abcdef0123456789abcdef"} {
		h.json(h.share, "GET", "/api/r/"+tok, nil, http.StatusNotFound)
		if rec := h.do(h.share, "GET", "/api/r/"+tok+"/file/1", nil, ""); rec.Code != http.StatusNotFound {
			t.Errorf("file through a dead link: %d", rec.Code)
		}
		h.json(h.share, "POST", "/api/r/"+tok+"/decision", map[string]any{"version": 1, "sha256": sha, "by": "A", "outcome": "approved"}, http.StatusNotFound)
	}
}

// A file changed on disk after upload must stop an approval being recorded,
// and the verify check must name it.
func TestAlteredFileBlocksApproval(t *testing.T) {
	h := newHarness(t)
	_, _, token, sha := h.setup()
	if err := os.WriteFile(filepath.Join(h.store.files, sha), png2, 0o600); err != nil {
		t.Fatal(err)
	}
	out := h.json(h.share, "POST", "/api/r/"+token+"/decision", map[string]any{"version": 1, "sha256": sha, "by": "Asha", "outcome": "approved"}, http.StatusBadRequest)
	if !strings.Contains(out["error"].(string), "does not match its fingerprint") {
		t.Fatalf("unexpected: %v", out)
	}
	v := h.json(h.studio, "GET", "/api/verify", nil, 200)
	if v["bad"].(float64) != 1 || v["broken"] != nil {
		t.Fatalf("verify: %v", v)
	}
	_ = os.Remove(filepath.Join(h.store.files, sha))
	v = h.json(h.studio, "GET", "/api/verify", nil, 200)
	if !strings.Contains(v["files"].([]any)[0].(map[string]any)["problem"].(string), "missing") {
		t.Fatalf("a missing file must say missing: %v", v)
	}
	if rec := h.do(h.share, "GET", "/api/r/"+token+"/file/1", nil, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("a missing file must fail loudly, got %d", rec.Code)
	}
}

func TestMessagePreparedThenMarked(t *testing.T) {
	h := newHarness(t)
	asset, linkID, token, _ := h.setup()
	h.json(h.studio, "PUT", "/api/settings", map[string]string{"studio": "Pixel & Co", "shareBase": "http://192.168.1.20:25238", "defaultCountry": "IN"}, 200)
	m := h.json(h.studio, "GET", "/api/links/"+linkID+"/message", nil, 200)
	if m["alreadySent"] != false || m["phoneShown"] != "+91 98765 43210" || !strings.Contains(m["text"].(string), "http://192.168.1.20:25238/r/"+token) {
		t.Fatalf("message: %v", m)
	}
	state := h.json(h.studio, "GET", "/api/state", nil, 200)
	if state["entries"].(float64) != 3 {
		t.Fatal("preparing a message wrote to the record")
	}
	h.json(h.studio, "POST", "/api/links/"+linkID+"/sent", map[string]any{"purpose": m["purpose"], "version": 1, "text": m["text"]}, 200)
	m = h.json(h.studio, "GET", "/api/links/"+linkID+"/message", nil, 200)
	if m["alreadySent"] != true {
		t.Fatal("marked sent should show")
	}
	h.upload(asset, png2, "v2.png", 200)
	h.json(h.studio, "POST", "/api/links/"+linkID+"/sent", map[string]any{"purpose": "review", "version": 1, "text": "old"}, http.StatusBadRequest)
	// A link without a phone gets no message, and says why.
	l := h.json(h.studio, "POST", "/api/assets/"+asset+"/links", map[string]string{"contact": "Vikram"}, 200)
	id := l["link"].(map[string]any)["id"].(string)
	if out := h.json(h.studio, "GET", "/api/links/"+id+"/message", nil, http.StatusBadRequest); !strings.Contains(out["error"].(string), "no WhatsApp number") {
		t.Fatalf("%v", out)
	}
}

func TestSettingsRefusedAndLogExport(t *testing.T) {
	h := newHarness(t)
	h.setup()
	h.json(h.studio, "PUT", "/api/settings", map[string]string{"shareBase": "javascript:alert(1)", "defaultCountry": "IN"}, http.StatusBadRequest)
	h.json(h.studio, "PUT", "/api/settings", map[string]string{"defaultCountry": "XX"}, http.StatusBadRequest)
	h.json(h.studio, "PUT", "/api/settings", map[string]any{"defaultCountry": "PH", "extra": 1}, http.StatusBadRequest)
	rec := h.do(h.studio, "GET", "/api/log.json", nil, "")
	reg := proof.New()
	if err := json.Unmarshal(rec.Body.Bytes(), reg); err != nil || len(reg.Entries) != 3 || proof.Verify(reg.Entries) != nil {
		t.Fatalf("exported log: %v %d", err, len(reg.Entries))
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "proofing-record.json") {
		t.Fatal("export filename")
	}
}

// The state survives a restart: a new store on the same file shows the same thing.
func TestRestartKeepsEverything(t *testing.T) {
	h := newHarness(t)
	_, _, token, sha := h.setup()
	h.json(h.share, "POST", "/api/r/"+token+"/decision", map[string]any{"version": 1, "sha256": sha, "by": "Asha", "outcome": "approved"}, 200)
	again, err := OpenStore(h.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	var code string
	again.Read(func(r *proof.Register) {
		if b := r.Broken(); b != nil {
			t.Fatalf("chain after restart: %+v", b)
		}
		code = r.View().Assets[0].Status.Code
	})
	if code != proof.StatusApproved {
		t.Fatalf("after restart: %s", code)
	}
	if err := again.CheckFile(sha); err != nil {
		t.Fatal(err)
	}
}
