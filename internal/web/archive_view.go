package web

// Archive view shaping: human search titles, raw-record grouping, and the
// separation between search results and the browse overview.

import (
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// searchResultTitle prefers a recorded human title, then the first readable
// line of the record. It never falls back to a raw identifier.
func searchResultTitle(item gochujang.MemorySearchItem) string {
	if t := strings.TrimSpace(item.Title); t != "" {
		return t
	}
	candidates := []string{item.Text, item.Content, item.Statement}
	if kind := memoryKind(item); kind == "observations" {
		if c := firstNonEmpty(item.Content, item.Text); c != "" {
			return observationHeadline(c)
		}
	}
	for _, s := range candidates {
		if t := FirstLine(s); t != "" {
			return t
		}
	}
	return "Untitled " + searchKindLabel(memoryKind(item))
}

func memoryKind(item gochujang.MemorySearchItem) string {
	if k := strings.TrimSpace(item.MemoryKind); k != "" {
		return k
	}
	return strings.TrimSpace(item.Kind)
}

func searchKindLabel(kind string) string {
	switch strings.ToLower(kind) {
	case "notes", "note":
		return "Note"
	case "observations", "observation":
		return "Observation"
	case "questions", "question":
		return "Question"
	case "episodes", "episode":
		return "Episode"
	case "theories", "theory":
		return "Theory"
	case "experiments", "experiment":
		return "Experiment"
	default:
		if kind == "" {
			return "Record"
		}
		return Humanize(kind)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

type SessionGroup struct {
	Label    string
	Hint     string
	Sessions []gochujang.Session
}

func archiveSessionGroups(sessions []gochujang.Session) []SessionGroup {
	real := make([]gochujang.Session, 0)
	calibration := make([]gochujang.Session, 0)
	unknown := make([]gochujang.Session, 0)
	for _, s := range sessions {
		switch strings.ToLower(strings.TrimSpace(s.Provenance)) {
		case "real":
			real = append(real, s)
		case "mock", "calibration":
			calibration = append(calibration, s)
		default:
			unknown = append(unknown, s)
		}
	}
	sortSessions(real)
	sortSessions(calibration)
	sortSessions(unknown)
	groups := make([]SessionGroup, 0, 3)
	if len(calibration) > 0 {
		groups = append(groups, SessionGroup{
			Label: "Mock and calibration sessions", Hint: "Retained here as raw record.", Sessions: calibration,
		})
	}
	if len(real) > 0 {
		groups = append(groups, SessionGroup{Label: "Real sessions", Sessions: real})
	}
	if len(unknown) > 0 {
		groups = append(groups, SessionGroup{Label: "Sessions without provenance", Sessions: unknown})
	}
	return groups
}

func sortSessions(items []gochujang.Session) {
	sort.SliceStable(items, func(i, j int) bool {
		return ParseTime(items[i].StartedAt).After(ParseTime(items[j].StartedAt))
	})
}

type ObservationGroup struct {
	Label string
	Hint  string
	Items []ObservationView
}

func archivalSession(provenance string) bool {
	switch strings.ToLower(strings.TrimSpace(provenance)) {
	case "mock", "calibration":
		return true
	default:
		return false
	}
}

func filterArchivalExperiments(items []gochujang.Experiment, sessions map[string]gochujang.Session) []gochujang.Experiment {
	out := make([]gochujang.Experiment, 0)
	for _, e := range items {
		if e.SessionID == nil {
			continue
		}
		if session, ok := sessions[*e.SessionID]; ok && archivalSession(session.Provenance) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return ParseTime(out[i].CreatedAt).After(ParseTime(out[j].CreatedAt)) })
	return out
}

func filterArchivalArtifacts(items []gochujang.Artifact, sessions map[string]gochujang.Session) []gochujang.Artifact {
	out := make([]gochujang.Artifact, 0)
	for _, a := range items {
		if a.SessionID == nil {
			continue
		}
		if session, ok := sessions[*a.SessionID]; ok && archivalSession(session.Provenance) {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return ParseTime(out[i].CreatedAt).After(ParseTime(out[j].CreatedAt)) })
	return out
}

func sourcesScopeLabel(sources *gochujang.SourceBreakdown) string {
	if sources == nil {
		return ""
	}
	parts := make([]string, 0, 2)
	if sources.Scope.IncludeMock {
		parts = append(parts, "mock sessions")
	}
	if sources.Scope.IncludeSynthetic {
		parts = append(parts, "synthetic observations")
	}
	if len(parts) == 0 {
		return "research scope only"
	}
	return "includes " + strings.Join(parts, " and ")
}

// archiveObservationGroups groups raw observations by world. Calibration
// records are labeled as such and remain directly reachable. Mock-session
// observations are marked from the session ledger, never inferred from prose.
func archiveObservationGroups(items []gochujang.Observation, sessions map[string]gochujang.Session) []ObservationGroup {
	byWorld := map[string][]gochujang.Observation{}
	for _, o := range items {
		byWorld[o.World] = append(byWorld[o.World], o)
	}
	order := []string{"synthetic", "local", "compute", "web", "discover"}
	seen := map[string]bool{}
	groups := make([]ObservationGroup, 0, len(byWorld))
	add := func(world string) {
		if seen[world] || len(byWorld[world]) == 0 {
			return
		}
		seen[world] = true
		label := worldDisplay(world)
		hint := TrustNote(world)
		if world == "synthetic" {
			hint = "Calibration instrument rows, kept as raw measurement."
		}
		g := ObservationGroup{Label: label, Hint: hint}
		for _, o := range byWorld[world] {
			view := newObservationView(o)
			if o.SessionID != nil {
				if session, ok := sessions[*o.SessionID]; ok {
					view.Mock = strings.EqualFold(session.Provenance, "mock")
				}
			}
			g.Items = append(g.Items, view)
		}
		groups = append(groups, g)
	}
	for _, w := range order {
		add(w)
	}
	rest := make([]string, 0, len(byWorld))
	for w := range byWorld {
		if !seen[w] {
			rest = append(rest, w)
		}
	}
	sort.Strings(rest)
	for _, w := range rest {
		add(w)
	}
	return groups
}

type ArchiveStat struct {
	Label string
	Count int
	Href  string
}

func archiveStats(sessions []gochujang.Session, observations []gochujang.Observation, notes []gochujang.Note, retrieval []gochujang.RetrievalEntry) []ArchiveStat {
	return []ArchiveStat{
		{Label: "Sessions", Count: len(sessions), Href: "/journal?type=session"},
		{Label: "Observations", Count: len(observations), Href: "#archive-observations"},
		{Label: "Notes", Count: len(notes), Href: "/journal?type=note"},
		{Label: "Retrieval entries", Count: len(retrieval), Href: "/archive"},
	}
}
