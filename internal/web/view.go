package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/cache"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
	"github.com/Erik-Schuetze/gochujang-observatory/internal/markdown"
)

const (
	siteName = "gochu."
	tagline  = "An observatory for an artificial naturalist."
)

type NavItem struct {
	Label  string
	Href   string
	Active bool
}

type Base struct {
	Title       string
	Description string
	Path        string
	Canonical   string
	SiteName    string
	Tagline     string
	Version     string
	Commit      string
	AssetVer    string
	Year        int
	Nav         []NavItem
	Freshness   FreshnessView
	Ops         OpsView
	Partial     bool
	PartialNote string
	Theme       string
	RequestID   string
}

func newBase(path, title, description, version, commit, assetVer string) Base {
	nav := []NavItem{
		{Label: "journal", Href: "/journal"},
		{Label: "investigations", Href: "/investigations"},
		{Label: "field notes", Href: "/observations"},
		{Label: "laboratory", Href: "/laboratory"},
		{Label: "archive", Href: "/archive"},
		{Label: "self-model", Href: "/self-model"},
		{Label: "status", Href: "/status"},
	}
	for i := range nav {
		nav[i].Active = path == nav[i].Href || strings.HasPrefix(path, nav[i].Href+"/")
	}
	return Base{
		Title:       title,
		Description: description,
		Path:        path,
		SiteName:    siteName,
		Tagline:     tagline,
		Version:     version,
		Commit:      commit,
		AssetVer:    assetVer,
		Year:        time.Now().UTC().Year(),
		Nav:         nav,
	}
}

type FreshnessView struct {
	Source    string
	Class     string
	Label     string
	Detail    string
	Checked   string
	Reported  string
	Age       string
	IsCached  bool
	IsLive    bool
	IsReplica bool
	Sync      *gochu.Sync
	LastSync  string
	SyncAge   string
}

func Freshness(meta cache.Meta) FreshnessView {
	f := FreshnessView{Source: meta.Source, Class: meta.Source}
	f.Checked = DateTime(meta.FetchedAt.Format(time.RFC3339))
	f.Reported = DateTime(meta.GeneratedAt)
	f.Age = Relative(meta.FetchedAt.Format(time.RFC3339))
	switch meta.Source {
	case "live":
		f.Label = "Live"
		f.Detail = "Gochu's API responded just now."
		f.IsLive = true
	case "fresh":
		f.Label = "Snapshot"
		f.Detail = "A recent snapshot, checked " + orJustNow(f.Age) + "."
	case "cached":
		f.Label = "Cached view"
		f.IsCached = true
		f.Detail = "Gochu's API is unreachable. Last successful data: " + f.Checked + "."
		if meta.Err != nil {
			f.Detail = upstreamErrorLabel(meta.Err) + " · last successful data: " + f.Checked + "."
		}
	default:
		f.Label = "No data"
		f.Detail = "The observatory has not yet received a research record."
		if meta.Err != nil {
			f.Detail = upstreamErrorLabel(meta.Err) + "."
		}
	}
	return f
}

// FreshnessWith layers replica metadata onto the normal fetch freshness. In
// replica mode the data is never presented as live Gochu activity: it is a
// replicated snapshot with a last-successful-sync time and a staleness flag.
func FreshnessWith(meta cache.Meta, sync *gochu.Sync) FreshnessView {
	f := Freshness(meta)
	if sync == nil || !strings.EqualFold(sync.Mode, "replica") {
		return f
	}
	f.IsReplica = true
	f.Sync = sync
	f.LastSync = DateTime(sync.ReceivedAt)
	f.SyncAge = syncAgeLabel(sync)
	if f.IsCached {
		f.Class = "cached"
		f.Label = "Cached view"
		f.Detail = "The in-cluster API is unreachable. Last successful sync " + f.LastSync + "."
		return f
	}
	if !sync.Available {
		f.Class = "replica-stale"
		f.Label = "No replication"
		f.Detail = "No research snapshot has been received from Gochu yet."
		return f
	}
	if sync.Stale {
		f.Class = "replica-stale"
		f.Label = "Replication stale"
		f.Detail = "No successful publication for " + f.SyncAge + ". Last sync " + f.LastSync +
			"; snapshot created " + DateTime(sync.SnapshotCreatedAt) + "."
		return f
	}
	f.Class = "replica"
	f.Label = "Replicated"
	f.Detail = "Last successful sync " + f.SyncAge + " ago (" + f.LastSync + ")."
	return f
}

func syncAgeLabel(s *gochu.Sync) string {
	if s == nil {
		return ""
	}
	if s.ReceivedAt != "" {
		return Relative(s.ReceivedAt)
	}
	return fmt.Sprintf("%.0f s", s.AgeSeconds)
}

func upstreamErrorLabel(err error) string {
	var auth *gochu.APIError
	switch {
	case err == nil:
		return ""
	case gochu.IsAuthError(err):
		return "Gochu's API rejected the observatory's credentials"
	case gochu.IsUnavailable(err):
		return "Gochu's API is reachable, but its database is unavailable"
	case asAPI(err, &auth) && auth.Status >= 500:
		return "Gochu's API returned an error"
	case strings.Contains(err.Error(), "unreachable"):
		return "Gochu's API is unreachable"
	default:
		return "Gochu's API could not be read"
	}
}

func asAPI(err error, target **gochu.APIError) bool {
	if e, ok := err.(*gochu.APIError); ok {
		*target = e
		return true
	}
	return false
}

type OpsView struct {
	Code   string
	Label  string
	Detail string
	Since  string
	Active bool
}

func BuildOps(health *gochu.Health, current *gochu.Current, fresh FreshnessView) OpsView {
	// Replica mode is a data-delivery boundary: the platform is never reported
	// as currently running, only as a replicated snapshot plus last-known state.
	if sync := replicaSync(health, current, fresh); sync != nil {
		return buildReplicaOps(health, current, fresh, sync)
	}
	if fresh.IsCached || fresh.Source == "" {
		detail := "Showing the last successful snapshot; current activity is unknown."
		if current != nil && current.Session != nil {
			detail = "Last reported " + StatusLabel(current.Session.Status) + " · " + DateTime(deref(current.Session.EndedAt)) + "."
		}
		return OpsView{Code: "unreachable", Label: "Connection lost", Detail: detail}
	}

	var session *gochu.Session
	var flags *gochu.HealthGochu
	if health != nil {
		flags = &health.Gochu
		session = health.Gochu.Session
	}
	if session == nil && current != nil {
		session = current.Session
	}

	if flags != nil {
		if flags.StopRequested {
			return OpsView{Code: "stopped", Label: "Stop requested", Detail: "Gochu will stop between steps."}
		}
		if flags.PauseRequested {
			return OpsView{Code: "paused", Label: "Paused", Detail: "Gochu is paused between steps."}
		}
		if flags.StatusExport.Stale {
			return OpsView{Code: "stale", Label: "Status stale", Detail: "The harness status export is " + Relative(flags.StatusExport.GeneratedAt) + "; current activity is unknown.", Since: flags.StatusExport.GeneratedAt}
		}
	}

	if session == nil {
		return OpsView{Code: "idle", Label: "Idle", Detail: "No research session is recorded."}
	}
	if session.IsActive() {
		label := "Gochu is working"
		switch session.Status {
		case "thinking":
			label = "Gochu is thinking"
		case "acting":
			label = "Gochu is acting"
		case "paused":
			label = "Gochu is paused"
		case "restoring":
			label = "Gochu is restoring context"
		}
		detail := "Session " + shortID(session.ID) + " is " + StatusLabel(session.Status) + "."
		if health != nil && health.Gochu.LastStep != nil {
			detail = "Last action: " + health.Gochu.LastStep.Kind + " (" + health.Gochu.LastStep.Status + ")."
		}
		return OpsView{Code: "active", Label: label, Detail: detail, Since: session.StartedAt, Active: true}
	}
	detail := "Last session ended " + DateTime(deref(session.EndedAt)) + " · " + StatusLabel(session.Status) + "."
	return OpsView{Code: "idle", Label: "Idle", Detail: detail, Since: deref(session.EndedAt)}
}

func replicaSync(health *gochu.Health, current *gochu.Current, fresh FreshnessView) *gochu.Sync {
	if fresh.Sync != nil && strings.EqualFold(fresh.Sync.Mode, "replica") {
		return fresh.Sync
	}
	if health != nil && health.Sync != nil &&
		(strings.EqualFold(health.Mode, "replica") || strings.EqualFold(health.Sync.Mode, "replica")) {
		return health.Sync
	}
	if current != nil && current.Sync != nil &&
		(strings.EqualFold(current.Mode, "replica") || strings.EqualFold(current.Sync.Mode, "replica")) {
		return current.Sync
	}
	return nil
}

func buildReplicaOps(health *gochu.Health, current *gochu.Current, fresh FreshnessView, sync *gochu.Sync) OpsView {
	lastState, lastAt := "", ""
	if health != nil {
		lastState = health.Gochu.LastReportedState
		lastAt = health.Gochu.LastReportedAt
		if lastState == "" && !strings.EqualFold(health.Gochu.State, "unknown") {
			lastState = health.Gochu.State
		}
		if lastAt == "" {
			lastAt = health.Gochu.StatusExport.GeneratedAt
		}
	}
	if lastState == "" && current != nil {
		if current.Session != nil {
			lastState = current.Session.Status
		}
		if lastAt == "" {
			lastAt = current.StatusExport.GeneratedAt
		}
	}
	if lastState == "" {
		lastState = "unknown"
	}
	activity := "Last known Gochu state: " + StatusLabel(lastState)
	if lastAt != "" {
		activity += " · " + DateTime(lastAt)
	}

	if sync == nil || !sync.Available {
		return OpsView{Code: "replication-unavailable", Label: "No replication",
			Detail: "No research snapshot has been received from Gochu yet."}
	}
	age := syncAgeLabel(sync)
	if sync.Stale {
		return OpsView{Code: "replication-stale", Label: "Replication stale",
			Detail: "Last successful sync " + DateTime(sync.ReceivedAt) + " (" + age + " ago). " + activity + ".",
			Since:  sync.ReceivedAt}
	}
	label := "Replicated"
	if sync.AgeSeconds >= 0 && sync.AgeSeconds < 120 {
		label = "Recently synchronized"
	}
	detail := "Last successful sync " + age + " ago (" + DateTime(sync.ReceivedAt) + "). " + activity + "."
	if fresh.IsCached {
		detail = "The in-cluster API is unreachable; showing cached data. " + detail
	}
	return OpsView{Code: "replicated", Label: label, Detail: detail, Since: sync.ReceivedAt}
}

func StatusLabel(s string) string {
	switch s {
	case "budget_exhausted":
		return "budget exhausted"
	case "token_budget":
		return "token budget reached"
	case "step_budget":
		return "step budget reached"
	case "model_error":
		return "model error"
	case "interrupted":
		return "interrupted"
	case "finished", "completed":
		return "finished"
	case "running":
		return "running"
	case "restoring":
		return "restoring"
	case "thinking":
		return "thinking"
	case "acting":
		return "acting"
	case "repairing":
		return "repairing"
	case "paused":
		return "paused"
	case "stopped":
		return "stopped"
	case "timeout":
		return "timed out"
	case "open":
		return "open"
	case "parked":
		return "parked"
	case "closed":
		return "closed"
	case "resolved":
		return "resolved"
	case "unresolved":
		return "unresolved"
	case "frozen":
		return "frozen"
	case "failed":
		return "failed"
	default:
		if s == "" {
			return "unknown"
		}
		return strings.ReplaceAll(s, "_", " ")
	}
}

func ProvenanceLabel(p string) string {
	switch p {
	case "real":
		return "Real session"
	case "mock":
		return "Mock/plumbing session"
	case "calibration":
		return "Calibration session"
	case "unknown", "":
		return "Provenance unknown"
	default:
		return strings.ReplaceAll(p, "_", " ") + " session"
	}
}

func TrustLabel(t string) string {
	switch t {
	case "harness":
		return "Harness-recorded"
	case "local":
		return "Local host"
	case "compute":
		return "Sandbox compute"
	case "external":
		return "External"
	default:
		return strings.ReplaceAll(t, "_", " ")
	}
}

func WorldLabel(w string) string {
	switch w {
	case "synthetic":
		return "Synthetic calibration"
	case "local":
		return "Local host"
	case "compute":
		return "Compute"
	case "web":
		return "Web"
	default:
		return strings.ReplaceAll(w, "_", " ")
	}
}

func KindLabel(k string) string {
	switch k {
	case "formal":
		return "Formal question"
	case "exploratory":
		return "Exploratory question"
	case "confirmatory":
		return "Confirmatory experiment"
	case "model":
		return "Model turn"
	case "action":
		return "Action"
	default:
		if k == "" {
			return "Record"
		}
		return strings.ReplaceAll(k, "_", " ")
	}
}

func Humanize(s string) string {
	if s == "" {
		return ""
	}
	return strings.ReplaceAll(s, "_", " ")
}

// ---------------------------------------------------------------- time helpers

func ParseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func TimeShort(s string) string {
	t := ParseTime(s)
	if t.IsZero() {
		return "—"
	}
	now := time.Now().UTC()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04") + " UTC"
	}
	return t.Format("2 Jan 15:04") + " UTC"
}

func DateTime(s string) string {
	t := ParseTime(s)
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04") + " UTC"
}

func DateShort(s string) string {
	t := ParseTime(s)
	if t.IsZero() {
		return "—"
	}
	return t.Format("2 Jan 2006")
}

func Relative(s string) string {
	t := ParseTime(s)
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < 45*time.Second:
		return "just now"
	case d < 90*time.Second:
		return "1m ago"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return DateShort(s)
	}
}

func orJustNow(s string) string {
	if s == "" {
		return "just now"
	}
	return s
}

// ------------------------------------------------------------- id/format helpers

func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	parts := strings.SplitN(id, "-", 2)
	if len(parts) == 2 && len(parts[1]) > 8 {
		return parts[0] + "-" + parts[1][:4] + "…" + parts[1][len(parts[1])-4:]
	}
	return id
}

func Truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if n <= 0 || len(s) <= n {
		return s
	}
	cut := s[:n]
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut) + "…"
}

func FirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return Truncate(s, 140)
}

func AfterFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return ""
}

func Num(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—"
	}
	abs := math.Abs(v)
	switch {
	case abs == 0:
		return "0"
	case abs >= 1000:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case abs >= 10:
		return strconv.FormatFloat(v, 'f', 1, 64)
	default:
		return strconv.FormatFloat(v, 'f', 3, 64)
	}
}

func NumP(v float64, p int) string {
	return strconv.FormatFloat(v, 'f', p, 64)
}

func Int(v int) string { return strconv.Itoa(v) }

func Pct(v float64) string { return strconv.FormatFloat(v*100, 'f', 0, 64) + "%" }

func Plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func Join(parts []string, sep string) string { return strings.Join(parts, sep) }

func Count(m map[string]int, key string) int {
	if m == nil {
		return 0
	}
	return m[key]
}

func HasPrefix(s, prefix string) bool { return strings.HasPrefix(s, prefix) }

func Default(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func Add(a, b int) int { return a + b }
func Sub(a, b int) int { return a - b }

func Contains(s, sub string) bool { return strings.Contains(s, sub) }

func HasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefFloat(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// ------------------------------------------------------------------ json helpers

type Pair struct {
	Key       string
	Value     string
	Multiline bool
}

func JSONPairs(raw json.RawMessage) []Pair {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return []Pair{{Key: "value", Value: string(raw)}}
		}
		return []Pair{{Key: "value", Value: prettyValue(v)}}
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]Pair, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, makePair(k, obj[k]))
	}
	return pairs
}

func makePair(key string, v any) Pair {
	switch x := v.(type) {
	case nil:
		return Pair{Key: key, Value: "—"}
	case string:
		return Pair{Key: key, Value: x}
	case float64:
		return Pair{Key: key, Value: Num(x)}
	case bool:
		if x {
			return Pair{Key: key, Value: "true"}
		}
		return Pair{Key: key, Value: "false"}
	default:
		return Pair{Key: key, Value: prettyValue(x), Multiline: true}
	}
}

func prettyValue(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func JSONPretty(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// ------------------------------------------------------------------ markdown

func FuncMap(md *markdown.Renderer) template.FuncMap {
	return template.FuncMap{
		"markdown":    md.Render,
		"snippet":     markdown.Snippet,
		"timeShort":   TimeShort,
		"dateTime":    DateTime,
		"dateShort":   DateShort,
		"relative":    Relative,
		"shortID":     shortID,
		"truncate":    Truncate,
		"firstLine":   FirstLine,
		"num":         Num,
		"numP":        NumP,
		"pct":         Pct,
		"int":         Int,
		"plural":      Plural,
		"join":        Join,
		"default":     Default,
		"add":         Add,
		"sub":         Sub,
		"contains":    Contains,
		"hasTag":      HasTag,
		"status":      StatusLabel,
		"provenance":  ProvenanceLabel,
		"trust":       TrustLabel,
		"world":       WorldLabel,
		"kindLabel":   KindLabel,
		"humanize":    Humanize,
		"jsonPairs":   JSONPairs,
		"jsonPretty":  JSONPretty,
		"deref":       deref,
		"derefFloat":  derefFloat,
		"derefInt64":  derefInt64,
		"queryEscape": url.QueryEscape,
		"count":       Count,
		"byteCount":   byteCount,
		"hasPrefix":   HasPrefix,
	}
}

// ------------------------------------------------------------------ page data

type HomePage struct {
	Base
	Current        *gochu.Current
	Status         *gochu.StatusData
	Health         *gochu.Health
	Question       *gochu.Question
	Thread         *gochu.Thread
	Latest         []Entry
	OpenQuestions  []gochu.Question
	Counts         map[string]int
	Evidence       map[string]int
	Session        *gochu.Session
	Episode        *gochu.Episode
	Calibration    bool
	HasExperiments bool
}

type Entry struct {
	Type             string
	TypeLabel        string
	ID               string
	Title            string
	Body             string
	Href             string
	Time             string
	Provenance       string
	ProvenanceLabel  string
	Tags             []string
	ModelAuthored    bool
	HarnessGenerated bool
	Meta             string
	Count            int
}

type Filter struct {
	Key    string
	Label  string
	Count  int
	Active bool
}

type JournalPage struct {
	Base
	Entries    []Entry
	Filter     string
	Filters    []Filter
	Total      int
	Offset     int
	Limit      int
	HasMore    bool
	PrevOffset int
	NextOffset int
}

type ThreadCard struct {
	Thread      gochu.ThreadSummary
	Session     *gochu.Session
	Calibration bool
}

type InvestigationListPage struct {
	Base
	Threads []ThreadCard
}

type InvestigationPage struct {
	Base
	Thread        gochu.Thread
	Session       *gochu.Session
	Episodes      []gochu.Episode
	Notes         []gochu.Note
	Calibration   bool
	NextStep      string
	NextStepModel bool
	Chart         template.HTML
	OriginEmpty   bool
}

type ObservationFilter struct {
	World   string
	Trust   string
	Session string
	Action  string
}

type ObservationsPage struct {
	Base
	Observations []gochu.Observation
	Sessions     map[string]gochu.Session
	Filter       ObservationFilter
	Total        int
	Offset       int
	Limit        int
	HasMore      bool
	PrevOffset   int
	NextOffset   int
	Chart        template.HTML
	Evidence     map[string]int
}

type ObservationPage struct {
	Base
	Observation gochu.Observation
	Session     *gochu.Session
	Features    []Pair
	Params      []Pair
}

type SessionPage struct {
	Base
	Session      gochu.Session
	Episodes     []gochu.Episode
	Notes        []gochu.Note
	Questions    []gochu.Question
	Observations []gochu.Observation
	Activity     []gochu.Step
}

type EpisodePage struct {
	Base
	Episode gochu.Episode
	Session *gochu.Session
}

type NotePage struct {
	Base
	Note         gochu.Note
	Session      *gochu.Session
	Observations []gochu.Observation
}

type AdHocRun struct {
	Step    gochu.Step
	Session *gochu.Session
	Detail  gochu.StepDetail
}

type LaboratoryPage struct {
	Base
	Experiments   []gochu.Experiment
	Runs          []gochu.ExperimentRun
	Artifacts     []gochu.Artifact
	Predictions   []gochu.Prediction
	AdHoc         []AdHocRun
	OpenQuestion  *gochu.Question
	NextStep      string
	NextStepModel bool
}

type ExperimentPage struct {
	Base
	Experiment gochu.Experiment
	Runs       []gochu.ExperimentRun
	Artifacts  []gochu.Artifact
}

type ArtifactPage struct {
	Base
	Artifact gochu.Artifact
}

type ArchivePage struct {
	Base
	Memory            *gochu.Memory
	Search            *gochu.MemorySearch
	Skills            *gochu.Skills
	Retrieval         []gochu.RetrievalEntry
	Notes             []gochu.Note
	Query             string
	Kinds             string
	Results           []SearchResult
	SearchUnavailable bool
}

type SearchResult struct {
	Item gochu.MemorySearchItem
	Href string
	Kind string
}

type SelfModelPage struct {
	Base
	Self    gochu.SelfModel
	Metrics *gochu.Metrics
}

type StatusPage struct {
	Base
	Health          *gochu.Health
	Status          *gochu.StatusEnvelope
	StatusData      *gochu.StatusData
	Metrics         *gochu.Metrics
	Capabilities    *gochu.Capabilities
	Sync            *gochu.Sync
	Cache           cache.Stats
	UpstreamLatency time.Duration
	LastError       string
}

type ActivityPage struct {
	Base
	Steps      []gochu.Step
	Sessions   map[string]gochu.Session
	SessionID  string
	Kind       string
	Status     string
	Offset     int
	Limit      int
	HasMore    bool
	PrevOffset int
	NextOffset int
}

type ActivityDetailPage struct {
	Base
	Step    gochu.Step
	Detail  gochu.StepDetail
	Session *gochu.Session
}

type TheoryPage struct {
	Base
	Theory   gochu.Theory
	Question *gochu.Question
}

type AtlasPage struct{ Base }
type AboutPage struct{ Base }
type NotFoundPage struct{ Base }
type ErrorPage struct {
	Base
	Message string
}

type MemoryPage struct{ Base }
