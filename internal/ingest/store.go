package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	stateVersion = 1

	// Generation states, exactly as the protocol describes them.
	StatePending    = "pending"
	StateReceiving  = "receiving"
	StateValidated  = "validated"
	StateActive     = "active"
	StateFailed     = "failed"
	StateSuperseded = "superseded"
)

// Options configures a Store.
type Options struct {
	Root             string
	Retention        int // predecessors kept in addition to the active generation
	StagingTTL       time.Duration
	ArtifactBytes    int64
	GenerationBytes  int64
	MaxManifestBytes int64
	Log              *slog.Logger
	Now              func() time.Time
}

func (o *Options) defaults() {
	if o.Retention < 0 {
		o.Retention = 0
	}
	if o.Retention == 0 {
		o.Retention = 4
	}
	if o.StagingTTL <= 0 {
		o.StagingTTL = 24 * time.Hour
	}
	if o.ArtifactBytes <= 0 {
		o.ArtifactBytes = 100 << 20
	}
	if o.GenerationBytes <= 0 {
		o.GenerationBytes = 1 << 30
	}
	if o.MaxManifestBytes <= 0 {
		o.MaxManifestBytes = 8 << 20
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// GenRecord is the persisted receiver state for one generation.
type GenRecord struct {
	GenerationID    string          `json:"generation_id"`
	ManifestSHA256  string          `json:"manifest_sha256"`
	SourceID        string          `json:"source_id"`
	Sequence        int64           `json:"sequence"`
	SchemaVersion   int             `json:"schema_version"`
	State           string          `json:"state"`
	Manifest        json.RawMessage `json:"manifest"`
	SnapshotPresent bool            `json:"snapshot_present"`
	SnapshotSHA     string          `json:"snapshot_sha256,omitempty"`
	SnapshotSize    int64           `json:"snapshot_size,omitempty"`
	StatusPresent   bool            `json:"status_present"`
	StatusSHA       string          `json:"status_sha256,omitempty"`
	StatusSize      int64           `json:"status_size,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	ActivatedAt     *time.Time      `json:"activated_at,omitempty"`
	LastError       string          `json:"last_error,omitempty"`
	LastErrorCode   string          `json:"last_error_code,omitempty"`
}

// State is persisted at state/receiver.json.
type State struct {
	Version             int                   `json:"version"`
	SourceID            string                `json:"source_id"`
	CurrentSequence     int64                 `json:"current_sequence"`
	CurrentGenerationID string                `json:"current_generation_id"`
	Generations         map[string]*GenRecord `json:"generations"`
	UpdatedAt           time.Time             `json:"updated_at"`
}

// CurrentPointer is written atomically at <root>/current.json. It is the only
// file the replica API follows to find the active generation.
type CurrentPointer struct {
	Object            string    `json:"object"`
	ProtocolVersion   int       `json:"protocol_version"`
	GenerationID      string    `json:"generation_id"`
	ManifestSHA256    string    `json:"manifest_sha256"`
	Sequence          int64     `json:"sequence"`
	SourceID          string    `json:"source_id"`
	SchemaVersion     int       `json:"schema_version"`
	SnapshotCreatedAt string    `json:"snapshot_created_at"`
	StatusGeneratedAt string    `json:"status_generated_at"`
	ReceivedAt        time.Time `json:"received_at"`
	ActivatedAt       time.Time `json:"activated_at"`
	GenerationPath    string    `json:"generation_path"`
	SnapshotPath      string    `json:"snapshot_path"`
	StatusPath        string    `json:"status_path"`
	ArtifactCount     int       `json:"artifact_count"`
	StaleAfterSeconds int64     `json:"stale_after_seconds"`
}

// ActivationResult is returned by Commit.
type ActivationResult struct {
	GenerationID         string
	Sequence             int64
	ActivatedAt          time.Time
	PreviousGenerationID string
	Retained             []string
	Duplicate            bool
}

// Store owns the durable research volume. It is safe for concurrent HTTP
// handlers; a single process/writer is assumed (one ingestion replica).
type Store struct {
	root  string
	opts  Options
	log   *slog.Logger
	mu    sync.Mutex
	state State
	now   func() time.Time
}

// OpenStore creates the layout if needed, loads receiver state and adopts an
// existing current.json when the state file was lost.
func OpenStore(opts Options) (*Store, error) {
	opts.defaults()
	s := &Store{root: opts.Root, opts: opts, log: opts.Log, now: opts.Now}
	for _, dir := range []string{
		s.root,
		filepath.Join(s.root, "generations"),
		filepath.Join(s.root, "artifacts"),
		filepath.Join(s.root, "staging", "generations"),
		filepath.Join(s.root, "staging", "blobs"),
		filepath.Join(s.root, "state"),
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	if err := s.loadLocked(); err != nil {
		return nil, err
	}
	s.reconcileLocked()
	return s, nil
}

func (s *Store) Root() string { return s.root }

func (s *Store) statePath() string   { return filepath.Join(s.root, "state", "receiver.json") }
func (s *Store) currentPath() string { return filepath.Join(s.root, "current.json") }
func (s *Store) genDir(id string) string {
	return filepath.Join(s.root, "generations", id)
}
func (s *Store) stagingGenDir(id string) string {
	return filepath.Join(s.root, "staging", "generations", id)
}
func (s *Store) blobPath(sha string) string {
	return filepath.Join(s.root, "artifacts", sha)
}

func (s *Store) loadLocked() error {
	s.state = State{Version: stateVersion, Generations: make(map[string]*GenRecord)}
	raw, err := os.ReadFile(s.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read receiver state: %w", err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("decode receiver state: %w", err)
	}
	if st.Generations == nil {
		st.Generations = make(map[string]*GenRecord)
	}
	if st.Version == 0 {
		st.Version = stateVersion
	}
	s.state = st
	return nil
}

// reconcileLocked adopts current.json when receiver state is absent but the
// volume already contains an activation (e.g. the state file was restored from
// an older backup).
func (s *Store) reconcileLocked() {
	if s.state.CurrentGenerationID != "" {
		return
	}
	raw, err := os.ReadFile(s.currentPath())
	if err != nil {
		return
	}
	var cur CurrentPointer
	if err := json.Unmarshal(raw, &cur); err != nil || cur.GenerationID == "" {
		return
	}
	manifestRaw, err := os.ReadFile(filepath.Join(s.genDir(cur.GenerationID), "manifest.json"))
	if err != nil {
		return
	}
	m, id, rerr := ParseManifest(manifestRaw)
	if rerr != nil || id.GenerationID != cur.GenerationID {
		return
	}
	now := s.now().UTC()
	rec := &GenRecord{
		GenerationID: cur.GenerationID, ManifestSHA256: id.ManifestSHA256,
		SourceID: m.SourceID, Sequence: m.Sequence, SchemaVersion: m.SchemaVersion,
		State: StateActive, Manifest: manifestRaw,
		SnapshotPresent: true, SnapshotSHA: m.Snapshot.SHA256, SnapshotSize: m.Snapshot.Size,
		StatusPresent: true, StatusSHA: m.Status.SHA256, StatusSize: m.Status.Size,
		CreatedAt: now, UpdatedAt: now, ActivatedAt: &now,
	}
	s.state.CurrentGenerationID = rec.GenerationID
	s.state.CurrentSequence = rec.Sequence
	s.state.SourceID = rec.SourceID
	s.state.Generations[rec.GenerationID] = rec
	if err := s.saveLocked(); err != nil {
		s.log.Warn("could not persist adopted receiver state", "err", err)
	}
}

func (s *Store) saveLocked() error {
	s.state.Version = stateVersion
	s.state.UpdatedAt = s.now().UTC()
	raw, err := json.Marshal(&s.state)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.statePath(), raw, 0o600)
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Begin registers a pending generation and returns the protocol response body.
func (s *Store) Begin(m *Manifest, id *Identity) (map[string]any, *reqError) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	existing := s.state.Generations[id.GenerationID]
	if existing != nil && existing.ManifestSHA256 != id.ManifestSHA256 {
		return nil, &reqError{Status: 409, Code: "sequence_conflict",
			Message: "generation id already exists with a different manifest"}
	}
	if s.state.SourceID != "" && s.state.SourceID != m.SourceID {
		return nil, &reqError{Status: 409, Code: "source_mismatch",
			Message: "source_id differs from the receiver's active source; human intervention required"}
	}
	// The active generation is the only duplicate that is accepted by id.
	if existing != nil && existing.State == StateActive && existing.GenerationID == s.state.CurrentGenerationID {
		return s.progressLocked(existing, true, "active"), nil
	}
	// Ordering is authoritative: a retained but superseded generation is stale,
	// not a resumable duplicate.
	if m.Sequence < s.state.CurrentSequence {
		return nil, &reqError{Status: 409, Code: "stale_generation",
			Message: fmt.Sprintf("sequence %d is older than the active sequence %d", m.Sequence, s.state.CurrentSequence),
			Extra: map[string]any{
				"current_sequence":      s.state.CurrentSequence,
				"current_generation_id": s.state.CurrentGenerationID,
			}}
	}
	if existing != nil {
		switch existing.State {
		case StateSuperseded, StateActive:
			return nil, &reqError{Status: 409, Code: "state_conflict",
				Message: "generation is no longer current"}
		case StateFailed:
			existing.State = StatePending
			existing.LastError = ""
			existing.LastErrorCode = ""
			existing.UpdatedAt = now
		default:
			existing.UpdatedAt = now
		}
		if err := s.saveLocked(); err != nil {
			return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
		}
		return s.progressLocked(existing, false, existing.State), nil
	}
	if m.Sequence == s.state.CurrentSequence && id.GenerationID != s.state.CurrentGenerationID {
		return nil, &reqError{Status: 409, Code: "sequence_conflict",
			Message: "sequence is already used by a different manifest",
			Extra: map[string]any{
				"current_sequence":      s.state.CurrentSequence,
				"current_generation_id": s.state.CurrentGenerationID,
			}}
	}
	if other := s.inFlightLocked(); other != nil && other.GenerationID != id.GenerationID {
		if m.Sequence > other.Sequence {
			other.State = StateFailed
			other.LastError = "superseded by a newer in-flight generation"
			other.LastErrorCode = "superseded"
			other.UpdatedAt = now
		} else {
			return nil, &reqError{Status: 409, Code: "state_conflict",
				Message: "another generation is still pending or receiving"}
		}
	}

	if s.state.SourceID == "" {
		s.state.SourceID = m.SourceID
	}
	// Persist the exact wire manifest: identity is recomputed from it later,
	// and additive fields must survive round-trips.
	manifestPath := filepath.Join(s.stagingGenDir(id.GenerationID), "manifest.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o750); err != nil {
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if err := writeFileAtomic(manifestPath, id.Raw, 0o644); err != nil {
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	rec := &GenRecord{
		GenerationID: id.GenerationID, ManifestSHA256: id.ManifestSHA256,
		SourceID: m.SourceID, Sequence: m.Sequence, SchemaVersion: m.SchemaVersion,
		State: StatePending, Manifest: append(json.RawMessage(nil), id.Raw...),
		CreatedAt: now, UpdatedAt: now,
	}
	s.state.Generations[id.GenerationID] = rec
	if err := s.saveLocked(); err != nil {
		delete(s.state.Generations, id.GenerationID)
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	return s.progressLocked(rec, false, StatePending), nil
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (s *Store) inFlightLocked() *GenRecord {
	for _, rec := range s.state.Generations {
		if rec.State == StatePending || rec.State == StateReceiving || rec.State == StateValidated {
			return rec
		}
	}
	return nil
}

func (s *Store) progressLocked(rec *GenRecord, duplicate bool, state string) map[string]any {
	m, _, rerr := ParseManifest(rec.Manifest)
	missing := []string{}
	existing := []string{}
	if rerr == nil {
		for _, a := range m.Artifacts {
			if a.Missing {
				continue
			}
			if size, ok := s.blobSize(a.SHA256); ok && size == a.Size {
				existing = append(existing, a.SHA256)
			} else {
				missing = append(missing, a.SHA256)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(existing)
	return map[string]any{
		"generation_id":      rec.GenerationID,
		"state":              state,
		"sequence":           rec.Sequence,
		"duplicate":          duplicate,
		"missing_artifacts":  missing,
		"existing_artifacts": existing,
		"snapshot_present":   rec.SnapshotPresent,
		"status_present":     rec.StatusPresent,
		"limits": map[string]int64{
			"artifact_bytes":   s.opts.ArtifactBytes,
			"generation_bytes": s.opts.GenerationBytes,
		},
	}
}

func (s *Store) blobSize(sha string) (int64, bool) {
	info, err := os.Lstat(s.blobPath(sha))
	if err != nil || !info.Mode().IsRegular() {
		return 0, false
	}
	return info.Size(), true
}

// Generation returns a copy of the persisted record and its manifest.
func (s *Store) Generation(id string) (*GenRecord, *Manifest, *reqError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.state.Generations[id]
	if rec == nil {
		return nil, nil, &reqError{Status: 404, Code: "unknown_generation", Message: "unknown generation"}
	}
	copyRec := *rec
	copyRec.Manifest = append(json.RawMessage(nil), rec.Manifest...)
	m, _, rerr := ParseManifest(rec.Manifest)
	if rerr != nil {
		return &copyRec, nil, nil
	}
	return &copyRec, m, nil
}

// SnapshotProgress returns the protocol GET /generations/{id} body.
func (s *Store) SnapshotProgress(id string) (map[string]any, *reqError) {
	rec, m, rerr := s.Generation(id)
	if rerr != nil {
		return nil, rerr
	}
	body := map[string]any{
		"generation_id":    rec.GenerationID,
		"state":            rec.State,
		"sequence":         rec.Sequence,
		"source_id":        rec.SourceID,
		"manifest_sha256":  rec.ManifestSHA256,
		"snapshot_present": rec.SnapshotPresent,
		"status_present":   rec.StatusPresent,
		"created_at":       rec.CreatedAt,
		"updated_at":       rec.UpdatedAt,
		"last_error":       rec.LastError,
		"last_error_code":  rec.LastErrorCode,
	}
	if rec.ActivatedAt != nil {
		body["activated_at"] = rec.ActivatedAt
	}
	missing := []string{}
	existing := []string{}
	if m != nil {
		for _, a := range m.Artifacts {
			if a.Missing {
				continue
			}
			if size, ok := s.blobSize(a.SHA256); ok && size == a.Size {
				existing = append(existing, a.SHA256)
			} else {
				missing = append(missing, a.SHA256)
			}
		}
	}
	sort.Strings(missing)
	sort.Strings(existing)
	body["missing_artifacts"] = missing
	body["existing_artifacts"] = existing
	return body, nil
}

// StageGenerationFile streams one snapshot/status body into per-generation
// staging. It verifies the manifest-declared size and hash. A failed upload
// never replaces an existing staged file or an active generation.
func (s *Store) StageGenerationFile(ctx context.Context, id, kind string, r io.Reader, declaredSize int64, limit int64) (bool, *reqError) {
	var relPath string
	switch kind {
	case "snapshot":
		relPath = SnapshotRelPath
	case "status":
		relPath = StatusRelPath
	default:
		return false, badRequest("invalid_request", "unknown generation file kind")
	}

	s.mu.Lock()
	rec := s.state.Generations[id]
	if rec == nil {
		s.mu.Unlock()
		return false, &reqError{Status: 404, Code: "unknown_generation", Message: "unknown generation"}
	}
	if rec.State == StateActive {
		s.mu.Unlock()
		if _, err := io.Copy(io.Discard, io.LimitReader(r, limit+1)); err != nil {
			return false, badRequest("upload_interrupted", "upload interrupted while draining duplicate")
		}
		return true, nil
	}
	m, _, rerr := ParseManifest(rec.Manifest)
	if rerr != nil {
		s.mu.Unlock()
		return false, rerr
	}
	wantSHA, wantSize := m.Status.SHA256, m.Status.Size
	if kind == "snapshot" {
		wantSHA, wantSize = m.Snapshot.SHA256, m.Snapshot.Size
	}
	genDir := s.stagingGenDir(id)
	s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(filepath.Join(genDir, relPath)), 0o750); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	target := filepath.Join(genDir, relPath)
	if err := ensureNoSymlinkAncestors(genDir, target); err != nil {
		return false, unprocessable("unsafe_path", err.Error())
	}

	res, size, werr := writeStreamTemp(filepath.Dir(target), r, limit)
	if werr != nil {
		return false, werr
	}
	if size != wantSize {
		os.Remove(res.tempPath)
		return false, unprocessable("size_mismatch", fmt.Sprintf("uploaded %d bytes, manifest declares %d", size, wantSize))
	}
	if res.sha256 != wantSHA {
		os.Remove(res.tempPath)
		return false, unprocessable("checksum_mismatch", "uploaded sha256 does not match the manifest")
	}
	if declaredSize > 0 && declaredSize != size {
		os.Remove(res.tempPath)
		return false, unprocessable("size_mismatch", fmt.Sprintf("declared %d bytes, received %d", declaredSize, size))
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rec = s.state.Generations[id]
	if rec == nil {
		os.Remove(res.tempPath)
		return false, &reqError{Status: 404, Code: "unknown_generation", Message: "unknown generation"}
	}
	if rec.State == StateActive {
		os.Remove(res.tempPath)
		return true, nil
	}
	if err := os.Rename(res.tempPath, target); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if err := syncDir(filepath.Dir(target)); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if kind == "snapshot" {
		rec.SnapshotPresent, rec.SnapshotSHA, rec.SnapshotSize = true, wantSHA, size
	} else {
		rec.StatusPresent, rec.StatusSHA, rec.StatusSize = true, wantSHA, size
	}
	if rec.State == StatePending {
		rec.State = StateReceiving
	}
	rec.UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	return false, nil
}

type streamResult struct {
	tempPath string
	sha256   string
	size     int64
}

// writeStreamTemp writes r to a fresh temp file in dir, hashing as it goes and
// enforcing limit. The caller owns the temp file (rename or remove).
func writeStreamTemp(dir string, r io.Reader, limit int64) (streamResult, int64, *reqError) {
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return streamResult{}, 0, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	path := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(path)
	}
	h := sha256.New()
	limited := io.LimitReader(r, limit+1)
	size, err := io.Copy(io.MultiWriter(tmp, h), limited)
	if err != nil {
		cleanup()
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return streamResult{}, size, &reqError{Status: 413, Code: "body_too_large",
				Message: fmt.Sprintf("upload exceeds the %d byte limit", limit)}
		}
		return streamResult{}, size, badRequest("upload_interrupted", "upload interrupted: "+err.Error())
	}
	if size > limit {
		cleanup()
		return streamResult{}, size, &reqError{Status: 413, Code: "body_too_large",
			Message: fmt.Sprintf("upload exceeds the %d byte limit", limit)}
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return streamResult{}, size, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if err := tmp.Close(); err != nil {
		os.Remove(path)
		return streamResult{}, size, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	return streamResult{tempPath: path, sha256: hex.EncodeToString(h.Sum(nil)), size: size}, size, nil
}

// PutArtifact stores a content-addressed blob. It returns deduplicated=true
// when the blob already existed; the body is drained but never replaces it.
func (s *Store) PutArtifact(ctx context.Context, sha string, r io.Reader, declaredSize int64) (bool, *reqError) {
	if size, ok := s.blobSize(sha); ok {
		if declaredSize > 0 && declaredSize != size {
			// An existing blob with a different size means the caller's
			// expectation is wrong; do not silently accept it.
			return false, unprocessable("size_mismatch", "existing blob size differs from the declared size")
		}
		if _, err := io.Copy(io.Discard, io.LimitReader(r, s.opts.ArtifactBytes+1)); err != nil {
			return false, badRequest("upload_interrupted", "upload interrupted while draining duplicate")
		}
		return true, nil
	}
	tmpDir := filepath.Join(s.root, "staging", "blobs")
	res, _, rerr := writeStreamTemp(tmpDir, r, s.opts.ArtifactBytes)
	if rerr != nil {
		return false, rerr
	}
	defer os.Remove(res.tempPath)
	if res.sha256 != sha {
		return false, unprocessable("checksum_mismatch", "artifact sha256 does not match the URL")
	}
	if declaredSize > 0 && declaredSize != res.size {
		return false, unprocessable("size_mismatch", fmt.Sprintf("declared %d bytes, received %d", declaredSize, res.size))
	}
	target := s.blobPath(sha)
	if err := ensureNoSymlinkAncestors(filepath.Join(s.root, "artifacts"), target); err != nil {
		return false, unprocessable("unsafe_path", err.Error())
	}
	if err := os.Rename(res.tempPath, target); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if err := syncDir(filepath.Dir(target)); err != nil {
		return false, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	return false, nil
}

// Commit validates and atomically activates a generation.
func (s *Store) Commit(ctx context.Context, id string) (*ActivationResult, *reqError) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec := s.state.Generations[id]
	if rec == nil {
		return nil, &reqError{Status: 404, Code: "unknown_generation", Message: "unknown generation"}
	}
	if rec.State == StateActive {
		return &ActivationResult{GenerationID: id, Sequence: rec.Sequence, Duplicate: true}, nil
	}
	if rec.State == StateSuperseded {
		return nil, &reqError{Status: 409, Code: "state_conflict", Message: "generation has been superseded"}
	}
	m, mIdentity, rerr := ParseManifest(rec.Manifest)
	if rerr != nil {
		return nil, rerr
	}

	contentDir := s.stagingGenDir(id)
	if _, err := os.Lstat(contentDir); errors.Is(err, fs.ErrNotExist) {
		contentDir = s.genDir(id)
	}
	if err := validateContentDir(contentDir); err != nil {
		s.failLocked(rec, "unsafe_path", err.Error())
		return nil, unprocessable("unsafe_path", err.Error())
	}

	snapshotPath := filepath.Join(contentDir, SnapshotRelPath)
	if err := verifyRegularFile(snapshotPath, m.Snapshot.SHA256, m.Snapshot.Size); err != nil {
		s.failLocked(rec, "missing_blob", "snapshot: "+err.Error())
		return nil, unprocessable("missing_blob", "snapshot: "+err.Error())
	}
	statusPath := filepath.Join(contentDir, StatusRelPath)
	if err := verifyRegularFile(statusPath, m.Status.SHA256, m.Status.Size); err != nil {
		s.failLocked(rec, "missing_blob", "status: "+err.Error())
		return nil, unprocessable("missing_blob", "status: "+err.Error())
	}
	for _, a := range m.Artifacts {
		if a.Missing {
			continue
		}
		if err := verifyRegularFile(s.blobPath(a.SHA256), a.SHA256, a.Size); err != nil {
			s.failLocked(rec, "missing_blob", "artifact "+a.SHA256+": "+err.Error())
			return nil, unprocessable("missing_blob", "artifact "+a.SHA256+": "+err.Error())
		}
	}
	if rerr := ValidateSQLite(ctx, snapshotPath, m); rerr != nil {
		s.failLocked(rec, rerr.Code, rerr.Message)
		return nil, rerr
	}
	rec.State = StateValidated
	rec.UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}

	if contentDir == s.stagingGenDir(id) {
		if err := os.MkdirAll(filepath.Join(s.root, "generations"), 0o750); err != nil {
			return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
		}
		if _, err := os.Lstat(s.genDir(id)); err == nil {
			// A previous activation crashed after the rename; drop the stale
			// staging copy rather than merging.
			if err := os.RemoveAll(s.stagingGenDir(id)); err != nil {
				return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
			}
		} else if err := os.Rename(s.stagingGenDir(id), s.genDir(id)); err != nil {
			return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
		}
		if err := syncDir(filepath.Join(s.root, "generations")); err != nil {
			return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
		}
	}

	now := s.now().UTC()
	previous := s.state.CurrentGenerationID
	if prev := s.state.Generations[previous]; prev != nil && previous != id {
		prev.State = StateSuperseded
		prev.UpdatedAt = now
	}
	rec.State = StateActive
	rec.ActivatedAt = &now
	rec.UpdatedAt = now
	rec.LastError = ""
	rec.LastErrorCode = ""
	s.state.CurrentGenerationID = id
	s.state.CurrentSequence = rec.Sequence
	s.state.SourceID = m.SourceID

	ptr := currentPointer(m, mIdentity, now, now)
	if err := writeFileAtomic(s.currentPath(), mustMarshalIndent(ptr), 0o644); err != nil {
		s.failLocked(rec, "storage_unavailable", "write current.json: "+err.Error())
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}
	if err := s.saveLocked(); err != nil {
		return nil, &reqError{Status: 503, Code: "storage_unavailable", Message: err.Error()}
	}

	retained := s.applyRetentionLocked()
	s.log.Info("generation activated",
		"generation_id", id, "sequence", rec.Sequence,
		"previous_generation_id", previous, "retained", len(retained))

	return &ActivationResult{
		GenerationID: id, Sequence: rec.Sequence, ActivatedAt: now,
		PreviousGenerationID: previous, Retained: retained,
	}, nil
}

func (s *Store) failLocked(rec *GenRecord, code, msg string) {
	rec.State = StateFailed
	rec.LastErrorCode = code
	rec.LastError = msg
	rec.UpdatedAt = s.now().UTC()
	if err := s.saveLocked(); err != nil {
		s.log.Warn("could not persist failed generation state", "generation_id", rec.GenerationID, "err", err)
	}
	s.log.Warn("generation commit rejected",
		"generation_id", rec.GenerationID, "code", code, "reason", msg)
}

func mustMarshalIndent(v any) []byte {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return append(b, '\n')
}

func currentPointer(m *Manifest, id *Identity, receivedAt, activatedAt time.Time) CurrentPointer {
	artifactCount := 0
	for _, a := range m.Artifacts {
		if !a.Missing {
			artifactCount++
		}
	}
	genRel := filepath.ToSlash(filepath.Join("generations", id.GenerationID))
	return CurrentPointer{
		Object:            "current_generation",
		ProtocolVersion:   ProtocolVersion,
		GenerationID:      id.GenerationID,
		ManifestSHA256:    id.ManifestSHA256,
		Sequence:          m.Sequence,
		SourceID:          m.SourceID,
		SchemaVersion:     m.SchemaVersion,
		SnapshotCreatedAt: m.CreatedAt,
		StatusGeneratedAt: m.Status.GeneratedAt,
		ReceivedAt:        receivedAt.UTC(),
		ActivatedAt:       activatedAt.UTC(),
		GenerationPath:    genRel,
		SnapshotPath:      path.Join(genRel, SnapshotRelPath),
		StatusPath:        path.Join(genRel, StatusRelPath),
		ArtifactCount:     artifactCount,
		StaleAfterSeconds: m.Status.StaleAfterSeconds,
	}
}

// validateContentDir rejects symlinks or irregular files anywhere under dir.
func validateContentDir(dir string) error {
	if _, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("content directory unavailable: %w", err)
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink rejected: %s", p)
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("irregular file rejected: %s", p)
		}
		return nil
	})
}

func verifyRegularFile(path, wantSHA string, wantSize int64) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("missing (%v)", err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return errors.New("path is a symlink")
	}
	if !info.Mode().IsRegular() {
		return errors.New("path is not a regular file")
	}
	if info.Size() != wantSize {
		return fmt.Errorf("size is %d, expected %d", info.Size(), wantSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantSHA {
		return fmt.Errorf("sha256 is %s, expected %s", got, wantSHA)
	}
	return nil
}

func ensureNoSymlinkAncestors(root, path string) error {
	root = filepath.Clean(root)
	cur := filepath.Dir(path)
	var chain []string
	for {
		chain = append(chain, cur)
		if cur == root || cur == filepath.Dir(cur) {
			break
		}
		cur = filepath.Dir(cur)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		info, err := os.Lstat(chain[i])
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink in path: %s", chain[i])
		}
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("path escapes its root")
	}
	return nil
}

// applyRetentionLocked keeps the active generation plus Retention predecessors,
// deletes older generation directories and unreferenced blobs.
func (s *Store) applyRetentionLocked() []string {
	type candidate struct {
		id  string
		seq int64
	}
	var candidates []candidate
	for id, rec := range s.state.Generations {
		if rec.State == StateActive || rec.State == StateSuperseded {
			candidates = append(candidates, candidate{id: id, seq: rec.Sequence})
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].seq > candidates[j].seq })
	keep := make(map[string]bool)
	limit := s.opts.Retention + 1
	retained := make([]string, 0, limit)
	for i, c := range candidates {
		if i < limit {
			keep[c.id] = true
			retained = append(retained, c.id)
			continue
		}
		_ = os.RemoveAll(s.genDir(c.id))
		delete(s.state.Generations, c.id)
		s.log.Info("generation pruned by retention", "generation_id", c.id, "sequence", c.seq)
	}

	referenced := make(map[string]bool)
	for id := range keep {
		rec := s.state.Generations[id]
		if rec == nil {
			continue
		}
		m, _, rerr := ParseManifest(rec.Manifest)
		if rerr != nil {
			continue
		}
		for _, a := range m.Artifacts {
			if !a.Missing {
				referenced[a.SHA256] = true
			}
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.root, "artifacts"))
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !sha256Pattern.MatchString(name) {
				continue
			}
			if !referenced[name] {
				_ = os.Remove(s.blobPath(name))
				s.log.Info("unreferenced artifact blob collected", "sha256", name)
			}
		}
	}
	if err := s.saveLocked(); err != nil {
		s.log.Warn("could not persist state after retention", "err", err)
	}
	return retained
}

// GC removes abandoned staging directories and temp blobs older than TTL.
func (s *Store) GC() {
	cutoff := s.now().Add(-s.opts.StagingTTL)

	genRoot := filepath.Join(s.root, "staging", "generations")
	entries, _ := os.ReadDir(genRoot)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		s.mu.Lock()
		rec := s.state.Generations[e.Name()]
		if rec != nil && rec.State == StateActive {
			s.mu.Unlock()
			continue
		}
		_ = os.RemoveAll(filepath.Join(genRoot, e.Name()))
		if rec != nil && (rec.State == StatePending || rec.State == StateReceiving || rec.State == StateValidated) {
			rec.State = StateFailed
			rec.LastErrorCode = "staging_expired"
			rec.LastError = "staging directory expired before commit"
			rec.UpdatedAt = s.now().UTC()
			_ = s.saveLocked()
		}
		s.mu.Unlock()
		s.log.Info("expired staging generation collected", "generation_id", e.Name())
	}

	blobRoot := filepath.Join(s.root, "staging", "blobs")
	files, _ := os.ReadDir(blobRoot)
	for _, f := range files {
		info, err := f.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(blobRoot, f.Name()))
		}
	}
}

// Health checks that the volume is readable and writable.
func (s *Store) Health() (readable, writable bool) {
	if _, err := os.ReadDir(s.root); err == nil {
		readable = true
	}
	f, err := os.CreateTemp(filepath.Join(s.root, "state"), ".health-*")
	if err == nil {
		writable = true
		f.Close()
		os.Remove(f.Name())
	}
	return readable, writable
}

// StatusSummary reports the active generation, recent generations and usage.
func (s *Store) StatusSummary() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()

	type recent struct {
		GenerationID string     `json:"generation_id"`
		Sequence     int64      `json:"sequence"`
		State        string     `json:"state"`
		UpdatedAt    time.Time  `json:"updated_at"`
		ActivatedAt  *time.Time `json:"activated_at,omitempty"`
	}
	var list []recent
	for _, rec := range s.state.Generations {
		list = append(list, recent{
			GenerationID: rec.GenerationID, Sequence: rec.Sequence,
			State: rec.State, UpdatedAt: rec.UpdatedAt, ActivatedAt: rec.ActivatedAt,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Sequence > list[j].Sequence })
	if len(list) > 10 {
		list = list[:10]
	}
	var active any
	if rec := s.state.Generations[s.state.CurrentGenerationID]; rec != nil {
		active = map[string]any{
			"generation_id":  rec.GenerationID,
			"sequence":       rec.Sequence,
			"source_id":      rec.SourceID,
			"schema_version": rec.SchemaVersion,
			"activated_at":   rec.ActivatedAt,
		}
	}
	var artifactBytes int64
	var artifactCount int
	if entries, err := os.ReadDir(filepath.Join(s.root, "artifacts")); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil && !e.IsDir() {
				artifactBytes += info.Size()
				artifactCount++
			}
		}
	}
	return map[string]any{
		"protocol_version":   ProtocolVersion,
		"server_time":        s.now().UTC(),
		"active":             active,
		"current_sequence":   s.state.CurrentSequence,
		"source_id":          s.state.SourceID,
		"recent_generations": list,
		"storage": map[string]any{
			"root":             s.root,
			"artifact_count":   artifactCount,
			"artifact_bytes":   artifactBytes,
			"generation_bytes": s.opts.GenerationBytes,
		},
		"retention": map[string]any{
			"predecessors":        s.opts.Retention,
			"staging_ttl_seconds": int64(s.opts.StagingTTL.Seconds()),
		},
	}
}
