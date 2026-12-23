package web

// Field-note view shaping: world/trust grouping, provenance and quiet
// empty states. Calibration measurements are ordinary records here; the
// synthetic chart belongs to the investigation context, not this page.

import (
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type ProvenanceItem struct {
	Label string
	Value string
	Href  string
}

// SourceView is one structured search result attached to an observation. The
// href is empty unless the recorded URL is a safe http(s) URL.
type SourceView struct {
	Rank        string
	HasRank     bool
	URL         string
	Href        string
	Title       string
	Snippet     string
	Engine      string
	RetrievedAt string
}

type ObservationView struct {
	Obs            gochujang.Observation
	Headline       string
	WorldName      string
	HasMoreContent bool
	Provenance     []ProvenanceItem

	// Schema v2 retrieval provenance, shaped for the permanent record.
	RequestedURL  string
	RequestedHref string
	FinalURL      string
	FinalHref     string
	Domain        string
	RetrievedAt   string
	HTTPStatus    string
	ContentType   string
	Sources       []SourceView

	// Mock marks observations reached through the archival mock scope.
	Mock bool
}

// worldDisplay names the worlds this page can encounter, including the
// discovery world that the underlying label helper does not know about.
func worldDisplay(world string) string {
	if strings.EqualFold(strings.TrimSpace(world), "discover") {
		return "Discover web"
	}
	return WorldLabel(world)
}

type Facet struct {
	Value  string
	Label  string
	Href   string
	Count  int
	Active bool
}

type FilterOption struct {
	Value    string
	Label    string
	Selected bool
}

func newObservationView(o gochujang.Observation) ObservationView {
	headline := observationHeadline(o.Content)
	more := strings.TrimSpace(o.Content) != "" && len(strings.TrimSpace(o.Content)) > len(headline)+16
	v := ObservationView{
		Obs:            o,
		Headline:       headline,
		WorldName:      worldDisplay(o.World),
		HasMoreContent: more,
		Provenance:     observationProvenance(o),
	}
	v.RequestedURL = safeURLValue(o.RequestedURL)
	v.RequestedHref = safeHTTPURL(v.RequestedURL)
	v.FinalURL = safeURLValue(o.FinalURL)
	v.FinalHref = safeHTTPURL(v.FinalURL)
	v.Domain = observationDomain(o)
	v.RetrievedAt = strings.TrimSpace(deref(o.RetrievedAt))
	v.ContentType = strings.TrimSpace(deref(o.ContentType))
	if o.HTTPStatus != nil {
		v.HTTPStatus = "HTTP " + strconv.Itoa(*o.HTTPStatus)
	}
	if len(o.Sources) > 0 {
		v.Sources = make([]SourceView, 0, len(o.Sources))
		for _, s := range o.Sources {
			sv := SourceView{
				URL:         strings.TrimSpace(deref(s.URL)),
				Title:       strings.TrimSpace(deref(s.Title)),
				Snippet:     strings.TrimSpace(deref(s.Snippet)),
				Engine:      strings.TrimSpace(deref(s.Engine)),
				RetrievedAt: strings.TrimSpace(deref(s.RetrievedAt)),
			}
			sv.Href = safeHTTPURL(sv.URL)
			if s.Rank != nil {
				sv.Rank = strconv.Itoa(*s.Rank)
				sv.HasRank = true
			}
			v.Sources = append(v.Sources, sv)
		}
	}
	return v
}

func safeURLValue(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

// observationDomain prefers the retrieval metadata and falls back to the
// legacy source string for older observation rows.
func observationDomain(o gochujang.Observation) string {
	for _, candidate := range []*string{o.FinalURL, o.RequestedURL, o.Source} {
		if candidate != nil {
			if host := hostOf(*candidate); host != "" {
				return host
			}
		}
	}
	var params map[string]any
	if len(o.Params) > 0 {
		_ = json.Unmarshal(o.Params, &params)
		if v, ok := stringValue(params["domain"]); ok {
			return v
		}
		if v, ok := stringValue(params["final_url"]); ok {
			if host := hostOf(v); host != "" {
				return host
			}
		}
	}
	return ""
}

// observationHeadline extracts a readable first line without rewriting the
// record. External captures carry a harness warning preamble; the title line
// under it is the useful handle.
func observationHeadline(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return "Observation"
	}
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "<<<") {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "title:") {
			if v := strings.TrimSpace(line[len("title:"):]); v != "" {
				return truncatePlain(v, 160)
			}
		}
	}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "<<<") {
			continue
		}
		return truncatePlain(stripNoiseAnnotation(line), 160)
	}
	return truncatePlain(content, 160)
}

// stripNoiseAnnotation removes the trailing measurement annotation that some
// calibration rows append to their content line. The full content still
// carries it in the expanded record.
func stripNoiseAnnotation(line string) string {
	lower := strings.ToLower(line)
	for _, marker := range []string{" (noise sigma", " (noise σ", " (noise="} {
		if i := strings.Index(lower, marker); i > 0 && strings.HasSuffix(strings.TrimSpace(line), ")") {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

// observationProvenance collects source, domain and retrieval facts that the
// record carries. New schema fields win; the parameters used by older rows are
// the fallback. Links are emitted only for http(s) URLs.
func observationProvenance(o gochujang.Observation) []ProvenanceItem {
	items := make([]ProvenanceItem, 0, 6)
	seen := map[string]bool{}
	add := func(label, value, href string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := label + "\x00" + value
		if seen[key] {
			return
		}
		seen[key] = true
		items = append(items, ProvenanceItem{Label: label, Value: value, Href: safeHTTPURL(href)})
	}

	params := map[string]any{}
	if len(o.Params) > 0 {
		_ = json.Unmarshal(o.Params, &params)
	}

	requested := safeURLValue(o.RequestedURL)
	if requested == "" {
		if v, ok := stringValue(params["requested_url"]); ok {
			requested = v
		}
	}
	final := safeURLValue(o.FinalURL)
	if final == "" {
		for _, key := range []string{"final_url", "url"} {
			if v, ok := stringValue(params[key]); ok {
				final = v
				break
			}
		}
	}

	if o.Source != nil {
		source := strings.TrimSpace(*o.Source)
		if isHTTPURL(source) {
			// Legacy rows record the fetched URL in source. Distinguish it from
			// the requested/final pair the retrieval layer added later.
			if requested == "" && final == "" {
				add("Source URL", source, source)
			}
		} else if source != "" {
			add("Source", source, "")
		}
	}
	add("Requested URL", requested, requested)
	add("Final URL", final, final)
	add("Domain", observationDomain(o), "")
	if v, ok := stringValue(params["source"]); ok {
		add("Source name", v, "")
	}
	retrieved := strings.TrimSpace(deref(o.RetrievedAt))
	if retrieved == "" {
		if v, ok := stringValue(params["retrieved"]); ok {
			retrieved = v
		}
	}
	add("Retrieved", retrieved, "")
	if o.ContentType != nil {
		add("Content type", strings.TrimSpace(*o.ContentType), "")
	}
	return items
}

func stringValue(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	return s, s != ""
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return false
	}
	return (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && u.Host != ""
}

func safeHTTPURL(s string) string {
	if isHTTPURL(s) {
		return strings.TrimSpace(s)
	}
	return ""
}

func hostOf(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// observationFacets builds world and trust counts for the field-notes index.
func observationFacets(all []gochujang.Observation) ([]Facet, []Facet) {
	worldCounts := map[string]int{}
	trustCounts := map[string]int{}
	for _, o := range all {
		worldCounts[o.World]++
		trustCounts[o.Trust]++
	}
	worldOrder := []string{"synthetic", "local", "compute", "web", "discover"}
	trustOrder := []string{"harness", "local", "compute", "external"}
	worlds := orderedFacets(worldCounts, worldOrder, worldDisplay)
	trusts := orderedFacets(trustCounts, trustOrder, TrustLabel)
	return worlds, trusts
}

func orderedFacets(counts map[string]int, order []string, label func(string) string) []Facet {
	seen := map[string]bool{}
	out := make([]Facet, 0, len(counts))
	add := func(k string) {
		if seen[k] || counts[k] == 0 {
			return
		}
		seen[k] = true
		out = append(out, Facet{Value: k, Label: label(k), Count: counts[k]})
	}
	for _, k := range order {
		add(k)
	}
	rest := make([]string, 0, len(counts))
	for k := range counts {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		add(k)
	}
	return out
}

func observationsHref(world, trust, session, action string) string {
	q := url.Values{}
	if world != "" {
		q.Set("world", world)
	}
	if trust != "" {
		q.Set("trust", trust)
	}
	if session != "" {
		q.Set("session_id", session)
	}
	if action != "" {
		q.Set("action", action)
	}
	if len(q) == 0 {
		return "/observations"
	}
	return "/observations?" + q.Encode()
}

func filterOptions(values []string, selected string, label func(string) string) []FilterOption {
	seen := map[string]bool{}
	out := make([]FilterOption, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, FilterOption{Value: v, Label: label(v), Selected: v == selected})
	}
	if selected != "" && !seen[selected] {
		out = append(out, FilterOption{Value: selected, Label: label(selected), Selected: true})
	}
	return out
}
