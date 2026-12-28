package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/client-creative-proofing-approval/internal/proof"
)

// Store keeps the proofing record in memory and on disk in one plain JSON
// file, and the uploaded files beside it in a folder, each named by the
// SHA-256 of its bytes.
//
// Writes go to a temporary file in the same directory and are then renamed
// over the old one, so a crash, a full disk or a closed laptop leaves the
// previous good file intact rather than half of a new one.
type Store struct {
	mu       sync.RWMutex
	path     string
	files    string
	register *proof.Register
}

// OpenStore loads the data file, or starts an empty record if there is not
// one yet. It does not create anything until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, files: absolute + ".files", register: proof.New()}

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		// An empty file is a cut-off one, not a new record. Opening it as new would hide the loss.
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new record", absolute)
	}
	loaded := &proof.Register{}
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON (cut off or damaged?): put your backup copy in its place: %w", absolute, err)
	}
	if loaded.Entries == nil { // every save writes "entries"; null, {} or a file without it is not a record
		return nil, fmt.Errorf("the data file %s has no list of entries, so it is not this tool's record: put your backup copy in its place, or delete the file to start a new record", absolute)
	}
	loaded.Normalise()
	s.register = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the record under a read lock. fn must not keep the
// pointer or change anything behind it.
func (s *Store) Read(fn func(r *proof.Register)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.register)
}

// Write runs fn against a copy of the record under a write lock, saves the
// copy, and only then makes it the record. If fn or the save fails, memory
// and disk both still hold what they held before.
func (s *Store) Write(fn func(r *proof.Register) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.register)
	if err != nil {
		return fmt.Errorf("could not copy the record: %w", err)
	}
	next := proof.New()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the record: %w", err)
	}
	next.Normalise()
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.register = next
	return nil
}

func (s *Store) save(register *proof.Register) error {
	raw, err := json.MarshalIndent(register, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the record: %w", err)
	}
	return writeAtomic(s.path, append(raw, '\n'))
}

// writeAtomic writes a temporary file in the same directory, flushes it, and
// renames it over the target. The file is readable by its owner only: it
// holds client names and phone numbers.
func writeAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("could not replace %s: %w", path, err)
	}
	return nil
}

// media is every kind of file the tool will take, by the type Go's content
// sniffer reads from its first bytes. The name the file came with is not
// trusted. SVG and HTML are refused: they can carry script, and they would be
// served from the same address as the studio's own pages.
var media = map[string]string{
	"image/png":       "image",
	"image/jpeg":      "image",
	"image/gif":       "image",
	"image/webp":      "image",
	"video/mp4":       "video",
	"video/webm":      "video",
	"application/pdf": "pdf",
}

// SaveFile streams an upload into the files folder under its SHA-256 and says
// what it is. Memory never holds the whole file.
func (s *Store) SaveFile(r io.Reader, name string) (proof.File, error) {
	if err := os.MkdirAll(s.files, 0o700); err != nil {
		return proof.File{}, fmt.Errorf("could not create %s: %w", s.files, err)
	}
	tmp, err := os.CreateTemp(s.files, "upload-*")
	if err != nil {
		return proof.File{}, fmt.Errorf("could not write into %s: %w", s.files, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		tmp.Close()
		return proof.File{}, fmt.Errorf("could not read the upload: %w", err)
	}
	head = head[:n]
	if n == 0 {
		tmp.Close()
		return proof.File{}, errors.New("the file is empty")
	}
	kind := http.DetectContentType(head)
	m, ok := media[kind]
	if !ok {
		tmp.Close()
		return proof.File{}, fmt.Errorf("%s is %s; this tool takes PNG, JPEG, GIF or WebP pictures, MP4 or WebM video, and PDF", name, kind)
	}
	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, sum), io.MultiReader(bytes.NewReader(head), r))
	if err != nil {
		tmp.Close()
		return proof.File{}, fmt.Errorf("the upload stopped part-way: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return proof.File{}, err
	}
	if err := tmp.Close(); err != nil {
		return proof.File{}, err
	}
	digest := hex.EncodeToString(sum.Sum(nil))
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return proof.File{}, err
	}
	if err := os.Rename(tmpName, filepath.Join(s.files, digest)); err != nil {
		return proof.File{}, fmt.Errorf("could not store the file: %w", err)
	}
	return proof.File{SHA256: digest, Size: size, Name: filepath.Base(name), Media: m, Type: kind}, nil
}

func validDigest(d string) bool {
	if len(d) != 64 {
		return false
	}
	_, err := hex.DecodeString(d)
	return err == nil
}

// OpenFile opens a stored file by its SHA-256.
func (s *Store) OpenFile(digest string) (*os.File, error) {
	if !validDigest(digest) {
		return nil, errors.New("not a file fingerprint")
	}
	return os.Open(filepath.Join(s.files, digest))
}

// CheckFile re-reads a stored file and confirms its bytes still hash to its
// name. A missing or altered file is an error that says which.
func (s *Store) CheckFile(digest string) error {
	f, err := s.OpenFile(digest)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("the file is missing from the files folder")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return fmt.Errorf("could not read the file: %w", err)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != digest {
		return fmt.Errorf("the file was changed after upload: its bytes now hash to %s…", got[:12])
	}
	return nil
}
