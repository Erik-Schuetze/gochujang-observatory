package web

// Workshop view shaping: experiments and predictions as accumulated work, and
// content-aware artifact presentation. Nothing here executes recorded code;
// text is highlighted or rendered read-only through the existing sanitizers.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

// ------------------------------------------------------------- laboratory view

// The editorial-notebook and editorial-workshop branches each shaped these
// shared view types to their own pages. The merged type is their union:
// workshop pages read Conclusion/HasConclusion, Run and Prediction/Summary,
// while dossier pages read the pre-formatted run and prediction fields.
type ExperimentView struct {
	Experiment    gochu.Experiment
	Conclusion    string
	HasConclusion bool
	Runs          []RunView
}

type RunView struct {
	Run           gochu.ExperimentRun
	ExperimentID  string
	ExperimentRef string
	ID            string
	Status        string
	ExitCode      string
	Seed          string
	Wall          string
	Metrics       json.RawMessage
}

type PredictionView struct {
	Prediction gochu.Prediction
	Summary    string
	ID         string
	Target     string
	Expected   string
	Tolerance  string
	Resolution string
	Error      string
	Resolved   bool
	Heldout    bool
}

// featuredExperiment picks the experiment the workshop should lead with. A
// recorded conclusion takes precedence; otherwise the most recent experiment is
// still shown, with its missing conclusion stated plainly.
func featuredExperiment(items []gochu.Experiment) *gochu.Experiment {
	if len(items) == 0 {
		return nil
	}
	var best *gochu.Experiment
	for i := range items {
		v := &items[i]
		if v.Conclusion == nil || strings.TrimSpace(*v.Conclusion) == "" {
			continue
		}
		if best == nil || ParseTime(v.CreatedAt).After(ParseTime(best.CreatedAt)) {
			best = v
		}
	}
	if best != nil {
		return best
	}
	best = &items[0]
	for i := range items {
		v := &items[i]
		if ParseTime(v.CreatedAt).After(ParseTime(best.CreatedAt)) {
			best = v
		}
	}
	return best
}

func experimentConclusion(e gochu.Experiment) (string, bool) {
	if e.Conclusion == nil {
		return "", false
	}
	s := strings.TrimSpace(*e.Conclusion)
	return s, s != ""
}

// predictionSummary renders the expected payload as a short human phrase
// instead of raw JSON in the main table.
func predictionSummary(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "—"
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		kind, _ := obj["kind"].(string)
		if v, ok := obj["value"]; ok {
			text := compactValue(v)
			if kind != "" {
				return text + " (" + strings.ReplaceAll(kind, "_", " ") + ")"
			}
			return text
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+compactValue(obj[k]))
		}
		return strings.Join(parts, ", ")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err == nil {
		return compactValue(v)
	}
	return truncatePlain(string(raw), 120)
}

func compactValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "—"
	case string:
		return truncatePlain(x, 80)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case float64:
		return Num(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return truncatePlain(string(b), 80)
	}
}

type CriterionResult struct {
	Name      string
	Metric    string
	Op        string
	Actual    string
	Threshold string
	Pass      bool
}

type ExperimentResultView struct {
	Has      bool
	Criteria []CriterionResult
	Metrics  []Pair
	ExitCode *int
	TimedOut bool
	Extra    []Pair
}

// experimentResultView shapes the harness result object into a readable
// verdict: criteria, metrics and exit facts first, remaining fields as key/value.
func experimentResultView(raw json.RawMessage) ExperimentResultView {
	v := ExperimentResultView{}
	if len(raw) == 0 || string(raw) == "null" {
		return v
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		v.Has = true
		v.Extra = JSONPairs(raw)
		return v
	}
	v.Has = true
	if criteria, ok := obj["criteria"].([]any); ok {
		for _, item := range criteria {
			c, ok := item.(map[string]any)
			if !ok {
				continue
			}
			cr := CriterionResult{}
			cr.Name, _ = c["name"].(string)
			cr.Metric, _ = c["metric"].(string)
			cr.Op, _ = c["op"].(string)
			cr.Actual = cellValue(c["actual"])
			cr.Threshold = cellValue(c["threshold"])
			cr.Pass, _ = c["pass"].(bool)
			v.Criteria = append(v.Criteria, cr)
		}
		delete(obj, "criteria")
	}
	if metrics, ok := obj["metrics"].(map[string]any); ok {
		keys := make([]string, 0, len(metrics))
		for k := range metrics {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v.Metrics = append(v.Metrics, makePair(k, metrics[k]))
		}
		delete(obj, "metrics")
	}
	if code, ok := obj["exit_code"].(float64); ok {
		i := int(code)
		v.ExitCode = &i
		delete(obj, "exit_code")
	}
	if timedOut, ok := obj["timed_out"].(bool); ok {
		v.TimedOut = timedOut
		delete(obj, "timed_out")
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v.Extra = append(v.Extra, makePair(k, obj[k]))
	}
	return v
}

// ------------------------------------------------------------------ artifacts

const (
	artifactFetchLimit   = 512 << 10 // read at most this much for a preview
	artifactDisplayLimit = 48 << 10  // render at most this much text
	artifactMaxRows      = 100
	artifactMaxCols      = 12
	artifactCellLimit    = 160
)

// ArtifactView is the content-aware presentation of one registered artifact.
type ArtifactView struct {
	Artifact gochu.Artifact

	Class       string // image, markdown, code, json, csv, text, binary, unavailable
	Language    string
	ContentType string
	Summary     string
	Bytes       int64
	Inline      bool

	Rendered template.HTML
	Text     string
	Table    *ArtifactTable

	Truncated    bool
	ContentError bool
}

type ArtifactTable struct {
	Headers   []string
	Rows      [][]string
	Truncated bool
}

var artifactCodeLanguages = map[string]string{
	".py":     "python",
	".pyw":    "python",
	".go":     "go",
	".js":     "javascript",
	".mjs":    "javascript",
	".cjs":    "javascript",
	".ts":     "typescript",
	".sh":     "bash",
	".bash":   "bash",
	".zsh":    "bash",
	".rs":     "rust",
	".c":      "c",
	".h":      "c",
	".cc":     "cpp",
	".cpp":    "cpp",
	".hpp":    "cpp",
	".java":   "java",
	".kt":     "kotlin",
	".rb":     "ruby",
	".lua":    "lua",
	".r":      "r",
	".sql":    "sql",
	".toml":   "toml",
	".ini":    "ini",
	".yaml":   "yaml",
	".yml":    "yaml",
	".xml":    "xml",
	".css":    "css",
	".html":   "html",
	".htm":    "html",
	".scss":   "scss",
	".swift":  "swift",
	".scala":  "scala",
	".pl":     "perl",
	".php":    "php",
	".diff":   "diff",
	".patch":  "diff",
	".docker": "docker",
}

func baseContentType(ct string) string {
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

func artifactClass(a gochu.Artifact, contentType string) (string, string) {
	if !a.Retrievable || !a.File.Retrievable {
		return "unavailable", ""
	}
	ct := baseContentType(contentType)
	ext := strings.ToLower(filepath.Ext(a.Name))

	switch {
	case isSafeImage(ct) && a.File.Inline:
		return "image", ""
	case ct == "text/markdown" || ext == ".md" || ext == ".markdown":
		return "markdown", ""
	case ct == "application/json" || ct == "application/ld+json" || ext == ".json":
		return "json", ""
	case ct == "text/csv" || ct == "text/tab-separated-values" || ext == ".csv" || ext == ".tsv":
		return "csv", ""
	}
	if lang, ok := artifactCodeLanguages[ext]; ok {
		return "code", lang
	}
	if strings.HasPrefix(ct, "text/") || ct == "application/x-yaml" || ct == "application/yaml" {
		return "text", ""
	}
	return "binary", ""
}

func isSafeImage(ct string) bool {
	ct = baseContentType(ct)
	switch ct {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		return true
	default:
		return false
	}
}

// artifactView classifies an artifact and, for text-like content, reads a
// bounded preview through the read-only API. Images and binaries are left to
// the existing content proxy.
func (s *Server) artifactView(ctx context.Context, a gochu.Artifact) ArtifactView {
	ct := a.File.ContentType
	class, lang := artifactClass(a, ct)
	v := ArtifactView{
		Artifact:    a,
		Class:       class,
		Language:    lang,
		ContentType: baseContentType(ct),
		Bytes:       a.File.SizeOnDisk,
		Inline:      a.File.Inline,
	}
	if v.Bytes == 0 && a.Size != nil {
		v.Bytes = *a.Size
	}
	switch class {
	case "image":
		v.Summary = "Image preview"
	case "markdown":
		v.Summary = "Markdown document"
	case "code":
		if lang != "" {
			v.Summary = "Source code · " + lang
		} else {
			v.Summary = "Source code"
		}
	case "json":
		v.Summary = "JSON data"
	case "csv":
		v.Summary = "Tabular data"
	case "text":
		v.Summary = "Text record"
	case "binary":
		v.Summary = "File attachment"
	case "unavailable":
		v.Summary = "Metadata only"
	}
	if class == "image" || class == "binary" || class == "unavailable" {
		return v
	}

	resp, err := s.client.ArtifactContent(ctx, a.ID, "")
	if err != nil {
		v.ContentError = true
		return v
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		v.ContentError = true
		return v
	}
	if actual := baseContentType(resp.Header.Get("Content-Type")); actual != "" && ct == "" {
		v.ContentType = actual
		if class, lang := artifactClass(a, actual); class != "unavailable" {
			v.Class, v.Language = class, lang
		}
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, artifactFetchLimit+1))
	if err != nil {
		v.ContentError = true
		return v
	}
	if int64(len(data)) > artifactFetchLimit {
		data = data[:artifactFetchLimit]
		v.Truncated = true
	}
	text := string(data)

	switch v.Class {
	case "markdown":
		text, v.Truncated = capText(text, artifactDisplayLimit, v.Truncated)
		v.Rendered = s.md.Render(text)
	case "code":
		text, v.Truncated = capText(text, artifactDisplayLimit, v.Truncated)
		v.Rendered = highlightCode(s.md.Render, v.Language, text)
	case "json":
		renderJSONArtifact(&v, text)
	case "csv":
		renderCSVArtifact(&v, text)
	case "text":
		text, v.Truncated = capText(text, artifactDisplayLimit, v.Truncated)
		v.Text = text
	}
	return v
}

// capText trims a preview at a rune boundary and reports truncation.
func capText(s string, limit int, already bool) (string, bool) {
	if len(s) <= limit {
		return s, already
	}
	cut := limit
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// highlightCode wraps code in a fenced block long enough that its own fence
// characters cannot terminate it, then uses the sanitized markdown renderer.
func highlightCode(render func(string) template.HTML, lang, code string) template.HTML {
	fence := strings.Repeat("~", 3)
	for {
		if !strings.Contains(code, fence) {
			break
		}
		fence += "~"
	}
	var b strings.Builder
	b.WriteString(fence)
	b.WriteString(lang)
	b.WriteByte('\n')
	b.WriteString(code)
	if !strings.HasSuffix(code, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString(fence)
	return render(b.String())
}

func renderJSONArtifact(v *ArtifactView, text string) {
	var anyValue any
	if err := json.Unmarshal([]byte(text), &anyValue); err != nil {
		// Truncated or non-JSON payload: show it as bounded text.
		v.Class = "text"
		v.Summary = "JSON data (preview)"
		v.Text, v.Truncated = capText(text, artifactDisplayLimit, v.Truncated)
		return
	}
	if tbl := jsonTable(anyValue); tbl != nil {
		v.Table = tbl
		return
	}
	pretty, err := json.MarshalIndent(anyValue, "", "  ")
	if err != nil {
		v.Text = truncatePlain(text, artifactDisplayLimit)
		return
	}
	v.Text, v.Truncated = capText(string(pretty), artifactDisplayLimit, v.Truncated)
}

func jsonTable(v any) *ArtifactTable {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		tbl := &ArtifactTable{Headers: []string{"Field", "Value"}}
		for i, k := range keys {
			if i >= artifactMaxRows {
				tbl.Truncated = true
				break
			}
			tbl.Rows = append(tbl.Rows, []string{k, cellValue(x[k])})
		}
		return tbl
	case []any:
		if len(x) == 0 {
			return &ArtifactTable{Headers: []string{"Value"}, Rows: [][]string{{"—"}}}
		}
		objects := make([]map[string]any, 0, len(x))
		for _, item := range x {
			obj, ok := item.(map[string]any)
			if !ok {
				return nil
			}
			objects = append(objects, obj)
		}
		seen := map[string]bool{}
		for _, obj := range objects {
			for k := range obj {
				seen[k] = true
			}
		}
		headers := make([]string, 0, len(seen))
		for k := range seen {
			headers = append(headers, k)
		}
		sort.Strings(headers)
		if len(headers) > artifactMaxCols {
			headers = headers[:artifactMaxCols]
		}
		tbl := &ArtifactTable{Headers: headers}
		for i, obj := range objects {
			if i >= artifactMaxRows {
				tbl.Truncated = true
				break
			}
			row := make([]string, len(headers))
			for j, h := range headers {
				row[j] = cellValue(obj[h])
			}
			tbl.Rows = append(tbl.Rows, row)
		}
		return tbl
	default:
		return nil
	}
}

func cellValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "—"
	case string:
		return truncatePlain(x, artifactCellLimit)
	case float64:
		return Num(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return truncatePlain(fmt.Sprint(x), artifactCellLimit)
		}
		return truncatePlain(string(b), artifactCellLimit)
	}
}

func renderCSVArtifact(v *ArtifactView, text string) {
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	tbl := &ArtifactTable{}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			v.Class = "text"
			v.Summary = "Tabular data (preview)"
			v.Text, v.Truncated = capText(text, artifactDisplayLimit, v.Truncated)
			return
		}
		if len(tbl.Headers) == 0 {
			tbl.Headers = capColumns(record)
			continue
		}
		if len(tbl.Rows) >= artifactMaxRows {
			tbl.Truncated = true
			break
		}
		tbl.Rows = append(tbl.Rows, capColumns(record))
	}
	if len(tbl.Headers) == 0 {
		v.Class = "text"
		v.Text = ""
		return
	}
	v.Table = tbl
}

func capColumns(record []string) []string {
	if len(record) > artifactMaxCols {
		record = record[:artifactMaxCols]
	}
	out := make([]string, len(record))
	for i, cell := range record {
		out[i] = truncatePlain(cell, artifactCellLimit)
	}
	return out
}
