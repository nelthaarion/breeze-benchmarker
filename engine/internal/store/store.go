// Package store persists runs as JSON files plus compressed raw latency samples.
//
//	<data>/runs/<run-id>/run.json
//	<data>/runs/<run-id>/raw/<integration>/<suite>/<endpoint>_c<conc>_r<round>.lat.gz
//
// Raw files are gzip'd little-endian uint32 latencies in microseconds (successful requests).
package store

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"benchplatform/internal/model"
)

type Store struct {
	root string
	mu   sync.Mutex
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func New(root string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

var ErrNotFound = errors.New("run not found")

func (s *Store) runDir(id string) (string, error) {
	if !idRe.MatchString(id) {
		return "", fmt.Errorf("invalid run id %q", id)
	}
	return filepath.Join(s.root, "runs", id), nil
}

// Save writes run.json atomically (temp file + rename) so readers never see a partial file.
func (s *Store) Save(r *model.Run) error {
	dir, err := s.runDir(r.ID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, "run.json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "run.json"))
}

func (s *Store) Get(id string) (*model.Run, error) {
	dir, err := s.runDir(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var r model.Run
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// List returns run summaries, newest first (historical results).
func (s *Store) List() ([]model.RunSummary, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "runs"))
	if err != nil {
		return nil, err
	}
	out := []model.RunSummary{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		r, err := s.Get(e.Name())
		if err != nil {
			continue
		}
		_, reused := r.Measured()
		sum := model.RunSummary{ID: r.ID, Status: r.Status, CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt,
			Suites: r.Config.Suites, Count: len(r.Integrations), Mode: r.Config.Mode, Reused: reused}
		out = append(out, sum)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// snapshotFile holds the newest result of every implementation.
const snapshotFile = "snapshot.json"

// SaveSnapshot writes the snapshot atomically (temp file + rename).
func (s *Store) SaveSnapshot(r *model.Run) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp := filepath.Join(s.root, snapshotFile+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.root, snapshotFile))
}

// LoadSnapshot returns the stored snapshot, or (nil, nil) when none has been written yet.
func (s *Store) LoadSnapshot() (*model.Run, error) {
	data, err := os.ReadFile(filepath.Join(s.root, snapshotFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r model.Run
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s is corrupt: %w", snapshotFile, err)
	}
	return &r, nil
}

// MarkInterrupted flags runs left in queued/running state by a previous engine process.
func (s *Store) MarkInterrupted() error {
	list, err := s.List()
	if err != nil {
		return err
	}
	for _, sum := range list {
		if sum.Status != "running" && sum.Status != "queued" {
			continue
		}
		r, err := s.Get(sum.ID)
		if err != nil {
			continue
		}
		now := time.Now().UTC()
		r.Status, r.FinishedAt = "interrupted", &now
		r.Error = "engine restarted while the run was in progress"
		_ = s.Save(r)
	}
	return nil
}

// WriteRaw stores raw latencies and returns the path relative to the run's raw directory.
func (s *Store) WriteRaw(runID, rel string, lat []uint32) (string, error) {
	dir, err := s.runDir(runID)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(filepath.Clean(rel)) + ".lat.gz"
	if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("invalid raw path %q", rel)
	}
	full := filepath.Join(dir, "raw", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(full)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	if err := binary.Write(gz, binary.LittleEndian, lat); err != nil {
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return rel, nil
}

// WriteText stores a text artefact (e.g. the unprocessed Zrk report) gzip-compressed under
// raw/<rel>.txt.gz and returns the path relative to the run's raw directory.
func (s *Store) WriteText(runID, rel string, data []byte) (string, error) {
	dir, err := s.runDir(runID)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(filepath.Clean(rel)) + ".txt.gz"
	if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("invalid raw path %q", rel)
	}
	full := filepath.Join(dir, "raw", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(full)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(data); err != nil {
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return rel, nil
}

// ReadRaw decodes a raw latency file.
func (s *Store) ReadRaw(runID, rel string) ([]uint32, error) {
	full, err := s.rawPath(runID, rel)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	b, err := io.ReadAll(gz)
	if err != nil {
		return nil, err
	}
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = binary.LittleEndian.Uint32(b[i*4:])
	}
	return out, nil
}

func (s *Store) rawPath(runID, rel string) (string, error) {
	dir, err := s.runDir(runID)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid raw path %q", rel)
	}
	return filepath.Join(dir, "raw", clean), nil
}

// RawFiles lists all raw files of a run (paths relative to the raw directory).
func (s *Store) RawFiles(runID string) ([]string, error) {
	dir, err := s.runDir(runID)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(dir, "raw")
	var out []string
	err = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(base, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// OpenRaw opens a raw file for streaming to a client.
func (s *Store) OpenRaw(runID, rel string) (*os.File, error) {
	full, err := s.rawPath(runID, rel)
	if err != nil {
		return nil, err
	}
	return os.Open(full)
}
