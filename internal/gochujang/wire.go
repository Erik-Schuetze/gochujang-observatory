// Package gochujang is the observatory's typed client for Gochujang's read-only HTTP API.
package gochujang

import "encoding/json"

// Page is the API's list envelope. Resource-specific objects are decoded into T.
type Page[T any] struct {
	Object      string     `json:"object"`
	APIVersion  string     `json:"api_version"`
	Resource    string     `json:"resource"`
	GeneratedAt string     `json:"generated_at"`
	Items       []T        `json:"items"`
	Pagination  Pagination `json:"pagination"`
	Note        string     `json:"note"`
}

type Pagination struct {
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
	Total    int    `json:"total"`
	Returned int    `json:"returned"`
	HasMore  bool   `json:"has_more"`
	Order    string `json:"order"`
}

type ErrorEnvelope struct {
	Object     string   `json:"object"`
	APIVersion string   `json:"api_version"`
	Error      APIError `json:"error"`
}

type StatusExport struct {
	Available   bool    `json:"available"`
	Source      string  `json:"source"`
	GeneratedAt string  `json:"generated_at"`
	AgeSeconds  float64 `json:"age_seconds"`
	Stale       bool    `json:"stale"`
	Reason      *string `json:"reason"`
}

type Health struct {
	Object        string          `json:"object"`
	APIVersion    string          `json:"api_version"`
	Release       string          `json:"release"`
	GeneratedAt   string          `json:"generated_at"`
	Status        string          `json:"status"`
	UptimeSeconds float64         `json:"uptime_seconds"`
	Mode          string          `json:"mode"`
	Reachability  string          `json:"reachability"`
	Sync          *Sync           `json:"sync"`
	API           HealthAPI       `json:"api"`
	Database      DatabaseInfo    `json:"database"`
	Gochujang     HealthGochujang `json:"gochujang"`
	Checks        []HealthCheck   `json:"checks"`
	Warnings      []string        `json:"warnings"`
}

// Sync is the additive replication metadata served by the API in replica mode.
// Consumers must tolerate its absence in live mode.
type Sync struct {
	Object            string  `json:"object"`
	Mode              string  `json:"mode"`
	Available         bool    `json:"available"`
	SourceID          string  `json:"source_id"`
	GenerationID      string  `json:"generation_id"`
	Sequence          int64   `json:"sequence"`
	SchemaVersion     int     `json:"schema_version"`
	SnapshotCreatedAt string  `json:"snapshot_created_at"`
	ReceivedAt        string  `json:"received_at"`
	AgeSeconds        float64 `json:"age_seconds"`
	Stale             bool    `json:"stale"`
	StaleAfterSeconds int64   `json:"stale_after_seconds"`
	ArtifactCount     int     `json:"artifact_count"`
}

type HealthAPI struct {
	StartedAt           string `json:"started_at"`
	Bind                Bind   `json:"bind"`
	AuthRequired        bool   `json:"auth_required"`
	ReadOnly            bool   `json:"read_only"`
	AllowedNetworkCount int    `json:"allowed_network_count"`
	CORSOriginCount     int    `json:"cors_origin_count"`
}

type Bind struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Loopback bool   `json:"loopback"`
}

type HealthGochujang struct {
	State             string       `json:"state"`
	Reachability      string       `json:"reachability"`
	LastReportedState string       `json:"last_reported_state"`
	LastReportedAt    string       `json:"last_reported_at"`
	Session           *Session     `json:"session"`
	PauseRequested    bool         `json:"pause_requested"`
	StopRequested     bool         `json:"stop_requested"`
	StatusExport      StatusExport `json:"status_export"`
	LastStep          *Step        `json:"last_step"`
}

type HealthCheck struct {
	Name   string          `json:"name"`
	OK     bool            `json:"ok"`
	Detail json.RawMessage `json:"detail"`
}

type DatabaseInfo struct {
	Available             bool     `json:"available"`
	File                  string   `json:"file"`
	SchemaVersion         int      `json:"schema_version"`
	APIKnownSchemaVersion int      `json:"api_known_schema_version"`
	SchemaNewerThanAPI    bool     `json:"schema_newer_than_api"`
	JournalMode           string   `json:"journal_mode"`
	DBBytes               int64    `json:"db_bytes"`
	WALBytes              int64    `json:"wal_bytes"`
	SHMBytes              int64    `json:"shm_bytes"`
	MissingRequiredTables []string `json:"missing_required_tables"`
	TablesPresent         []string `json:"tables_present"`
	TableCount            int      `json:"table_count"`
}

type Capabilities struct {
	Object         string                     `json:"object"`
	APIVersion     string                     `json:"api_version"`
	Release        string                     `json:"release"`
	GeneratedAt    string                     `json:"generated_at"`
	ReadOnly       bool                       `json:"read_only"`
	Database       DatabaseInfo               `json:"database"`
	Authentication map[string]json.RawMessage `json:"authentication"`
	Capabilities   map[string]json.RawMessage `json:"capabilities"`
	Provenance     map[string]json.RawMessage `json:"provenance"`
	Limitations    []string                   `json:"limitations"`
}

type StatusEnvelope struct {
	Object            string          `json:"object"`
	APIVersion        string          `json:"api_version"`
	GeneratedAt       string          `json:"generated_at"`
	Available         bool            `json:"available"`
	Source            string          `json:"source"`
	AgeSeconds        *float64        `json:"age_seconds"`
	Stale             *bool           `json:"stale"`
	StaleAfterSeconds *float64        `json:"stale_after_seconds"`
	Sync              *Sync           `json:"sync"`
	Status            json.RawMessage `json:"status"`
	Derived           json.RawMessage `json:"derived"`
	Operational       json.RawMessage `json:"operational"`
}

// StatusData is the parsed status export. Unknown fields are ignored.
type StatusData struct {
	GeneratedAt           string                     `json:"generated_at"`
	State                 string                     `json:"state"`
	Session               *StatusSession             `json:"session"`
	LastAction            *LastAction                `json:"last_action"`
	OpenQuestions         []Question                 `json:"open_questions"`
	UnresolvedPredictions []Prediction               `json:"unresolved_predictions"`
	LastSurprise          *Surprise                  `json:"last_surprise"`
	LastArtifact          *Artifact                  `json:"last_artifact"`
	EvidenceBalance       map[string]int             `json:"evidence_balance"`
	Counts                map[string]json.RawMessage `json:"counts"`
	Model                 *ModelStatus               `json:"model"`
	Budgets               *Budgets                   `json:"budgets"`
	LastTool              *LastTool                  `json:"last_tool"`
}

type StatusSession struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Mode      string `json:"mode"`
	StartedAt string `json:"started_at"`
	LastStep  int    `json:"last_step"`
}

type LastAction struct {
	At     string `json:"at"`
	Phase  string `json:"phase"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

type Budgets struct {
	CompletionTokens BudgetUsage `json:"completion_tokens"`
	ModelCalls       BudgetUsage `json:"model_calls"`
	ToolCalls        BudgetUsage `json:"tool_calls"`
	WallHardS        int         `json:"wall_hard_s"`
}

type BudgetUsage struct {
	Used int `json:"used"`
	Soft int `json:"soft"`
	Hard int `json:"hard"`
}

type ModelStatus struct {
	Owned      bool            `json:"owned"`
	PID        int             `json:"pid"`
	Port       int             `json:"port"`
	Provenance json.RawMessage `json:"provenance"`
}

type LastTool struct {
	Name string `json:"name"`
}

type Current struct {
	Object                string                     `json:"object"`
	APIVersion            string                     `json:"api_version"`
	GeneratedAt           string                     `json:"generated_at"`
	Mode                  string                     `json:"mode"`
	Sync                  *Sync                      `json:"sync"`
	StatusExport          StatusExport               `json:"status_export"`
	Status                json.RawMessage            `json:"status"`
	Session               *Session                   `json:"session"`
	ActiveQuestion        *Question                  `json:"active_question"`
	OpenQuestions         []Question                 `json:"open_questions"`
	UnresolvedPredictions []Prediction               `json:"unresolved_predictions"`
	RecentActivity        []Step                     `json:"recent_activity"`
	LatestEpisode         *Episode                   `json:"latest_episode"`
	LatestTheory          *Theory                    `json:"latest_theory"`
	LatestExperiment      *Experiment                `json:"latest_experiment"`
	LastSurprise          *Surprise                  `json:"last_surprise"`
	LastArtifact          *Artifact                  `json:"last_artifact"`
	EvidenceBalance       map[string]int             `json:"evidence_balance"`
	Counts                map[string]json.RawMessage `json:"counts"`
}

// CountInt returns the integer value stored under key in a counts object.
// Schema v2 counts mix integers with nested objects (worlds, excluded,
// filters); a nested object is not a count and yields 0.
func CountInt(counts map[string]json.RawMessage, key string) int {
	raw, ok := counts[key]
	if !ok {
		return 0
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0
	}
	return n
}

// IntegerCounts returns only the integer-valued entries of a counts object,
// preserving the flat counts the observatory has always rendered. Nested
// scope objects are dropped rather than stringified.
func IntegerCounts(counts map[string]json.RawMessage) map[string]int {
	if counts == nil {
		return nil
	}
	out := make(map[string]int, len(counts))
	for key, raw := range counts {
		var n int
		if err := json.Unmarshal(raw, &n); err == nil {
			out[key] = n
		}
	}
	return out
}

// CountInts is the status export's flat integer counts for templates.
func (s StatusData) CountInts() map[string]int { return IntegerCounts(s.Counts) }

type Session struct {
	Object          string          `json:"object"`
	APIVersion      string          `json:"api_version"`
	GeneratedAt     string          `json:"generated_at"`
	ID              string          `json:"id"`
	SessionID       *string         `json:"session_id"`
	CreatedAt       string          `json:"created_at"`
	StartedAt       string          `json:"started_at"`
	EndedAt         *string         `json:"ended_at"`
	Status          string          `json:"status"`
	Trigger         *string         `json:"trigger"`
	Mode            *string         `json:"mode"`
	Provenance      string          `json:"provenance"`
	Config          json.RawMessage `json:"config"`
	ModelMeta       json.RawMessage `json:"model_meta"`
	Budget          json.RawMessage `json:"budget"`
	Summary         *string         `json:"summary"`
	LastStep        int             `json:"last_step"`
	Current         *bool           `json:"current"`
	DurationSeconds *float64        `json:"duration_seconds"`

	// Schema v2 prompt/config/server provenance. Optional for older responses.
	PromptSHA256 *string         `json:"prompt_sha256"`
	ConfigSHA256 *string         `json:"config_sha256"`
	GitCommit    *string         `json:"git_commit"`
	Server       json.RawMessage `json:"server"`
	Overrides    json.RawMessage `json:"overrides"`
}

type Step struct {
	Object            string          `json:"object"`
	APIVersion        string          `json:"api_version"`
	GeneratedAt       string          `json:"generated_at"`
	ID                int64           `json:"id"`
	SessionID         string          `json:"session_id"`
	N                 int             `json:"n"`
	Phase             string          `json:"phase"`
	Kind              string          `json:"kind"`
	Status            string          `json:"status"`
	CreatedAt         string          `json:"created_at"`
	Detail            json.RawMessage `json:"detail"`
	DetailURL         string          `json:"detail_url"`
	DetailIsModelText bool            `json:"detail_is_model_text"`
}

type Observation struct {
	Object        string          `json:"object"`
	APIVersion    string          `json:"api_version"`
	GeneratedAt   string          `json:"generated_at"`
	ID            string          `json:"id"`
	SessionID     *string         `json:"session_id"`
	CreatedAt     string          `json:"created_at"`
	World         string          `json:"world"`
	Action        string          `json:"action"`
	Content       string          `json:"content"`
	Features      json.RawMessage `json:"features"`
	NoiseEstimate *float64        `json:"noise_estimate"`
	IsHeldout     bool            `json:"is_heldout"`
	Source        *string         `json:"source"`
	Trust         string          `json:"trust"`
	ContentHash   *string         `json:"content_hash"`
	Params        json.RawMessage `json:"params"`

	// Schema v2 retrieval provenance. These are optional so an older API
	// response decodes without error and the observatory falls back to the
	// parameters it has always carried.
	RequestedURL *string             `json:"requested_url"`
	FinalURL     *string             `json:"final_url"`
	RetrievedAt  *string             `json:"retrieved_at"`
	HTTPStatus   *int                `json:"http_status"`
	ContentType  *string             `json:"content_type"`
	RawSHA256    *string             `json:"raw_sha256"`
	Provenance   json.RawMessage     `json:"provenance"`
	Sources      []ObservationSource `json:"sources"`
}

// ObservationSource is one ordered search result attached to an observation.
type ObservationSource struct {
	ID            int64   `json:"id"`
	ObservationID string  `json:"observation_id"`
	Rank          *int    `json:"rank"`
	URL           *string `json:"url"`
	Title         *string `json:"title"`
	Snippet       *string `json:"snippet"`
	Engine        *string `json:"engine"`
	RetrievedAt   *string `json:"retrieved_at"`
	CreatedAt     string  `json:"created_at"`
}

// QuestionEvent is an append-only question lifecycle transition. Note and
// evidence are model-authored context; the from/to status transition is
// harness-recorded.
type QuestionEvent struct {
	ID         string          `json:"id"`
	QuestionID string          `json:"question_id"`
	Event      string          `json:"event"`
	FromStatus *string         `json:"from_status"`
	ToStatus   string          `json:"to_status"`
	Note       *string         `json:"note"`
	Evidence   json.RawMessage `json:"evidence"`
	CreatedAt  string          `json:"created_at"`
}

type Question struct {
	Object            string          `json:"object"`
	APIVersion        string          `json:"api_version"`
	GeneratedAt       string          `json:"generated_at"`
	ID                string          `json:"id"`
	SessionID         *string         `json:"session_id"`
	CreatedAt         string          `json:"created_at"`
	Text              string          `json:"text"`
	Kind              string          `json:"kind"`
	Status            string          `json:"status"`
	Scope             *string         `json:"scope"`
	MeasurableOutcome *string         `json:"measurable_outcome"`
	Falsification     *string         `json:"falsification"`
	RequiredEvidence  *string         `json:"required_evidence"`
	EstimatedCost     *float64        `json:"estimated_cost"`
	Origin            json.RawMessage `json:"origin"`
	MissionLink       *string         `json:"mission_link"`
	ParentID          *string         `json:"parent_id"`
	PredictedLP       *float64        `json:"predicted_lp"`
	RealizedLP        *float64        `json:"realized_lp"`

	// Schema v2 append-only lifecycle data. The canonical status above stays
	// authoritative; these records explain how it got there.
	StatusHistory    []QuestionEvent `json:"status_history"`
	LifecycleEvents  []QuestionEvent `json:"lifecycle_events"`
	Conclusions      []QuestionEvent `json:"conclusions"`
	LatestConclusion *QuestionEvent  `json:"latest_conclusion"`
}

type Origin struct {
	ObservationIDs []string `json:"observation_ids"`
}

type Theory struct {
	Object      string          `json:"object"`
	APIVersion  string          `json:"api_version"`
	GeneratedAt string          `json:"generated_at"`
	ID          string          `json:"id"`
	SessionID   *string         `json:"session_id"`
	CreatedAt   string          `json:"created_at"`
	QuestionID  *string         `json:"question_id"`
	Version     int             `json:"version"`
	Kind        string          `json:"kind"`
	Statement   string          `json:"statement"`
	Scope       *string         `json:"scope"`
	Mechanism   *string         `json:"mechanism"`
	Assumptions *string         `json:"assumptions"`
	Parameters  json.RawMessage `json:"parameters"`
	Competing   json.RawMessage `json:"competing"`
	Confidence  *float64        `json:"confidence"`
	ModelKind   *string         `json:"model_kind"`
	ModelPath   *string         `json:"model_path"`
	ModelHash   *string         `json:"model_hash"`
	Supersedes  *string         `json:"supersedes"`
}

type Prediction struct {
	Object      string          `json:"object"`
	APIVersion  string          `json:"api_version"`
	GeneratedAt string          `json:"generated_at"`
	ID          string          `json:"id"`
	SessionID   *string         `json:"session_id"`
	CreatedAt   string          `json:"created_at"`
	TheoryID    *string         `json:"theory_id"`
	QuestionID  *string         `json:"question_id"`
	Target      json.RawMessage `json:"target"`
	Expected    json.RawMessage `json:"expected"`
	Probability *float64        `json:"probability"`
	Tolerance   *float64        `json:"tolerance"`
	ErrorKind   *string         `json:"error_kind"`
	ErrorValue  *float64        `json:"error_value"`
	Brier       *float64        `json:"brier"`
	Resolved    bool            `json:"resolved"`
	ResolvedAt  *string         `json:"resolved_at"`
	IsHeldout   bool            `json:"is_heldout"`

	// Schema v2 resolution and preregistration provenance.
	TargetKey         *string         `json:"target_key"`
	Context           json.RawMessage `json:"context"`
	ResolvedByKind    *string         `json:"resolved_by_kind"`
	ResolvedByID      *string         `json:"resolved_by_id"`
	ResolvedSessionID *string         `json:"resolved_session_id"`
	ResolutionNote    *string         `json:"resolution_note"`
	Experiments       []ExperimentRef `json:"experiments"`
	ExperimentIDs     []string        `json:"experiment_ids"`
	Preregistered     bool            `json:"preregistered"`
}

// ExperimentRef is the compact experiment link included with a prediction.
type ExperimentRef struct {
	ID           string  `json:"id"`
	PredictionID *string `json:"prediction_id"`
	Mode         string  `json:"mode"`
	Status       string  `json:"status"`
	Title        string  `json:"title"`
	CreatedAt    string  `json:"created_at"`
}

type Revision struct {
	Object             string   `json:"object"`
	APIVersion         string   `json:"api_version"`
	GeneratedAt        string   `json:"generated_at"`
	ID                 string   `json:"id"`
	SessionID          *string  `json:"session_id"`
	CreatedAt          string   `json:"created_at"`
	TheoryID           string   `json:"theory_id"`
	FromVersion        *int     `json:"from_version"`
	ToVersion          *int     `json:"to_version"`
	Reason             string   `json:"reason"`
	PredictionErrorIDs []string `json:"prediction_error_ids"`
}

type Action struct {
	Object       string          `json:"object"`
	APIVersion   string          `json:"api_version"`
	GeneratedAt  string          `json:"generated_at"`
	ID           string          `json:"id"`
	SessionID    *string         `json:"session_id"`
	CreatedAt    string          `json:"created_at"`
	QuestionID   *string         `json:"question_id"`
	Action       json.RawMessage `json:"action"`
	Cost         *float64        `json:"cost"`
	ExpectedLP   *float64        `json:"expected_lp"`
	Chosen       bool            `json:"chosen"`
	Rationale    *string         `json:"rationale"`
	RealizedGain *float64        `json:"realized_gain"`
}

type Surprise struct {
	Object         string          `json:"object"`
	APIVersion     string          `json:"api_version"`
	GeneratedAt    string          `json:"generated_at"`
	ID             string          `json:"id"`
	SessionID      *string         `json:"session_id"`
	CreatedAt      string          `json:"created_at"`
	PredictionID   *string         `json:"prediction_id"`
	Expected       json.RawMessage `json:"expected"`
	Observed       json.RawMessage `json:"observed"`
	ErrorValue     *float64        `json:"error_value"`
	Classification string          `json:"classification"`
	NoiseEstimate  *float64        `json:"noise_estimate"`
	FollowUp       *string         `json:"follow_up"`
}

type Experiment struct {
	Object       string          `json:"object"`
	APIVersion   string          `json:"api_version"`
	GeneratedAt  string          `json:"generated_at"`
	ID           string          `json:"id"`
	SessionID    *string         `json:"session_id"`
	CreatedAt    string          `json:"created_at"`
	QuestionID   *string         `json:"question_id"`
	TheoryID     *string         `json:"theory_id"`
	PredictionID *string         `json:"prediction_id"`
	Title        string          `json:"title"`
	Mode         string          `json:"mode"`
	Protocol     *string         `json:"protocol"`
	Criteria     json.RawMessage `json:"criteria"`
	Entrypoint   string          `json:"entrypoint"`
	FrozenDir    string          `json:"frozen_dir"`
	CodeHash     string          `json:"code_hash"`
	Status       string          `json:"status"`
	Result       json.RawMessage `json:"result"`
	Conclusion   *string         `json:"conclusion"`

	// Detail responses add the cited prediction and whether this experiment was
	// preregistered against it. Optional for list responses.
	Prediction    *Prediction `json:"prediction"`
	Preregistered bool        `json:"preregistered"`
}

type ExperimentRun struct {
	Object       string          `json:"object"`
	APIVersion   string          `json:"api_version"`
	GeneratedAt  string          `json:"generated_at"`
	ID           string          `json:"id"`
	SessionID    *string         `json:"session_id"`
	CreatedAt    string          `json:"created_at"`
	ExperimentID string          `json:"experiment_id"`
	StartedAt    string          `json:"started_at"`
	EndedAt      *string         `json:"ended_at"`
	ExitCode     *int            `json:"exit_code"`
	StdoutPath   *string         `json:"stdout_path"`
	StderrPath   *string         `json:"stderr_path"`
	StdoutSHA    *string         `json:"stdout_sha"`
	Metrics      json.RawMessage `json:"metrics"`
	Artifacts    json.RawMessage `json:"artifacts"`
	EnvHash      *string         `json:"env_hash"`
	Seed         *int64          `json:"seed"`
	WallTime     *float64        `json:"wall_time"`
	Status       string          `json:"status"`
	IntentKey    *string         `json:"intent_key"`
}

type Episode struct {
	Object        string   `json:"object"`
	APIVersion    string   `json:"api_version"`
	GeneratedAt   string   `json:"generated_at"`
	ID            string   `json:"id"`
	SessionID     *string  `json:"session_id"`
	CreatedAt     string   `json:"created_at"`
	Title         string   `json:"title"`
	Summary       string   `json:"summary"`
	Outcome       *string  `json:"outcome"`
	Tags          []string `json:"tags"`
	Artifacts     []string `json:"artifacts"`
	CausalSummary *string  `json:"causal_summary"`
}

type Note struct {
	Object         string   `json:"object"`
	APIVersion     string   `json:"api_version"`
	GeneratedAt    string   `json:"generated_at"`
	ID             string   `json:"id"`
	SessionID      *string  `json:"session_id"`
	CreatedAt      string   `json:"created_at"`
	Text           string   `json:"text"`
	ObservationIDs []string `json:"observation_ids"`
}

type Artifact struct {
	Object      string          `json:"object"`
	APIVersion  string          `json:"api_version"`
	GeneratedAt string          `json:"generated_at"`
	ID          string          `json:"id"`
	SessionID   *string         `json:"session_id"`
	CreatedAt   string          `json:"created_at"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Path        string          `json:"path"`
	Hash        *string         `json:"hash"`
	Size        *int64          `json:"size"`
	Manifest    json.RawMessage `json:"manifest"`
	Retrievable bool            `json:"retrievable"`
	ContentURL  string          `json:"content_url"`
	File        ArtifactFile    `json:"file"`

	// Schema v2 recorded artifact metadata. Optional for older responses.
	ContentType *string `json:"content_type"`
	StepID      *int64  `json:"step_id"`
	Source      *string `json:"source"`
}

type ArtifactFile struct {
	ContentType string  `json:"content_type"`
	Inline      bool    `json:"inline"`
	Retrievable bool    `json:"retrievable"`
	SizeOnDisk  int64   `json:"size_on_disk"`
	ModifiedAt  *string `json:"modified_at"`
	// Status and Reason explain an unavailable artifact.  The API reports
	// "missing", "corrupt", "unsafe" or a verification failure; they are never
	// used to serve bytes.
	Status string  `json:"status"`
	Reason *string `json:"reason"`
}

type RetrievalEntry struct {
	Object    string   `json:"object"`
	ID        int64    `json:"id"`
	SessionID *string  `json:"session_id"`
	Query     string   `json:"query"`
	ResultIDs []string `json:"result_ids"`
	Used      bool     `json:"used"`
	Helped    bool     `json:"helped"`
	CreatedAt string   `json:"created_at"`
}

type Thread struct {
	Object             string         `json:"object"`
	Question           Question       `json:"question"`
	Ancestors          []Question     `json:"ancestors"`
	Children           []Question     `json:"children"`
	Theories           []Theory       `json:"theories"`
	Predictions        []Prediction   `json:"predictions"`
	Experiments        []Experiment   `json:"experiments"`
	Revisions          []Revision     `json:"revisions"`
	OriginObservations []Observation  `json:"origin_observations"`
	MissingOriginIDs   []string       `json:"missing_origin_observation_ids"`
	Counts             map[string]int `json:"counts"`
	APIVersion         string         `json:"api_version"`
	GeneratedAt        string         `json:"generated_at"`

	// Schema v2 append-only question lifecycle. Optional for older responses.
	Events           []QuestionEvent `json:"events"`
	Conclusions      []QuestionEvent `json:"conclusions"`
	LatestConclusion *QuestionEvent  `json:"latest_conclusion"`
}

type ThreadSummary struct {
	Object               string         `json:"object"`
	Question             Question       `json:"question"`
	ParentID             *string        `json:"parent_id"`
	OriginObservationIDs []string       `json:"origin_observation_ids"`
	Counts               map[string]int `json:"counts"`
}

// SourceBreakdown is the read-only /v1/sources aggregate over recorded
// observation provenance. Counts describe fetch activity, not importance.
type SourceBreakdown struct {
	Object           string          `json:"object"`
	APIVersion       string          `json:"api_version"`
	GeneratedAt      string          `json:"generated_at"`
	Mode             string          `json:"mode"`
	ReadOnly         bool            `json:"read_only"`
	Domains          []SourceCount   `json:"domains"`
	Sources          []SourceCount   `json:"sources"`
	Engines          []SourceCount   `json:"engines"`
	CacheHits        int             `json:"cache_hits"`
	PDFDocuments     int             `json:"pdf_documents"`
	ObservationCount int             `json:"observation_count"`
	Filters          json.RawMessage `json:"filters"`
	Scope            SourceScope     `json:"scope"`
	Note             string          `json:"note"`
}

type SourceCount struct {
	Domain string `json:"domain"`
	Source string `json:"source"`
	Engine string `json:"engine"`
	Count  int    `json:"count"`
}

// Label returns the non-empty key of the count row.
func (c SourceCount) Label() string {
	switch {
	case c.Domain != "":
		return c.Domain
	case c.Source != "":
		return c.Source
	default:
		return c.Engine
	}
}

type SourceScope struct {
	IncludeMock      bool `json:"include_mock"`
	IncludeSynthetic bool `json:"include_synthetic"`
	Raw              bool `json:"raw"`
}

type Memory struct {
	Object          string                     `json:"object"`
	APIVersion      string                     `json:"api_version"`
	GeneratedAt     string                     `json:"generated_at"`
	Counts          map[string]int             `json:"counts"`
	RecentNotes     []Note                     `json:"recent_notes"`
	RecentRetrieval []RetrievalEntry           `json:"recent_retrieval"`
	Search          map[string]json.RawMessage `json:"search"`
	Skills          json.RawMessage            `json:"skills"`
	SelfModel       json.RawMessage            `json:"self_model"`
	EvidenceBalance map[string]int             `json:"evidence_balance"`
}

type MemorySearch struct {
	Object      string             `json:"object"`
	APIVersion  string             `json:"api_version"`
	GeneratedAt string             `json:"generated_at"`
	Query       string             `json:"query"`
	Terms       []string           `json:"terms"`
	Items       []MemorySearchItem `json:"items"`
	Note        string             `json:"note"`
}

type MemorySearchItem struct {
	Object     string   `json:"object"`
	MemoryKind string   `json:"memory_kind"`
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	RecordID   string   `json:"record_id"`
	SessionID  *string  `json:"session_id"`
	Title      string   `json:"title"`
	Text       string   `json:"text"`
	Content    string   `json:"content"`
	Statement  string   `json:"statement"`
	Snippet    string   `json:"snippet"`
	Score      *float64 `json:"score"`
	CreatedAt  string   `json:"created_at"`
	Href       string   `json:"href"`
}

type Skills struct {
	Object          string      `json:"object"`
	Available       bool        `json:"available"`
	Root            string      `json:"root"`
	Items           []SkillItem `json:"items"`
	Truncated       bool        `json:"truncated"`
	SkippedSymlinks int         `json:"skipped_symlinks"`
	Note            string      `json:"note"`
}

type SkillItem struct {
	Name       string  `json:"name"`
	Size       int64   `json:"size"`
	ModifiedAt *string `json:"modified_at"`
	Executable bool    `json:"executable"`
}

type SelfModel struct {
	Object          string   `json:"object"`
	APIVersion      string   `json:"api_version"`
	GeneratedAt     string   `json:"generated_at"`
	Available       bool     `json:"available"`
	Implemented     bool     `json:"implemented"`
	Reason          string   `json:"reason"`
	ExpectedSources []string `json:"expected_sources"`
}

type Metrics struct {
	Object      string          `json:"object"`
	APIVersion  string          `json:"api_version"`
	GeneratedAt string          `json:"generated_at"`
	API         json.RawMessage `json:"api"`
	Database    json.RawMessage `json:"database"`
	Gochujang   json.RawMessage `json:"gochujang"`
	Model       json.RawMessage `json:"model"`
	Resources   json.RawMessage `json:"resources"`
}

type Graph struct {
	Object              string         `json:"object"`
	SessionID           *string        `json:"session_id"`
	IncludeObservations bool           `json:"include_observations"`
	Truncated           bool           `json:"truncated"`
	Counts              map[string]any `json:"counts"`
	Nodes               []GraphNode    `json:"nodes"`
	Edges               []GraphEdge    `json:"edges"`
}

type GraphNode struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	Label     string  `json:"label"`
	SessionID *string `json:"session_id"`
	CreatedAt string  `json:"created_at"`
	Status    *string `json:"status"`
	Href      string  `json:"href"`
}

type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Type   string `json:"type"`
}
