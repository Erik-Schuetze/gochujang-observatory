package gochujang

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxJSONBytes     = 8 << 20
	maxErrorBytes    = 64 << 10
	MaxArtifactBytes = 50 << 20
)

var idPattern = regexp.MustCompile(`^(S|OBS|Q|T|P|REV|SUP|EXP|RUN|EP|ART|N|A)-[a-f0-9]{16}$`)

type Client struct {
	base    *url.URL
	token   string
	http    *http.Client
	version string
}

type Options struct {
	BaseURL *url.URL
	Token   string
	Timeout time.Duration
	Version string
}

func New(opts Options) (*Client, error) {
	if opts.BaseURL == nil {
		return nil, errors.New("gochujang: base URL is required")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 6 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
	}
	return &Client{
		base:    opts.BaseURL,
		token:   opts.Token,
		version: opts.Version,
		http: &http.Client{
			Transport: transport,
			Timeout:   opts.Timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// APIError is a structured error returned by Gochujang's API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("gochujang api: HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("gochujang api: HTTP %d %s: %s", e.Status, e.Code, e.Message)
}

func IsNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func IsAuthError(err error) bool {
	var e *APIError
	return errors.As(err, &e) && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden)
}

func IsUnavailable(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusServiceUnavailable
}

// OfflineError means the observatory could not reach the API at all.
type OfflineError struct{ Err error }

func (e *OfflineError) Error() string { return "gochujang api unreachable: " + e.Err.Error() }
func (e *OfflineError) Unwrap() error { return e.Err }

// UnavailableError carries the complete health body returned with a 503.
type UnavailableError struct {
	Health Health
	API    APIError
}

func (e *UnavailableError) Error() string { return e.API.Error() }

func (c *Client) do(ctx context.Context, path string, q url.Values, accept, ifNoneMatch string) (*http.Response, error) {
	u := *c.base
	u.Path = strings.TrimRight(c.base.Path, "/") + "/" + strings.TrimLeft(path, "/")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "gochujang-observatory/"+c.version)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &OfflineError{Err: err}
	}
	return resp, nil
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) error {
	resp, err := c.do(ctx, path, q, "application/json", "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes+1))
	if err != nil {
		return &OfflineError{Err: err}
	}
	if len(body) > maxJSONBytes {
		return errors.New("gochujang api: response exceeded size limit")
	}

	if resp.StatusCode == http.StatusNotModified {
		return &APIError{Status: resp.StatusCode, Code: "not_modified", Message: "not modified"}
	}
	if resp.StatusCode >= 400 {
		return decodeAPIError(resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return fmt.Errorf("gochujang api: unexpected content type %q", ct)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("gochujang api: malformed JSON: %w", err)
	}
	return nil
}

func decodeAPIError(status int, body []byte) error {
	if len(body) > maxErrorBytes {
		body = body[:maxErrorBytes]
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Message != "" {
		env.Error.Status = status
		return &env.Error
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{Status: status, Code: "http_error", Message: msg}
}

func getList[T any](c *Client, ctx context.Context, path string, q url.Values) (Page[T], error) {
	var page Page[T]
	err := c.getJSON(ctx, path, q, &page)
	return page, err
}

func validID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid record id")
	}
	return nil
}

func ValidID(id string) bool { return idPattern.MatchString(id) }

// ---------------------------------------------------------------- health/status

func (c *Client) Health(ctx context.Context) (Health, error) {
	resp, err := c.do(ctx, "health", nil, "application/json", "")
	if err != nil {
		return Health{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes+1))
	if err != nil {
		return Health{}, &OfflineError{Err: err}
	}
	var h Health
	if len(body) > 0 {
		if err := json.Unmarshal(body, &h); err != nil {
			return Health{}, fmt.Errorf("gochujang api: malformed health response: %w", err)
		}
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return h, &UnavailableError{Health: h, API: APIError{Status: resp.StatusCode, Code: "database_unavailable", Message: "database unavailable"}}
	}
	if resp.StatusCode >= 400 {
		return h, decodeAPIError(resp.StatusCode, body)
	}
	return h, nil
}

func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	var v Capabilities
	return v, c.getJSON(ctx, "capabilities", nil, &v)
}

func (c *Client) Status(ctx context.Context) (StatusEnvelope, error) {
	var v StatusEnvelope
	return v, c.getJSON(ctx, "status", nil, &v)
}

// Sync fetches the additive standalone replication metadata. The API may
// return the object directly or wrapped in {"object":"sync","sync":{...}};
// both shapes are accepted. Live-mode APIs may not serve the endpoint at all.
func (c *Client) Sync(ctx context.Context) (Sync, error) {
	var raw json.RawMessage
	if err := c.getJSON(ctx, "sync", nil, &raw); err != nil {
		return Sync{}, err
	}
	var wrapper struct {
		Sync *Sync `json:"sync"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Sync != nil {
		return *wrapper.Sync, nil
	}
	var v Sync
	if err := json.Unmarshal(raw, &v); err != nil {
		return Sync{}, fmt.Errorf("gochujang api: malformed sync response: %w", err)
	}
	return v, nil
}

func (c *Client) Current(ctx context.Context) (Current, error) {
	var v Current
	return v, c.getJSON(ctx, "current", nil, &v)
}

func (c *Client) Metrics(ctx context.Context) (Metrics, error) {
	var v Metrics
	return v, c.getJSON(ctx, "metrics", nil, &v)
}

func (c *Client) SelfModel(ctx context.Context) (SelfModel, error) {
	var v SelfModel
	return v, c.getJSON(ctx, "self-model", nil, &v)
}

func (c *Client) Memory(ctx context.Context) (Memory, error) {
	var v Memory
	return v, c.getJSON(ctx, "memory", nil, &v)
}

func (c *Client) Skills(ctx context.Context) (Skills, error) {
	var v Skills
	return v, c.getJSON(ctx, "skills", nil, &v)
}

func (c *Client) MemorySearch(ctx context.Context, query string, kinds []string, limit int) (MemorySearch, error) {
	q := url.Values{}
	q.Set("q", query)
	if len(kinds) > 0 {
		q.Set("kinds", strings.Join(kinds, ","))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var v MemorySearch
	return v, c.getJSON(ctx, "memory/search", q, &v)
}

// ------------------------------------------------------------------- list types

type ListOptions struct {
	Limit  int
	Offset int
	Order  string
	Since  string
	Until  string
}

func (o ListOptions) values(q url.Values) {
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		q.Set("offset", strconv.Itoa(o.Offset))
	}
	if o.Order != "" {
		q.Set("order", o.Order)
	}
	if o.Since != "" {
		q.Set("since", o.Since)
	}
	if o.Until != "" {
		q.Set("until", o.Until)
	}
}

func set(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}

func setBool(q url.Values, key string, value *bool) {
	if value != nil {
		if *value {
			q.Set(key, "true")
		} else {
			q.Set(key, "false")
		}
	}
}

type SessionQuery struct {
	ListOptions
	Status     string
	Mode       string
	Trigger    string
	Provenance string
	ID         string
}

func (o SessionQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "status", o.Status)
	set(q, "mode", o.Mode)
	set(q, "trigger", o.Trigger)
	set(q, "provenance", o.Provenance)
	set(q, "id", o.ID)
	return q
}

type ActivityQuery struct {
	ListOptions
	SessionID   string
	Phase       string
	Kind        string
	Status      string
	N           int
	IncludeMock *bool
}

func (o ActivityQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "phase", o.Phase)
	set(q, "kind", o.Kind)
	set(q, "status", o.Status)
	if o.N > 0 {
		q.Set("n", strconv.Itoa(o.N))
	}
	setBool(q, "include_mock", o.IncludeMock)
	return q
}

type ObservationQuery struct {
	ListOptions
	SessionID        string
	World            string
	Action           string
	Trust            string
	Source           string
	RequestedURL     string
	FinalURL         string
	Domain           string
	Provenance       string
	Heldout          *bool
	IncludeMock      *bool
	IncludeSynthetic *bool
	Q                string
}

func (o ObservationQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "world", o.World)
	set(q, "action", o.Action)
	set(q, "trust", o.Trust)
	set(q, "source", o.Source)
	set(q, "requested_url", o.RequestedURL)
	set(q, "final_url", o.FinalURL)
	set(q, "domain", o.Domain)
	set(q, "provenance", o.Provenance)
	setBool(q, "heldout", o.Heldout)
	setBool(q, "include_mock", o.IncludeMock)
	setBool(q, "include_synthetic", o.IncludeSynthetic)
	set(q, "q", o.Q)
	return q
}

type QuestionQuery struct {
	ListOptions
	SessionID   string
	Kind        string
	Status      string
	ParentID    string
	MissionLink string
	IncludeMock *bool
	Q           string
}

func (o QuestionQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "kind", o.Kind)
	set(q, "status", o.Status)
	set(q, "parent_id", o.ParentID)
	set(q, "mission_link", o.MissionLink)
	setBool(q, "include_mock", o.IncludeMock)
	set(q, "q", o.Q)
	return q
}

type TheoryQuery struct {
	ListOptions
	SessionID  string
	QuestionID string
	Kind       string
	ModelKind  string
	Supersedes string
	Q          string
}

func (o TheoryQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "question_id", o.QuestionID)
	set(q, "kind", o.Kind)
	set(q, "model_kind", o.ModelKind)
	set(q, "supersedes", o.Supersedes)
	set(q, "q", o.Q)
	return q
}

type PredictionQuery struct {
	ListOptions
	SessionID   string
	TheoryID    string
	QuestionID  string
	ErrorKind   string
	Resolved    *bool
	Heldout     *bool
	IncludeMock *bool
}

func (o PredictionQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "theory_id", o.TheoryID)
	set(q, "question_id", o.QuestionID)
	set(q, "error_kind", o.ErrorKind)
	setBool(q, "resolved", o.Resolved)
	setBool(q, "heldout", o.Heldout)
	setBool(q, "include_mock", o.IncludeMock)
	return q
}

type RevisionQuery struct {
	ListOptions
	SessionID string
	TheoryID  string
}

func (o RevisionQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "theory_id", o.TheoryID)
	return q
}

type SurpriseQuery struct {
	ListOptions
	SessionID      string
	PredictionID   string
	Classification string
}

func (o SurpriseQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "prediction_id", o.PredictionID)
	set(q, "classification", o.Classification)
	return q
}

type ExperimentQuery struct {
	ListOptions
	SessionID    string
	QuestionID   string
	TheoryID     string
	PredictionID string
	Mode         string
	Status       string
	IncludeMock  *bool
}

func (o ExperimentQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "question_id", o.QuestionID)
	set(q, "theory_id", o.TheoryID)
	set(q, "prediction_id", o.PredictionID)
	set(q, "mode", o.Mode)
	set(q, "status", o.Status)
	setBool(q, "include_mock", o.IncludeMock)
	return q
}

type RunQuery struct {
	ListOptions
	ExperimentID string
	Status       string
	ExitCode     *int
	Seed         *int64
	IntentKey    string
	IncludeMock  *bool
}

func (o RunQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "experiment_id", o.ExperimentID)
	set(q, "status", o.Status)
	if o.ExitCode != nil {
		q.Set("exit_code", strconv.Itoa(*o.ExitCode))
	}
	if o.Seed != nil {
		q.Set("seed", strconv.FormatInt(*o.Seed, 10))
	}
	set(q, "intent_key", o.IntentKey)
	setBool(q, "include_mock", o.IncludeMock)
	return q
}

type EpisodeQuery struct {
	ListOptions
	SessionID   string
	Outcome     string
	Tag         string
	IncludeMock *bool
	Q           string
}

func (o EpisodeQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "outcome", o.Outcome)
	set(q, "tag", o.Tag)
	setBool(q, "include_mock", o.IncludeMock)
	set(q, "q", o.Q)
	return q
}

type NoteQuery struct {
	ListOptions
	SessionID   string
	IncludeMock *bool
	Q           string
}

func (o NoteQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	setBool(q, "include_mock", o.IncludeMock)
	set(q, "q", o.Q)
	return q
}

type ArtifactQuery struct {
	ListOptions
	SessionID   string
	Kind        string
	Name        string
	IncludeMock *bool
}

func (o ArtifactQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "kind", o.Kind)
	set(q, "name", o.Name)
	setBool(q, "include_mock", o.IncludeMock)
	return q
}

// SourceQuery scopes the /v1/sources aggregation. The flags are explicit so
// archival callers can restore mock and synthetic observations.
type SourceQuery struct {
	IncludeMock      bool
	IncludeSynthetic bool
	Raw              bool
	Limit            int
}

func (o SourceQuery) Values() url.Values {
	q := url.Values{}
	if o.IncludeMock {
		q.Set("include_mock", "true")
	}
	if o.IncludeSynthetic {
		q.Set("include_synthetic", "true")
	}
	if o.Raw {
		q.Set("raw", "true")
	}
	if o.Limit > 0 {
		q.Set("limit", strconv.Itoa(o.Limit))
	}
	return q
}

type RetrievalQuery struct {
	ListOptions
	SessionID string
	Query     string
}

func (o RetrievalQuery) Values() url.Values {
	q := url.Values{}
	o.values(q)
	set(q, "session_id", o.SessionID)
	set(q, "query", o.Query)
	return q
}

// ------------------------------------------------------------------- methods

func (c *Client) Sessions(ctx context.Context, o SessionQuery) (Page[Session], error) {
	return getList[Session](c, ctx, "sessions", o.Values())
}

func (c *Client) Session(ctx context.Context, id string) (Session, error) {
	var v Session
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "sessions/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Activity(ctx context.Context, o ActivityQuery) (Page[Step], error) {
	return getList[Step](c, ctx, "activity", o.Values())
}

func (c *Client) Step(ctx context.Context, id int64) (Step, error) {
	var v Step
	if id <= 0 {
		return v, errors.New("invalid step id")
	}
	return v, c.getJSON(ctx, "steps/"+strconv.FormatInt(id, 10), nil, &v)
}

func (c *Client) Observations(ctx context.Context, o ObservationQuery) (Page[Observation], error) {
	return getList[Observation](c, ctx, "observations", o.Values())
}

func (c *Client) Observation(ctx context.Context, id string) (Observation, error) {
	var v Observation
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "observations/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Questions(ctx context.Context, o QuestionQuery) (Page[Question], error) {
	return getList[Question](c, ctx, "questions", o.Values())
}

func (c *Client) Question(ctx context.Context, id string) (Question, error) {
	var v Question
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "questions/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Thread(ctx context.Context, id string) (Thread, error) {
	var v Thread
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "questions/"+url.PathEscape(id)+"/thread", nil, &v)
}

func (c *Client) Threads(ctx context.Context, o ListOptions) (Page[ThreadSummary], error) {
	q := url.Values{}
	o.values(q)
	return getList[ThreadSummary](c, ctx, "threads", q)
}

// Sources fetches the read-only observation-provenance aggregate. An older API
// that does not serve the endpoint returns 404; callers treat that as dormant.
func (c *Client) Sources(ctx context.Context, o SourceQuery) (SourceBreakdown, error) {
	var v SourceBreakdown
	return v, c.getJSON(ctx, "sources", o.Values(), &v)
}

func (c *Client) Theories(ctx context.Context, o TheoryQuery) (Page[Theory], error) {
	return getList[Theory](c, ctx, "theories", o.Values())
}

func (c *Client) Theory(ctx context.Context, id string) (Theory, error) {
	var v Theory
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "theories/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Predictions(ctx context.Context, o PredictionQuery) (Page[Prediction], error) {
	return getList[Prediction](c, ctx, "predictions", o.Values())
}

func (c *Client) Prediction(ctx context.Context, id string) (Prediction, error) {
	var v Prediction
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "predictions/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Revisions(ctx context.Context, o RevisionQuery) (Page[Revision], error) {
	return getList[Revision](c, ctx, "revisions", o.Values())
}

func (c *Client) Revision(ctx context.Context, id string) (Revision, error) {
	var v Revision
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "revisions/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Surprises(ctx context.Context, o SurpriseQuery) (Page[Surprise], error) {
	return getList[Surprise](c, ctx, "surprises", o.Values())
}

func (c *Client) Surprise(ctx context.Context, id string) (Surprise, error) {
	var v Surprise
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "surprises/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Experiments(ctx context.Context, o ExperimentQuery) (Page[Experiment], error) {
	return getList[Experiment](c, ctx, "experiments", o.Values())
}

func (c *Client) Experiment(ctx context.Context, id string) (Experiment, error) {
	var v Experiment
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "experiments/"+url.PathEscape(id), nil, &v)
}

func (c *Client) ExperimentRuns(ctx context.Context, o RunQuery) (Page[ExperimentRun], error) {
	return getList[ExperimentRun](c, ctx, "experiment-runs", o.Values())
}

func (c *Client) ExperimentRun(ctx context.Context, id string) (ExperimentRun, error) {
	var v ExperimentRun
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "experiment-runs/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Episodes(ctx context.Context, o EpisodeQuery) (Page[Episode], error) {
	return getList[Episode](c, ctx, "episodes", o.Values())
}

func (c *Client) Episode(ctx context.Context, id string) (Episode, error) {
	var v Episode
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "episodes/"+url.PathEscape(id), nil, &v)
}

func (c *Client) Notes(ctx context.Context, o NoteQuery) (Page[Note], error) {
	return getList[Note](c, ctx, "notes", o.Values())
}

func (c *Client) Note(ctx context.Context, id string) (Note, error) {
	var v Note
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "notes/"+url.PathEscape(id), nil, &v)
}

func (c *Client) RetrievalLog(ctx context.Context, o RetrievalQuery) (Page[RetrievalEntry], error) {
	return getList[RetrievalEntry](c, ctx, "retrieval-log", o.Values())
}

func (c *Client) Artifacts(ctx context.Context, o ArtifactQuery) (Page[Artifact], error) {
	return getList[Artifact](c, ctx, "artifacts", o.Values())
}

func (c *Client) Artifact(ctx context.Context, id string) (Artifact, error) {
	var v Artifact
	if err := validID(id); err != nil {
		return v, err
	}
	return v, c.getJSON(ctx, "artifacts/"+url.PathEscape(id), nil, &v)
}

// ArtifactContent opens the confined artifact stream. The caller must close the
// body and must cap/how it copies the bytes.
func (c *Client) ArtifactContent(ctx context.Context, id, ifNoneMatch string) (*http.Response, error) {
	if err := validID(id); err != nil {
		return nil, err
	}
	return c.do(ctx, "artifacts/"+url.PathEscape(id)+"/content", nil, "*/*", ifNoneMatch)
}
