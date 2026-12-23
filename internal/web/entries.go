package web

// Record-to-entry builders. These shape canonical API records into the
// chronological entries used by the record pages.

import (
	"strconv"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

func entriesFromSessions(items []gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		meta := "Mode " + defaultStr(deref(v.Mode), "unknown") + " · " + StatusLabel(v.Status)
		if v.LastStep > 0 {
			meta += " · " + strconv.Itoa(v.LastStep) + " steps"
		}
		out = append(out, Entry{
			Type:            "session",
			TypeLabel:       "Session",
			ID:              v.ID,
			Title:           sessionDisplayTitle(v, nil),
			Href:            "/sessions/" + v.ID,
			Time:            v.StartedAt,
			Provenance:      v.Provenance,
			ProvenanceLabel: ProvenanceLabel(v.Provenance),
			Meta:            meta,
		})
	}
	return out
}

func entriesFromEpisodes(items []gochujang.Episode, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:             "episode",
			TypeLabel:        "Episode",
			ID:               v.ID,
			Title:            v.Title,
			Body:             entryEpisodeBody(v),
			Href:             "/episodes/" + v.ID,
			Time:             v.CreatedAt,
			Provenance:       prov,
			ProvenanceLabel:  ProvenanceLabel(prov),
			Tags:             v.Tags,
			ModelAuthored:    !HasTag(v.Tags, "harness-generated"),
			HarnessGenerated: HasTag(v.Tags, "harness-generated"),
			Outcome:          deref(v.Outcome),
		})
	}
	return out
}

func entriesFromNotes(items []gochujang.Note, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "note",
			TypeLabel:       "Note",
			ID:              v.ID,
			Title:           entryFirstLine(v.Text),
			Body:            AfterFirstLine(v.Text),
			Href:            "/notes/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
		})
	}
	return out
}

func entriesFromQuestions(items []gochujang.Question, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		meta := KindLabel(v.Kind) + " · recorded status " + StatusLabel(v.Status)
		body := ""
		if v.MeasurableOutcome != nil {
			body = strings.TrimSpace(*v.MeasurableOutcome)
		}
		if body == "" && v.Scope != nil {
			body = strings.TrimSpace(*v.Scope)
		}
		out = append(out, Entry{
			Type:            "question",
			TypeLabel:       "Question",
			ID:              v.ID,
			Title:           v.Text,
			Body:            body,
			Href:            "/questions/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
			Meta:            meta,
		})
	}
	return out
}

func entriesFromArtifacts(items []gochujang.Artifact, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		body := v.Kind
		if v.Size != nil {
			body += " · " + byteCount(*v.Size)
		}
		out = append(out, Entry{
			Type:            "artifact",
			TypeLabel:       "Artifact",
			ID:              v.ID,
			Title:           v.Name,
			Body:            body,
			Href:            "/artifacts/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}
