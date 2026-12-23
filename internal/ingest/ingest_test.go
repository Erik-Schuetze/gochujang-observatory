package ingest

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testToken = "0123456789abcdef0123456789abcdef"

type testEnv struct {
	t     *testing.T
	root  string
	store *Store
	srv   *httptest.Server
}

func newEnv(t *testing.T, retention int) *testEnv {
	t.Helper()
	root := t.TempDir()
	store, err := OpenStore(Options{
		Root: root, Retention: retention, StagingTTL: time.Hour,
		ArtifactBytes: 1 << 20, GenerationBytes: 8 << 20, MaxManifestBytes: 1 << 20,
		Log: discardLogger(), Now: time.Now,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	cfg := Config{Addr: ":0", Token: testToken, Root: root, Retention: retention,
		StagingTTL: time.Hour, ArtifactBytes: 1 << 20, GenerationBytes: 8 << 20,
		MaxManifestBytes: 1 << 20}
	s := NewServer(cfg, store, discardLogger(), "test", "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testEnv{t: t, root: root, store: store, srv: ts}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func (e *testEnv) req(method, path, token, contentType string, body []byte) (*http.Response, []byte) {
	e.t.Helper()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srv.URL+path, r)
	if err != nil {
		e.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func (e *testEnv) begin(raw []byte) (*http.Response, []byte) {
	return e.req(http.MethodPost, "/v1/ingest/generations", testToken, "application/json", raw)
}

type gen struct {
	manifest  *Manifest
	raw       []byte
	snapshot  []byte
	status    []byte
	artifacts map[string][]byte
}

func buildGeneration(t *testing.T, seq int64, counts map[string]int64, statusBytes []byte, artifacts map[string][]byte) *gen {
	t.Helper()
	return buildGenerationSchema(t, 1, seq, counts, statusBytes, artifacts)
}

func buildGenerationV2(t *testing.T, seq int64, counts map[string]int64, statusBytes []byte, artifacts map[string][]byte) *gen {
	t.Helper()
	return buildGenerationSchema(t, 2, seq, counts, statusBytes, artifacts)
}

func buildGenerationSchema(t *testing.T, schemaVersion int, seq int64, counts map[string]int64, statusBytes []byte, artifacts map[string][]byte) *gen {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gochujang.db")
	createSnapshotVersion(t, dbPath, schemaVersion, counts)
	snapshot, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	return buildGenerationWithSnapshotSchema(t, schemaVersion, seq, counts, snapshot, statusBytes, artifacts)
}

func buildGenerationWithSnapshot(t *testing.T, seq int64, counts map[string]int64, snapshot, statusBytes []byte, artifacts map[string][]byte) *gen {
	t.Helper()
	return buildGenerationWithSnapshotSchema(t, 1, seq, counts, snapshot, statusBytes, artifacts)
}

func buildGenerationWithSnapshotSchema(t *testing.T, schemaVersion int, seq int64, counts map[string]int64, snapshot, statusBytes []byte, artifacts map[string][]byte) *gen {
	t.Helper()
	statusSHA := sha256Hex(statusBytes)
	artifactList := make([]any, 0, len(artifacts))
	for sha, content := range artifacts {
		artifactList = append(artifactList, map[string]any{
			"id": "ART-0123456789abcdef", "sha256": sha, "size": len(content),
			"name": "result.json", "kind": "experiment_output", "recorded_path": "lab/result.json",
		})
	}
	sourceVersion := "0.1.0"
	if schemaVersion >= 2 {
		sourceVersion = "0.2.0"
	}
	core := map[string]any{
		"format": FormatName, "format_version": FormatVersion, "protocol_version": ProtocolVersion,
		"sequence": seq, "source_id": "src-0123456789abcdef0123456789abcdef",
		"source_version": sourceVersion, "schema_version": schemaVersion,
		"created_at": "2026-12-03T18:30:00Z",
		"snapshot": map[string]any{
			"path": SnapshotRelPath, "sha256": sha256Hex(snapshot), "size": len(snapshot),
			"integrity": "ok", "journal_mode": "delete",
		},
		"status": map[string]any{
			"path": StatusRelPath, "sha256": statusSHA, "size": len(statusBytes),
			"generated_at": "2026-12-03T18:29:41Z", "state": "thinking", "stale_after_seconds": 900,
		},
		"artifacts": artifactList,
		"counts":    counts,
		"sanitization": map[string]any{
			"version": 1, "rules": []any{"drop-session-pid"},
		},
	}
	coreJSON, _ := json.Marshal(core)
	canonical, err := canonicalize(coreJSON)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(canonical)
	sha := hex.EncodeToString(sum[:])
	genID := fmt.Sprintf("g-%010d-%s", seq, sha[:16])
	full := map[string]any{}
	for k, v := range core {
		full[k] = v
	}
	full["generation_id"] = genID
	full["manifest_sha256"] = sha
	raw, _ := json.Marshal(full)
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return &gen{manifest: &m, raw: raw, snapshot: snapshot, status: statusBytes, artifacts: artifacts}
}

func (e *testEnv) publish(g *gen) string {
	e.t.Helper()
	resp, body := e.begin(g.raw)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("begin: %d %s", resp.StatusCode, body)
	}
	var begin struct {
		GenerationID string `json:"generation_id"`
	}
	_ = json.Unmarshal(body, &begin)
	id := begin.GenerationID
	for sha, content := range g.artifacts {
		resp, body := e.req(http.MethodPut, "/v1/ingest/artifacts/"+sha, testToken, "application/octet-stream", content)
		if resp.StatusCode != http.StatusOK {
			e.t.Fatalf("artifact: %d %s", resp.StatusCode, body)
		}
	}
	if resp, body := e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "application/octet-stream", g.snapshot); resp.StatusCode != http.StatusOK {
		e.t.Fatalf("snapshot: %d %s", resp.StatusCode, body)
	}
	if resp, body := e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "application/octet-stream", g.status); resp.StatusCode != http.StatusOK {
		e.t.Fatalf("status: %d %s", resp.StatusCode, body)
	}
	resp, body = e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("commit: %d %s", resp.StatusCode, body)
	}
	return id
}

func createSnapshot(t *testing.T, path string, counts map[string]int64) {
	t.Helper()
	createSnapshotVersion(t, path, 1, counts)
}

func createSnapshotVersion(t *testing.T, path string, schemaVersion int, counts map[string]int64) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range requiredTablesFor(schemaVersion) {
		if _, err := db.Exec("CREATE TABLE " + table + " (id INTEGER PRIMARY KEY, x TEXT)"); err != nil {
			t.Fatalf("create %s: %v", table, err)
		}
	}
	if _, err := db.Exec("CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT, note TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO schema_migrations(version, applied_at, note) VALUES (?, '2026-12-03T00:00:00Z', 'test')", schemaVersion); err != nil {
		t.Fatal(err)
	}
	for key, n := range counts {
		table, ok := countedTables[key]
		if !ok {
			continue
		}
		for i := int64(0); i < n; i++ {
			if _, err := db.Exec("INSERT INTO " + table + " (x) VALUES ('v')"); err != nil {
				t.Fatalf("insert %s: %v", table, err)
			}
		}
	}
}

func baseCounts() map[string]int64 {
	return map[string]int64{"sessions": 1, "steps": 2, "observations": 3, "artifacts": 0}
}

func readCurrent(t *testing.T, root string) CurrentPointer {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "current.json"))
	if err != nil {
		t.Fatalf("read current.json: %v", err)
	}
	var p CurrentPointer
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCanonicalizeMatchesPublisher(t *testing.T) {
	in := []byte(`{"b":2,"a":{"z":"x","y":[1,true,null]},"s":"héllo"}`)
	got, err := canonicalize(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":{"y":[1,true,null],"z":"x"},"b":2,"s":"héllo"}`
	if string(got) != want {
		t.Fatalf("canonicalize\n got %q\nwant %q", got, want)
	}
}

func TestManifestIdentityAndRejection(t *testing.T) {
	g := buildGeneration(t, 42, baseCounts(), []byte(`{"state":"thinking"}`), nil)
	m, id, rerr := ParseManifest(g.raw)
	if rerr != nil {
		t.Fatalf("parse: %v", rerr)
	}
	if id.GenerationID != m.GenerationID || !strings.HasPrefix(id.GenerationID, "g-0000000042-") {
		t.Fatalf("unexpected identity %+v", id)
	}

	bad := *m
	bad.ManifestSHA256 = strings.Repeat("0", 64)
	raw, _ := json.Marshal(bad)
	if _, _, rerr := ParseManifest(raw); rerr == nil || rerr.Code != "manifest_checksum_mismatch" {
		t.Fatalf("expected checksum mismatch, got %v", rerr)
	}

	if _, _, rerr := ParseManifest([]byte(`{`)); rerr == nil || rerr.Status != 400 {
		t.Fatalf("expected malformed manifest, got %v", rerr)
	}

	badVersion := *m
	badVersion.ProtocolVersion = 2
	raw, _ = json.Marshal(badVersion)
	if _, _, rerr := ParseManifest(raw); rerr == nil || rerr.Code != "unsupported_version" {
		t.Fatalf("expected unsupported_version, got %v", rerr)
	}
}

func v2Counts() map[string]int64 {
	return map[string]int64{
		"sessions": 1, "steps": 2, "observations": 3, "observation_sources": 2,
		"questions": 1, "question_events": 3, "artifacts": 0,
	}
}

func TestSchemaVersionsAccepted(t *testing.T) {
	status := []byte(`{"state":"thinking"}`)

	for _, version := range []int{1, 2} {
		counts := v2Counts()
		if version == 1 {
			counts = baseCounts()
		}
		g := buildGenerationSchema(t, version, 1, counts, status, nil)
		m, _, rerr := ParseManifest(g.raw)
		if rerr != nil {
			t.Fatalf("schema v%d manifest rejected: %v", version, rerr)
		}
		if m.SchemaVersion != version {
			t.Fatalf("schema version round-trip: got %d, want %d", m.SchemaVersion, version)
		}
	}

	g := buildGenerationV2(t, 1, v2Counts(), status, nil)
	unsupported := *g.manifest
	unsupported.SchemaVersion = BuildSchemaVer + 1
	raw, _ := json.Marshal(unsupported)
	if _, _, rerr := ParseManifest(raw); rerr == nil || rerr.Code != "unsupported_version" || rerr.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expected unsupported_version, got %v", rerr)
	}

	zero := *g.manifest
	zero.SchemaVersion = 0
	raw, _ = json.Marshal(zero)
	if _, _, rerr := ParseManifest(raw); rerr == nil || rerr.Code != "invalid_manifest" {
		t.Fatalf("expected invalid_manifest for schema 0, got %v", rerr)
	}
}

func TestSchemaV1RoundTrip(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	g := buildGeneration(t, 1, baseCounts(), status, nil)
	id := e.publish(g)

	cur := readCurrent(t, e.root)
	if cur.GenerationID != id || cur.SchemaVersion != 1 {
		t.Fatalf("unexpected current pointer: %+v", cur)
	}
}

func TestSchemaV2RoundTrip(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	g := buildGenerationV2(t, 1, v2Counts(), status, nil)
	id := e.publish(g)

	cur := readCurrent(t, e.root)
	if cur.GenerationID != id || cur.SchemaVersion != 2 {
		t.Fatalf("unexpected current pointer: %+v", cur)
	}

	resp, body := e.req(http.MethodGet, "/v1/ingest/generations/"+id, testToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"state":"active"`) {
		t.Fatalf("generation: %d %s", resp.StatusCode, body)
	}
	resp, body = e.req(http.MethodGet, "/v1/ingest/status", testToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"schema_version":2`) {
		t.Fatalf("status: %d %s", resp.StatusCode, body)
	}
}

func TestSchemaV2MissingTableRejected(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	counts := v2Counts()

	dbPath := filepath.Join(t.TempDir(), "gochujang.db")
	createSnapshotVersion(t, dbPath, 2, counts)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP TABLE question_events"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	snapshot, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	g := buildGenerationWithSnapshotSchema(t, 2, 1, counts, snapshot, status, nil)
	if resp, body := e.begin(g.raw); resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %d %s", resp.StatusCode, body)
	}
	id := g.manifest.GenerationID
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "", g.snapshot)
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "", g.status)
	resp, body := e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "schema_mismatch") {
		t.Fatalf("expected schema_mismatch, got %d %s", resp.StatusCode, body)
	}
}

func TestSchemaV2CountMismatchRejected(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	declared := v2Counts()
	declared["observation_sources"] = 5

	dbCounts := v2Counts()
	dbPath := filepath.Join(t.TempDir(), "gochujang.db")
	createSnapshotVersion(t, dbPath, 2, dbCounts)
	snapshot, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	g := buildGenerationWithSnapshotSchema(t, 2, 1, declared, snapshot, status, nil)
	if resp, body := e.begin(g.raw); resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %d %s", resp.StatusCode, body)
	}
	id := g.manifest.GenerationID
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "", g.snapshot)
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "", g.status)
	resp, body := e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "count_mismatch") {
		t.Fatalf("expected count_mismatch, got %d %s", resp.StatusCode, body)
	}
}

func TestSchemaV2ForeignKeyViolationRejected(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	counts := v2Counts()
	counts["observation_sources"] = 1

	dbPath := filepath.Join(t.TempDir(), "gochujang.db")
	createSnapshotVersion(t, dbPath, 2, counts)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Replace the generic table with one that carries the schema-v2 foreign key
	// and insert an edge to a missing observation.
	if _, err := db.Exec("DROP TABLE observation_sources"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE observation_sources (id INTEGER PRIMARY KEY, observation_id INTEGER NOT NULL REFERENCES observations(id), x TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO observation_sources(observation_id, x) VALUES (999999, 'dangling')"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	g := buildGenerationWithSnapshotSchema(t, 2, 1, counts, snapshot, status, nil)
	if resp, body := e.begin(g.raw); resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %d %s", resp.StatusCode, body)
	}
	id := g.manifest.GenerationID
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "", g.snapshot)
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "", g.status)
	resp, body := e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "foreign_key_check") {
		t.Fatalf("expected foreign_key_check failure, got %d %s", resp.StatusCode, body)
	}
}

func TestHappyPathAndImmutability(t *testing.T) {
	e := newEnv(t, 1)
	artifact := []byte("artifact-body")
	artifactSHA := sha256Hex(artifact)
	status := []byte(`{"generated_at":"2026-12-03T18:29:41Z","state":"thinking"}`)
	g := buildGeneration(t, 1, baseCounts(), status, map[string][]byte{artifactSHA: artifact})
	id := e.publish(g)

	cur := readCurrent(t, e.root)
	if cur.GenerationID != id || cur.Sequence != 1 || cur.SnapshotPath != "generations/"+id+"/snapshot/gochujang.db" {
		t.Fatalf("bad current.json: %+v", cur)
	}
	if _, err := os.Stat(filepath.Join(e.root, "generations", id, "manifest.json")); err != nil {
		t.Fatalf("manifest not published: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "artifacts", artifactSHA)); err != nil {
		t.Fatalf("artifact not stored: %v", err)
	}

	before, _ := os.ReadFile(filepath.Join(e.root, "generations", id, "snapshot", "gochujang.db"))
	resp, body := e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "application/octet-stream", []byte("tampered"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("active snapshot upload should be idempotent, got %d %s", resp.StatusCode, body)
	}
	after, _ := os.ReadFile(filepath.Join(e.root, "generations", id, "snapshot", "gochujang.db"))
	if !bytes.Equal(before, after) {
		t.Fatal("active generation was modified")
	}

	// Committing again is idempotent.
	resp, body = e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"duplicate":true`) {
		t.Fatalf("duplicate commit: %d %s", resp.StatusCode, body)
	}
}

func TestUnauthorized(t *testing.T) {
	e := newEnv(t, 1)
	resp, _ := e.req(http.MethodGet, "/v1/ingest/status", "", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
	resp, _ = e.req(http.MethodGet, "/v1/ingest/status", "wrong-token", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
	resp, _ = e.req(http.MethodGet, "/v1/ingest/health", "", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health should be unauthenticated, got %d", resp.StatusCode)
	}
}

func TestStaleAndSequenceConflict(t *testing.T) {
	e := newEnv(t, 1)
	e.publish(buildGeneration(t, 2, baseCounts(), []byte(`{"state":"thinking"}`), nil))

	stale := buildGeneration(t, 1, baseCounts(), []byte(`{"state":"thinking"}`), nil)
	resp, body := e.begin(stale.raw)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "stale_generation") ||
		!strings.Contains(string(body), "current_sequence") {
		t.Fatalf("expected stale_generation, got %d %s", resp.StatusCode, body)
	}

	conflict := buildGeneration(t, 2, map[string]int64{"sessions": 9}, []byte(`{"state":"idle"}`), nil)
	resp, body = e.begin(conflict.raw)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "sequence_conflict") {
		t.Fatalf("expected sequence_conflict, got %d %s", resp.StatusCode, body)
	}
}

func TestRetainedSupersededGenerationIsStale(t *testing.T) {
	e := newEnv(t, 1)
	first := buildGeneration(t, 1, baseCounts(), []byte(`{"state":"a"}`), nil)
	e.publish(first)
	e.publish(buildGeneration(t, 2, baseCounts(), []byte(`{"state":"b"}`), nil))

	// The first generation is still retained as a predecessor, but replaying it
	// must be rejected as stale rather than accepted as a duplicate.
	resp, body := e.begin(first.raw)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "stale_generation") {
		t.Fatalf("expected stale_generation, got %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "current_sequence") {
		t.Fatalf("stale response missing current_sequence: %s", body)
	}
}

func TestChecksumAndSizeMismatch(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	g := buildGeneration(t, 1, baseCounts(), status, nil)
	resp, body := e.begin(g.raw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %s", body)
	}
	id := g.manifest.GenerationID

	resp, body = e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "application/octet-stream", []byte("not the snapshot"))
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "size_mismatch") {
		t.Fatalf("expected size_mismatch, got %d %s", resp.StatusCode, body)
	}
	if rec, _, _ := e.store.Generation(id); rec.SnapshotPresent {
		t.Fatal("failed upload should not mark snapshot present")
	}

	resp, body = e.req(http.MethodPut, "/v1/ingest/artifacts/"+strings.Repeat("a", 64), testToken, "application/octet-stream", []byte("x"))
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "checksum_mismatch") {
		t.Fatalf("expected artifact checksum_mismatch, got %d %s", resp.StatusCode, body)
	}
}

func TestInterruptedUploadLeavesNoPartial(t *testing.T) {
	e := newEnv(t, 1)
	status := []byte(`{"state":"thinking"}`)
	g := buildGeneration(t, 1, baseCounts(), status, nil)
	if _, body := e.begin(g.raw); !bytes.Contains(body, []byte(`"state":"pending"`)) {
		t.Fatalf("begin: %s", body)
	}
	id := g.manifest.GenerationID
	errReader := io.MultiReader(bytes.NewReader(g.snapshot[:10]), errReader{})
	_, rerr := e.store.StageGenerationFile(t.Context(), id, "snapshot", errReader, 0, 1<<20)
	if rerr == nil || rerr.Code != "upload_interrupted" {
		t.Fatalf("expected upload_interrupted, got %v", rerr)
	}
	staging := filepath.Join(e.root, "staging", "generations", id, "snapshot", "gochujang.db")
	if _, err := os.Stat(staging); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial staging file exists: %v", err)
	}
	if rec, _, _ := e.store.Generation(id); rec.SnapshotPresent {
		t.Fatal("interrupted upload marked present")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestFailedCommitKeepsActiveGeneration(t *testing.T) {
	e := newEnv(t, 1)
	first := e.publish(buildGeneration(t, 1, baseCounts(), []byte(`{"state":"thinking"}`), nil))
	before := readCurrent(t, e.root)

	// Random bytes with a matching manifest hash are not a valid SQLite DB.
	junk := []byte("this is not sqlite")
	g := buildGenerationWithSnapshot(t, 2, baseCounts(), junk, []byte(`{"state":"thinking"}`), nil)
	if resp, body := e.begin(g.raw); resp.StatusCode != http.StatusOK {
		t.Fatalf("begin: %s", body)
	}
	id := g.manifest.GenerationID
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "", g.snapshot)
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "", g.status)
	resp, body := e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "integrity_check_failed") {
		t.Fatalf("expected integrity failure, got %d %s", resp.StatusCode, body)
	}
	after := readCurrent(t, e.root)
	if after.GenerationID != before.GenerationID || after.GenerationID != first {
		t.Fatalf("active generation changed after failed commit: before=%s after=%s", before.GenerationID, after.GenerationID)
	}
}

func TestSymlinkRejected(t *testing.T) {
	e := newEnv(t, 1)
	g := buildGeneration(t, 1, baseCounts(), []byte(`{"state":"thinking"}`), nil)
	if _, body := e.begin(g.raw); !bytes.Contains(body, []byte(`"state":"pending"`)) {
		t.Fatalf("begin: %s", body)
	}
	id := g.manifest.GenerationID
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/snapshot", testToken, "", g.snapshot)
	e.req(http.MethodPut, "/v1/ingest/generations/"+id+"/status", testToken, "", g.status)
	genDir := filepath.Join(e.root, "staging", "generations", id)
	if err := os.Symlink("/etc/passwd", filepath.Join(genDir, "evil")); err != nil {
		t.Fatal(err)
	}
	resp, body := e.req(http.MethodPost, "/v1/ingest/generations/"+id+"/commit", testToken, "", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "unsafe_path") {
		t.Fatalf("expected unsafe_path, got %d %s", resp.StatusCode, body)
	}
}

func TestRetentionAndUnreferencedBlobGC(t *testing.T) {
	e := newEnv(t, 1)
	keep := []byte("blob-kept")
	keepSHA := sha256Hex(keep)
	drop := []byte("blob-dropped")
	dropSHA := sha256Hex(drop)
	e.publish(buildGeneration(t, 1, baseCounts(), []byte(`{"state":"a"}`), map[string][]byte{dropSHA: drop}))
	id2 := e.publish(buildGeneration(t, 2, baseCounts(), []byte(`{"state":"b"}`), nil))
	id3 := e.publish(buildGeneration(t, 3, baseCounts(), []byte(`{"state":"c"}`), map[string][]byte{keepSHA: keep}))

	entries, _ := os.ReadDir(filepath.Join(e.root, "generations"))
	var ids []string
	for _, ent := range entries {
		ids = append(ids, ent.Name())
	}
	if len(ids) != 2 || !contains(ids, id2) || !contains(ids, id3) {
		t.Fatalf("retention kept %v, want %s and %s", ids, id2, id3)
	}
	if _, err := os.Stat(filepath.Join(e.root, "artifacts", dropSHA)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unreferenced blob was not collected")
	}
	if _, err := os.Stat(filepath.Join(e.root, "artifacts", keepSHA)); err != nil {
		t.Fatal("referenced blob was collected")
	}
}

func contains(in []string, want string) bool {
	for _, v := range in {
		if v == want {
			return true
		}
	}
	return false
}

func TestStatusAndHealth(t *testing.T) {
	e := newEnv(t, 1)
	id := e.publish(buildGeneration(t, 1, baseCounts(), []byte(`{"state":"thinking"}`), nil))
	resp, body := e.req(http.MethodGet, "/v1/ingest/status", testToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), id) {
		t.Fatalf("status: %d %s", resp.StatusCode, body)
	}
	resp, body = e.req(http.MethodGet, "/v1/ingest/generations/"+id, testToken, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"state":"active"`) {
		t.Fatalf("generation: %d %s", resp.StatusCode, body)
	}
}
