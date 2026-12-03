package web

// Field-note view shaping: world/trust grouping, provenance and quiet
// empty states. Calibration measurements are ordinary records here; the
// synthetic chart belongs to the investigation context, not this page.

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochu"
)

type ProvenanceItem struct {
	Label string
	Value string
	Href  string
}

type ObservationView struct {
	Obs            gochu.Observation
	Headline       string
	WorldName      string
	HasMoreContent bool
	Provenance     []ProvenanceItem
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

func newObservationView(o gochu.Observation) ObservationView {
	headline := observationHeadline(o.Content)
	more := strings.TrimSpace(o.Content) != "" && len(strings.TrimSpace(o.Content)) > len(headline)+16
	return ObservationView{
		Obs:            o,
		Headline:       headline,
		WorldName:      worldDisplay(o.World),
		HasMoreContent: more,
		Provenance:     observationProvenance(o),
	}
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

// observationProvenance collects source, domain and final-URL facts that the
// record already carries. Links are emitted only for http(s) URLs.
func observationProvenance(o gochu.Observation) []ProvenanceItem {
	items := make([]ProvenanceItem, 0, 4)
	seen := map[string]bool{}
	add := func(label, value, href string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if seen[value] {
			return
		}
		seen[value] = true
		items = append(items, ProvenanceItem{Label: label, Value: value, Href: safeHTTPURL(href)})
	}

	if o.Source != nil {
		source := strings.TrimSpace(*o.Source)
		label := "Source"
		if isHTTPURL(source) {
			add(label, source, source)
			add("Domain", hostOf(source), "")
		} else if source != "" {
			add(label, source, "")
		}
	}

	params := map[string]any{}
	if len(o.Params) > 0 {
		_ = json.Unmarshal(o.Params, &params)
	}
	if v, ok := stringValue(params["source"]); ok {
		add("Source name", v, "")
	}
	if v, ok := stringValue(params["domain"]); ok {
		add("Domain", v, "")
	}
	finalURL := ""
	for _, key := range []string{"final_url", "url"} {
		if v, ok := stringValue(params[key]); ok && isHTTPURL(v) {
			finalURL = v
			break
		}
	}
	if finalURL != "" {
		add("Final URL", finalURL, finalURL)
		add("Domain", hostOf(finalURL), "")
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
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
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
	return u.Hostname()
}

// observationFacets builds world and trust counts for the field-notes index.
func observationFacets(all []gochu.Observation) ([]Facet, []Facet) {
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
