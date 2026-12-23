package web

// Record-to-entry builders. These shape canonical API records into the
// chronological entries used by the journal, home and record pages.

import (
	"fmt"
	"net/url"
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
		if v.DurationSeconds != nil && *v.DurationSeconds > 0 {
			meta += " · " + fmt.Sprintf("%.0fs", *v.DurationSeconds)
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
			TypeLabel:       "Investigation",
			ID:              v.ID,
			Title:           v.Text,
			Body:            body,
			Href:            "/investigations/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
			Meta:            meta,
		})
	}
	return out
}

func entriesFromExperiments(items []gochujang.Experiment, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		body := KindLabel(v.Mode) + " · " + StatusLabel(v.Status)
		if v.Conclusion != nil {
			body = *v.Conclusion
		}
		out = append(out, Entry{
			Type:            "experiment",
			TypeLabel:       "Experiment",
			ID:              v.ID,
			Title:           v.Title,
			Body:            body,
			Href:            "/laboratory/experiments/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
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
			Href:            "/laboratory/artifacts/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func entriesFromTheories(items []gochujang.Theory, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "theory",
			TypeLabel:       "Theory",
			ID:              v.ID,
			Title:           "Theory v" + strconv.Itoa(v.Version),
			Body:            v.Statement,
			Href:            "/theories/" + v.ID,
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			ModelAuthored:   true,
		})
	}
	return out
}

func entriesFromRevisions(items []gochujang.Revision, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "revision",
			TypeLabel:       "Revision",
			ID:              v.ID,
			Title:           "Theory revision",
			Body:            v.Reason,
			Href:            "/investigations",
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func entriesFromSurprises(items []gochujang.Surprise, sessions map[string]gochujang.Session) []Entry {
	out := make([]Entry, 0, len(items))
	for _, v := range items {
		prov := ""
		if v.SessionID != nil {
			if s, ok := sessions[*v.SessionID]; ok {
				prov = s.Provenance
			}
		}
		out = append(out, Entry{
			Type:            "surprise",
			TypeLabel:       "Surprise",
			ID:              v.ID,
			Title:           "Prediction violation",
			Body:            "Classification: " + v.Classification,
			Href:            "/investigations",
			Time:            v.CreatedAt,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
		})
	}
	return out
}

func observationBatches(items []gochujang.Observation, sessions map[string]gochujang.Session) []Entry {
	type batch struct {
		session, world, action string
		count                  int
		first, last            string
	}
	batches := map[string]*batch{}
	for _, o := range items {
		sid := ""
		if o.SessionID != nil {
			sid = *o.SessionID
		}
		action := o.Action
		if o.World != "synthetic" {
			action = ""
		}
		key := sid + "|" + o.World + "|" + action
		b, ok := batches[key]
		if !ok {
			b = &batch{session: sid, world: o.World, action: action, first: o.CreatedAt, last: o.CreatedAt}
			batches[key] = b
		}
		b.count++
		if ParseTime(o.CreatedAt).Before(ParseTime(b.first)) {
			b.first = o.CreatedAt
		}
		if ParseTime(o.CreatedAt).After(ParseTime(b.last)) {
			b.last = o.CreatedAt
		}
	}
	out := make([]Entry, 0, len(batches))
	for _, b := range batches {
		prov := ""
		if s, ok := sessions[b.session]; ok {
			prov = s.Provenance
		}
		var body string
		switch {
		case b.world == "synthetic" && b.action == "probe":
			body = fmt.Sprintf("%d synthetic probe %s", b.count, pluralWord(b.count, "draw", "draws"))
		case b.world == "local":
			body = fmt.Sprintf("%d local %s", b.count, pluralWord(b.count, "measurement", "measurements"))
		case b.world == "discover":
			body = fmt.Sprintf("%d discovery %s", b.count, pluralWord(b.count, "observation", "observations"))
		default:
			body = fmt.Sprintf("%d %s %s", b.count, strings.ReplaceAll(b.world, "_", " "), pluralWord(b.count, "observation", "observations"))
		}
		href := "/observations?world=" + url.QueryEscape(b.world)
		if b.action != "" {
			href += "&action=" + url.QueryEscape(b.action)
		}
		if b.session != "" {
			href += "&session_id=" + url.QueryEscape(b.session)
		}
		out = append(out, Entry{
			Type:            "observations",
			TypeLabel:       "Observations",
			Title:           body,
			Body:            TrustNote(b.world),
			Href:            href,
			Time:            b.last,
			Provenance:      prov,
			ProvenanceLabel: ProvenanceLabel(prov),
			Count:           b.count,
			Meta:            TimeShort(b.first) + "–" + TimeShort(b.last),
		})
	}
	return out
}
