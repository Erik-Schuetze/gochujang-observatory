package web

// Journal view shaping. The journal is a research notebook first: entries that
// record research lead, while session bookkeeping, unaccepted checkpoints and
// mock runs are kept in a compact secondary ledger.

import (
	"sort"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

const (
	tierResearch = "research"
	tierLog      = "log"
)

// classifyJournalEntries splits entries into the research notebook and the
// session log. Mock session records themselves are left out of the ordinary
// feed; the archive and the session pages keep them reachable.
func classifyJournalEntries(entries []Entry) (research, logEntries []Entry) {
	for _, e := range entries {
		if e.Type == "session" && strings.EqualFold(e.Provenance, "mock") {
			continue
		}
		e.Tier = tierResearch
		switch {
		case e.Type == "session", e.Type == "artifact":
			e.Tier = tierLog
		case e.HarnessGenerated:
			e.Tier = tierLog
		case strings.EqualFold(e.Provenance, "mock"), strings.EqualFold(e.Provenance, "calibration"):
			e.Tier = tierLog
		}
		if e.Tier == tierLog {
			logEntries = append(logEntries, e)
			continue
		}
		research = append(research, e)
	}
	return research, logEntries
}

func journalFilterLabels() map[string]string {
	return map[string]string{
		"all":          "All",
		"episode":      "Episodes",
		"question":     "Investigations",
		"note":         "Notes",
		"observations": "Observations",
		"experiment":   "Experiments",
		"theory":       "Theories",
		"revision":     "Revisions",
		"surprise":     "Surprises",
		"log":          "Session log",
		"session":      "Sessions",
		"artifact":     "Artifacts",
	}
}

func journalFilters(researchCount int, logCount int, counts map[string]int, active string) []Filter {
	order := []string{"all", "episode", "question", "note", "observations", "experiment", "theory", "revision", "surprise", "log", "session", "artifact"}
	labels := journalFilterLabels()
	filters := make([]Filter, 0, len(order))
	for _, key := range order {
		count := counts[key]
		switch key {
		case "all":
			count = researchCount
		case "log":
			count = logCount
		}
		filters = append(filters, Filter{Key: key, Label: labels[key], Count: count, Active: key == active})
	}
	return filters
}

func journalEmptyMessage(filter string) string {
	switch filter {
	case "all":
		return "No research records have been recorded yet. The notebook begins with Gochu's first observation, note or episode."
	case "log":
		return "No session bookkeeping or mock records are in the notebook."
	case "session":
		return "No real sessions are recorded."
	case "episode":
		return "No episode records are in the notebook."
	case "question":
		return "No investigation records are in the notebook."
	case "note":
		return "No note records are in the notebook."
	case "observations":
		return "No observation records are in the notebook."
	case "experiment":
		return "No experiment records are in the notebook."
	case "theory":
		return "No theory records are in the notebook."
	case "revision":
		return "No revision records are in the notebook."
	case "surprise":
		return "No surprise records are in the notebook."
	case "artifact":
		return "No artifact records are in the notebook."
	default:
		return "No matching records are in the notebook."
	}
}

// entryFirstLine returns the first line of a model-authored note without
// shortening it. Long titles wrap; they are not cut to fit a column.
func entryFirstLine(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// entryEpisodeBody cleans harness bookkeeping out of episode summaries. The
// full record stays on the episode page; the journal shows a plain description.
func entryEpisodeBody(v gochujang.Episode) string {
	if HasTag(v.Tags, "harness-generated") {
		return "Harness-generated recap of a session that ended without an accepted checkpoint."
	}
	return strings.TrimSpace(v.Summary)
}

func journalSort(entries []Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return ParseTime(entries[i].Time).After(ParseTime(entries[j].Time))
	})
}
