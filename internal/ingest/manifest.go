package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	FormatName      = "gochujang-research-snapshot"
	FormatVersion   = 1
	ProtocolVersion = 1
	// MinSchemaVer is the oldest Gochujang SQLite schema this receiver understands.
	// Schema v1 snapshots remain coherent and are still accepted.
	MinSchemaVer = 1
	// BuildSchemaVer is the newest Gochujang SQLite schema this receiver was built
	// for. Schema v2 adds observation_sources and question_events.
	BuildSchemaVer   = 2
	SnapshotRelPath  = "snapshot/gochujang.db"
	StatusRelPath    = "status/status.json"
	generationPrefix = "g-"
)

var (
	sourceIDPattern   = regexp.MustCompile(`^src-[a-f0-9]{32}$`)
	sha256Pattern     = regexp.MustCompile(`^[a-f0-9]{64}$`)
	generationPattern = regexp.MustCompile(`^g-[0-9]{10}-[a-f0-9]{16}$`)
)

// Manifest is the v1 publication envelope. Additive fields are tolerated and
// are included in the canonical hash because only generation_id and
// manifest_sha256 are excluded from the core.
type Manifest struct {
	Format          string           `json:"format"`
	FormatVersion   int              `json:"format_version"`
	ProtocolVersion int              `json:"protocol_version"`
	GenerationID    string           `json:"generation_id"`
	ManifestSHA256  string           `json:"manifest_sha256"`
	Sequence        int64            `json:"sequence"`
	SourceID        string           `json:"source_id"`
	SourceVersion   string           `json:"source_version"`
	SchemaVersion   int              `json:"schema_version"`
	CreatedAt       string           `json:"created_at"`
	Snapshot        SnapshotRef      `json:"snapshot"`
	Status          StatusRef        `json:"status"`
	Artifacts       []ArtifactRef    `json:"artifacts"`
	Counts          map[string]int64 `json:"counts"`
	Sanitization    SanitizationRef  `json:"sanitization"`
}

type SnapshotRef struct {
	Path        string `json:"path"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	Integrity   string `json:"integrity"`
	JournalMode string `json:"journal_mode"`
}

type StatusRef struct {
	Path              string `json:"path"`
	SHA256            string `json:"sha256"`
	Size              int64  `json:"size"`
	GeneratedAt       string `json:"generated_at"`
	State             string `json:"state"`
	StaleAfterSeconds int64  `json:"stale_after_seconds"`
}

type ArtifactRef struct {
	ID           string `json:"id"`
	SHA256       string `json:"sha256"`
	Size         int64  `json:"size"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	RecordedPath string `json:"recorded_path"`
	Missing      bool   `json:"missing"`
}

type SanitizationRef struct {
	Version int      `json:"version"`
	Rules   []string `json:"rules"`
}

// Identity is the receiver-computed identity of a manifest.
type Identity struct {
	ManifestSHA256 string
	GenerationID   string
	CoreBytes      []byte
	Raw            []byte
}

// reqError is an HTTP-mappable request error.
type reqError struct {
	Status  int
	Code    string
	Message string
	Extra   map[string]any
}

func (e *reqError) Error() string { return e.Code + ": " + e.Message }

func badRequest(code, msg string) *reqError {
	return &reqError{Status: 400, Code: code, Message: msg}
}

func unprocessable(code, msg string) *reqError {
	return &reqError{Status: 422, Code: code, Message: msg}
}

// ParseManifest validates the envelope and recomputes the canonical identity.
func ParseManifest(body []byte) (*Manifest, *Identity, *reqError) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, badRequest("malformed_manifest", "manifest is not a JSON object: "+err.Error())
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, nil, badRequest("malformed_manifest", "manifest fields are malformed: "+err.Error())
	}

	if err := validateManifestFields(&m); err != nil {
		return nil, nil, err
	}

	delete(raw, "generation_id")
	delete(raw, "manifest_sha256")
	core, err := json.Marshal(raw)
	if err != nil {
		return nil, nil, badRequest("malformed_manifest", "manifest core cannot be encoded")
	}
	canonicalCore, err := canonicalize(core)
	if err != nil {
		return nil, nil, badRequest("malformed_manifest", "manifest core cannot be canonicalized: "+err.Error())
	}
	sum := sha256.Sum256(canonicalCore)
	manifestSHA := hex.EncodeToString(sum[:])
	generationID := fmt.Sprintf("g-%010d-%s", m.Sequence, manifestSHA[:16])

	if m.ManifestSHA256 != manifestSHA {
		return nil, nil, unprocessable("manifest_checksum_mismatch",
			"manifest_sha256 does not match the canonical manifest core")
	}
	if m.GenerationID != generationID {
		return nil, nil, unprocessable("manifest_checksum_mismatch",
			"generation_id does not match sequence and manifest hash")
	}

	return &m, &Identity{
		ManifestSHA256: manifestSHA,
		GenerationID:   generationID,
		CoreBytes:      canonicalCore,
		Raw:            append([]byte(nil), body...),
	}, nil
}

func validateManifestFields(m *Manifest) *reqError {
	if m.Format != FormatName {
		return unprocessable("invalid_manifest", fmt.Sprintf("unsupported format %q", m.Format))
	}
	if m.FormatVersion != FormatVersion {
		return unprocessable("unsupported_version", fmt.Sprintf("unsupported format_version %d", m.FormatVersion))
	}
	if m.ProtocolVersion != ProtocolVersion {
		return unprocessable("unsupported_version", fmt.Sprintf("unsupported protocol_version %d", m.ProtocolVersion))
	}
	if m.SchemaVersion < MinSchemaVer {
		return unprocessable("invalid_manifest", "schema_version must be positive")
	}
	if m.SchemaVersion > BuildSchemaVer {
		return unprocessable("unsupported_version",
			fmt.Sprintf("schema_version %d is newer than this receiver (%d)", m.SchemaVersion, BuildSchemaVer))
	}
	if !sourceIDPattern.MatchString(m.SourceID) {
		return unprocessable("invalid_manifest", "source_id must be src- followed by 32 lowercase hex characters")
	}
	if m.Sequence <= 0 {
		return unprocessable("invalid_manifest", "sequence must be a positive integer")
	}
	if !generationPattern.MatchString(m.GenerationID) {
		return unprocessable("invalid_manifest", "generation_id has the wrong shape")
	}
	if !sha256Pattern.MatchString(m.ManifestSHA256) {
		return unprocessable("invalid_manifest", "manifest_sha256 must be 64 lowercase hex characters")
	}
	if _, err := time.Parse(time.RFC3339, m.CreatedAt); err != nil {
		return unprocessable("invalid_manifest", "created_at must be RFC 3339")
	}

	if m.Snapshot.Path != SnapshotRelPath {
		return unprocessable("invalid_manifest", "snapshot.path must be "+SnapshotRelPath)
	}
	if !sha256Pattern.MatchString(m.Snapshot.SHA256) {
		return unprocessable("invalid_manifest", "snapshot.sha256 must be 64 lowercase hex characters")
	}
	if m.Snapshot.Size <= 0 {
		return unprocessable("invalid_manifest", "snapshot.size must be positive")
	}
	if !strings.EqualFold(m.Snapshot.Integrity, "ok") {
		return unprocessable("invalid_manifest", "snapshot.integrity must be ok")
	}
	if !strings.EqualFold(m.Snapshot.JournalMode, "delete") {
		return unprocessable("invalid_manifest", "snapshot.journal_mode must be delete")
	}

	if m.Status.Path != StatusRelPath {
		return unprocessable("invalid_manifest", "status.path must be "+StatusRelPath)
	}
	if !sha256Pattern.MatchString(m.Status.SHA256) {
		return unprocessable("invalid_manifest", "status.sha256 must be 64 lowercase hex characters")
	}
	if m.Status.Size < 0 {
		return unprocessable("invalid_manifest", "status.size must not be negative")
	}
	if m.Status.GeneratedAt != "" {
		if _, err := time.Parse(time.RFC3339, m.Status.GeneratedAt); err != nil {
			return unprocessable("invalid_manifest", "status.generated_at must be RFC 3339")
		}
	}
	if m.Status.StaleAfterSeconds < 0 {
		return unprocessable("invalid_manifest", "status.stale_after_seconds must not be negative")
	}

	seen := make(map[string]bool, len(m.Artifacts))
	for i, a := range m.Artifacts {
		if !sha256Pattern.MatchString(a.SHA256) {
			return unprocessable("invalid_manifest", fmt.Sprintf("artifacts[%d].sha256 must be 64 lowercase hex characters", i))
		}
		if a.Size < 0 {
			return unprocessable("invalid_manifest", fmt.Sprintf("artifacts[%d].size must not be negative", i))
		}
		if seen[a.SHA256] {
			return unprocessable("invalid_manifest", "duplicate artifact sha256 in manifest")
		}
		seen[a.SHA256] = true
	}

	for k, v := range m.Counts {
		if v < 0 {
			return unprocessable("invalid_manifest", fmt.Sprintf("counts.%s must not be negative", k))
		}
	}

	return nil
}
