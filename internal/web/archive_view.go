package web

// Search view shaping: human titles and kind labels for results.

import (
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// searchResultTitle prefers a recorded human title, then the first readable
// line of the record. It never falls back to a raw identifier.
func searchResultTitle(item gochujang.MemorySearchItem) string {
	if t := strings.TrimSpace(item.Title); t != "" {
		return t
	}
	if kind := memoryKind(item); kind == "observations" {
		if c := firstNonEmpty(item.Content, item.Text); c != "" {
			return observationHeadline(c)
		}
	}
	for _, s := range []string{item.Text, item.Content, item.Statement} {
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
