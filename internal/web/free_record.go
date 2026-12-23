package web

import (
	"encoding/json"
	"strings"

	"github.com/Erik-Schuetze/gochujang-observatory/internal/gochujang"
)

type habitatRecord struct {
	Kind         string `json:"kind"`
	Version      int    `json:"version"`
	SHA256       string `json:"sha256"`
	InitialFiles int    `json:"initial_files"`
	FirstSession bool   `json:"first_session"`
	Listed       bool   `json:"listed"`
	SeedReads    int    `json:"seed_reads"`
	SeedRuns     int    `json:"seed_runs"`
}

type fileEncounter struct {
	Previous string `json:"previous"`
	Read     int    `json:"read"`
	Run      int    `json:"run"`
	Revise   int    `json:"revise"`
	Rerun    int    `json:"rerun"`
	Changed  bool   `json:"changed"`
}

type fileHistory struct {
	Complete    bool            `json:"complete"`
	Starting    int             `json:"starting"`
	Listed      int             `json:"listed"`
	Created     int             `json:"created"`
	Changed     int             `json:"changed"`
	Removed     int             `json:"removed"`
	Encountered int             `json:"encountered"`
	Revised     int             `json:"revised"`
	Rerun       int             `json:"rerun"`
	Inline      int             `json:"inline"`
	Links       []fileEncounter `json:"links"`
}

type jobRecord struct {
	ReadyBeforeTurn  int     `json:"ready_before_turn"`
	ReadyDuringTurn  int     `json:"ready_during_turn"`
	PendingAfterTurn int     `json:"pending_after_turn"`
	NoLaterTurn      int     `json:"no_later_turn"`
	Mode             string  `json:"mode"`
	Delay            float64 `json:"delay_s"`
	Started          int     `json:"started"`
	TurnsPending     int     `json:"turns_pending"`
	DecisionsPending int     `json:"decisions_pending"`
	OtherCalls       int     `json:"other_calls"`
	Polls            int     `json:"polls"`
	Waits            int     `json:"waits"`
	Collected        int     `json:"collected"`
	Failed           int     `json:"failed"`
	Cancelled        int     `json:"cancelled"`
	Discarded        int     `json:"discarded"`
	StoppedPending   int     `json:"stopped_pending"`
}

type boardRecord struct {
	Social          string   `json:"social"`
	Seat            string   `json:"seat"`
	PairTurn        int      `json:"pair_turn"`
	Previous        string   `json:"previous"`
	Reads           int      `json:"reads"`
	Posts           int      `json:"posts"`
	OtherEntries    int      `json:"other_entries"`
	PostsAfterOther int      `json:"posts_after_other"`
	Sources         []string `json:"sources"`
	SourceSHA256    string   `json:"source_sha256"`
}

// A v1 record covers the whole session, even when only the last page of
// activity is loaded. Older snapshots have no such record.
type freeRecord struct {
	Board               *boardRecord   `json:"board"`
	Background          *jobRecord     `json:"background"`
	History             *fileHistory   `json:"history"`
	Habitat             *habitatRecord `json:"habitat"`
	Version             int            `json:"version"`
	End                 string         `json:"end"`
	Actions             map[string]int `json:"actions"`
	ToolErrors          int            `json:"tool_errors"`
	ModelCalls          int            `json:"model_calls"`
	ModelSeconds        float64        `json:"model_seconds"`
	CompletionTokens    int            `json:"completion_tokens"`
	CompletionEstimated bool           `json:"completion_estimated"`
}

type freeView struct {
	CuratedTitle string      `json:"curated_title"`
	Record       *freeRecord `json:"free_record"`

	Context struct {
		WindowID    string `json:"window_id"`
		WindowIndex int    `json:"window_index"`
		Framing     string `json:"framing"`
		Opening     string `json:"opening"`
		ToolProfile string `json:"tool_profile"`
		Effort      string `json:"effort"`
	} `json:"context"`
}

func freeSession(s gochujang.Session) *freeView {
	if deref(s.Mode) != "free" {
		return nil
	}
	var v freeView
	if json.Unmarshal(s.Config, &v) != nil || v.Record == nil || v.Record.Version != 1 {
		return nil
	}
	r := v.Record
	if r.End == "" || r.Actions == nil || r.ModelSeconds < 0 || r.ModelCalls < 0 || r.ToolErrors < 0 || r.CompletionTokens < 0 {
		return nil
	}
	for _, n := range r.Actions {
		if n < 0 {
			return nil
		}
	}
	return &v
}

type modelClosing struct {
	StepID int64
	Label  string
	Text   string
}

// A statement about waiting is model output. Only the harness end code
// describes whether this session is over. Never fall back to reasoning.
func closingFromStep(s gochujang.Session, end string, step gochujang.Step) *modelClosing {
	if s.Status != "finished" || step.SessionID != s.ID || step.N != s.LastStep ||
		step.ID <= 0 || step.Status != "completed" {
		return nil
	}
	var d struct {
		Response string `json:"response_kind"`
		Content  string `json:"content"`
		Failed   *bool  `json:"tool_failed"`
		Args     string `json:"args"`
	}
	if json.Unmarshal(step.Detail, &d) != nil {
		return nil
	}
	c := &modelClosing{StepID: step.ID}
	switch {
	case end == "text_stop" && step.Phase == "model" && step.Kind == "chat" && d.Response == "text_stop":
		c.Label, c.Text = "Final text", d.Content
	case end == "finish" && step.Phase == "action" && step.Kind == "finish" && d.Failed != nil && !*d.Failed:
		var args struct {
			Reason string `json:"reason"`
		}
		if json.Unmarshal([]byte(d.Args), &args) != nil {
			return nil
		}
		c.Label, c.Text = "Reason given to finish", args.Reason
	default:
		return nil
	}
	if strings.TrimSpace(c.Text) == "" {
		return nil
	}
	return c
}

func (r freeRecord) Activity() string {
	// These are attempts. An unsuccessful command still belongs in the record.
	var parts []string
	for _, item := range []struct{ key, one, many string }{
		{"fs_list", "directory listing", "directory listings"},
		{"fs_read", "file read", "file reads"},
		{"fs_write", "file write", "file writes"},
		{"python_run", "Python call", "Python calls"},
		{"shell_run", "shell call", "shell calls"},
		{"web_search", "web search", "web searches"},
		{"web_fetch", "page request", "page requests"},
		{"discover", "source sample", "source samples"},
		{"remember", "note save", "note saves"},
		{"list_memories", "memory lookup", "memory lookups"},
		{"edit_memory", "note edit", "note edits"},
		{"forget_memory", "note removal", "note removals"},
		{"wonder", "question", "questions"},
		{"job_start", "job submission", "job submissions"},
		{"job_status", "status query", "status queries"},
		{"job_collect", "collection call", "collection calls"},
		{"job_cancel", "cancel call", "cancel calls"},
		{"board_read", "board lookup", "board lookups"},
		{"board_post", "post attempt", "post attempts"},
		{"finish", "finish call", "finish calls"},
		{"other", "other call", "other calls"},
	} {
		if n := r.Actions[item.key]; n > 0 {
			parts = append(parts, Plural(n, item.one, item.many))
		}
	}
	if len(parts) == 0 {
		if len(r.Actions) > 0 {
			return "See the raw activity for tool details."
		}
		return "No tool actions were recorded."
	}
	return strings.Join(parts, " · ")
}

func (r freeRecord) Ending() string {
	switch r.End {
	case "finish":
		return "Gochu called finish."
	case "text_stop":
		return "A text reply ended the session."
	case "reasoning_only":
		return "The model stopped after generating reasoning only."
	case "empty_stop":
		return "The model returned an empty response."
	case "truncated":
		return "Generation reached its length limit. The harness ended the session."
	case "turn_limit":
		return "The session reached its model turn limit."
	case "tool_limit":
		return "The session reached its tool call limit."
	case "step_budget":
		return "The session reached its step limit."
	case "token_budget":
		return "The session reached its token limit."
	case "interrupted":
		return "The run was interrupted."
	case "timeout":
		return "The session ran out of time."
	case "paused":
		return "The harness paused the run."
	case "stopped":
		return "The harness stopped the run."
	case "model_error":
		return "The model request failed or the response was incomplete."
	case "failed":
		return "The harness recorded an error."
	}
	return "See the session ledger for the recorded status."
}

func activePhase(status string) bool {
	switch status {
	case "running", "restoring", "thinking", "acting", "repairing", "paused":
		return true
	}
	return false
}

func sessionState(s gochujang.Session) string {
	if activePhase(s.Status) {
		if deref(s.EndedAt) != "" {
			return "ended · final status unconfirmed"
		}
		return "last recorded as " + StatusLabel(s.Status)
	}
	if v := freeSession(s); v != nil {
		switch v.Record.End {
		case "truncated":
			return "generation cut short"
		case "text_stop":
			return "ended with text"
		case "finish":
			return "called finish"
		case "reasoning_only":
			return "reasoning only"
		case "empty_stop":
			return "empty response"
		case "turn_limit":
			return "turn limit"
		case "tool_limit":
			return "tool limit"
		}
	}
	return StatusLabel(s.Status)
}

func stepOutcome(s gochujang.Step) string {
	var d struct {
		Kind       string `json:"response_kind"`
		ToolFailed *bool  `json:"tool_failed"`
		JobStart   int    `json:"job_pending_at_start"`
		JobReturn  int    `json:"job_pending_at_return"`
	}
	if json.Unmarshal(s.Detail, &d) == nil {
		if s.Phase == "action" && d.ToolFailed != nil && *d.ToolFailed {
			return "tool error"
		}
		if s.Phase == "model" && s.Kind == "chat" {
			switch d.Kind {
			case "tool_request":
				if d.JobReturn > 0 {
					return "requested tools · job still pending"
				}
				if d.JobStart > 0 {
					return "requested tools · job became ready"
				}
				return "requested tools"
			case "text_stop":
				return "text reply"
			case "reasoning_only":
				return "reasoning only"
			case "empty_stop":
				return "empty response"
			case "truncated":
				return "length limit"
			case "missing_tool", "unknown_end":
				return "incomplete response"
			}
		}
	}
	return StatusLabel(s.Status)
}

// Only show text that is already in a published, successful action step.
// Never fetch a private pad or turn model output into HTML or Markdown.
func boardPost(s gochujang.Step) string {
	if s.Phase != "action" || s.Kind != "board_post" || s.Status != "completed" {
		return ""
	}
	var detail struct {
		Failed *bool  `json:"tool_failed"`
		Args   string `json:"args"`
	}
	var args struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(s.Detail, &detail) != nil || detail.Failed == nil || *detail.Failed ||
		json.Unmarshal([]byte(detail.Args), &args) != nil || len(args.Text) > 512 {
		return ""
	}
	return args.Text
}
