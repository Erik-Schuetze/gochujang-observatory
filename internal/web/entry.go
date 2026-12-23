package web

import (
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// Entry is a chronological record shape shared by the record builders.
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
	Outcome          string
	Meta             string
	Count            int
	Tier             string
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

// entryEpisodeBody cleans harness bookkeeping out of episode summaries.
func entryEpisodeBody(v gochujang.Episode) string {
	if HasTag(v.Tags, "harness-generated") {
		return "Harness-generated recap of a session that ended without an accepted checkpoint."
	}
	return strings.TrimSpace(v.Summary)
}
