package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/client-creative-proofing-approval/internal/proof"
)

func TestDamagedDataFileIsRefused(t *testing.T) {
	for name, content := range map[string]string{
		"empty":   "",
		"cut off": `{"settings":{"studio":"x"},"entries":[{"v":"proof-entry-v1","seq":1`,
		"garbage": "not json at all",
		// Review: valid JSON with no entries list opened as an empty record.
		"null":       "null",
		"no entries": `{"settings":{"studio":"x"}}`,
		"null list":  `{"settings":{},"entries":null}`,
	} {
		path := filepath.Join(t.TempDir(), "data.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s data file opened as if it were a record", name)
		}
	}
}

func TestEmptyRecordWrittenByTheToolReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, _ := OpenStore(path)
	if err := s.Write(func(r *proof.Register) error { r.Settings.Studio = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("a record with settings and no entries yet must reopen: %v", err)
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	studio := func() (n string) { s.Read(func(r *proof.Register) { n = r.Settings.Studio }); return }
	rename := func(to string, fail error) error {
		return s.Write(func(r *proof.Register) error { r.Settings.Studio = to; return fail })
	}
	if err := rename("Good", nil); err != nil {
		t.Fatal(err)
	}
	if err := rename("Rejected", errors.New("no")); err == nil || studio() != "Good" {
		t.Fatalf("a rejected edit left %q in memory (err %v)", studio(), err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // the folder is now a file, so every save fails
		t.Fatal(err)
	}
	if err := rename("Unsaved", nil); err == nil || studio() != "Good" {
		t.Fatalf("a failed save left %q in memory (err %v)", studio(), err)
	}
}

func TestDataFileIsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, _ := OpenStore(path)
	if err := s.Write(func(r *proof.Register) error { r.Settings.Studio = "x"; return nil }); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v, %v", info.Mode().Perm(), err)
	}
	f, err := s.SaveFile(strings.NewReader("%PDF-1.4\n%fake but sniffable\n"), "../../etc/brochure.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if f.Media != "pdf" || f.Name != "brochure.pdf" || f.Size != 29 {
		t.Fatalf("saved file: %+v", f)
	}
	info, _ = os.Stat(filepath.Join(s.files, f.SHA256))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("stored file mode %v", info.Mode().Perm())
	}
	if _, err := s.OpenFile("../data.json"); err == nil {
		t.Fatal("a path that is not a fingerprint was opened")
	}
}
