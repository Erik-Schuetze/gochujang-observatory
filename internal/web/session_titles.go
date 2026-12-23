package web

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

// sessionDisplayTitle returns the human label for a recorded session. A title
// written by the post-session curator wins; otherwise the newest model-authored
// episode title is used, and finally a plain status fallback avoids showing a
// raw session id as the page heading.
func sessionDisplayTitle(s gochujang.Session, episodes []gochujang.Episode) string {
	if title := curatedSessionTitle(s); title != "" {
		return title
	}
	if title := latestModelEpisodeTitle(episodes); title != "" {
		return title
	}
	return fallbackSessionTitle(s)
}

func curatedSessionTitle(s gochujang.Session) string {
	if len(s.Config) == 0 || string(s.Config) == "null" {
		return ""
	}
	var cfg struct {
		CuratedTitle string `json:"curated_title"`
	}
	if err := json.Unmarshal(s.Config, &cfg); err != nil {
		return ""
	}
	return cleanSessionTitle(cfg.CuratedTitle)
}

func latestModelEpisodeTitle(episodes []gochujang.Episode) string {
	best := ""
	var bestStamp string
	for _, ep := range episodes {
		if HasTag(ep.Tags, "harness-generated") {
			continue
		}
		title := cleanSessionTitle(ep.Title)
		if title == "" {
			continue
		}
		stamp := ParseTime(ep.CreatedAt)
		bestParsed := ParseTime(bestStamp)
		if best == "" || stamp.After(bestParsed) {
			best = title
			bestStamp = ep.CreatedAt
		}
	}
	return best
}

func cleanSessionTitle(raw string) string {
	title := strings.Join(strings.Fields(raw), " ")
	if title == "" || len([]rune(title)) > 100 {
		return ""
	}
	return title
}

func fallbackSessionTitle(s gochujang.Session) string {
	mode := strings.ToLower(strings.TrimSpace(deref(s.Mode)))
	base := "Session"
	if mode != "" && mode != "unknown" {
		base = titleCaseFirst(Humanize(mode)) + " session"
	}
	status := strings.ToLower(strings.TrimSpace(s.Status))
	if activePhase(status) {
		if deref(s.EndedAt) != "" {
			return base + " ended"
		}
		return base + " at last sync"
	}
	switch status {
	case "finished", "completed":
		return base + " finished"
	case "interrupted":
		return "Interrupted " + strings.ToLower(base)
	case "":
		return base
	default:
		return base + " (" + StatusLabel(status) + ")"
	}
}

func titleCaseFirst(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
