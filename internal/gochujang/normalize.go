package gochujang

import (
	"encoding/json"
	"fmt"
	"strings"
)

var activeSessionStatuses = map[string]bool{
	"running":   true,
	"restoring": true,
	"thinking":  true,
	"acting":    true,
	"repairing": true,
	"paused":    true,
}

func (s Session) IsActive() bool {
	return s.EndedAt == nil && activeSessionStatuses[s.Status]
}

func (s Session) ProvenanceLabel() string {
	switch s.Provenance {
	case "real":
		return "Real session"
	case "mock":
		return "Mock/plumbing session"
	case "calibration":
		return "Calibration session"
	case "":
		return "Provenance unknown"
	default:
		return strings.Title(s.Provenance) + " session"
	}
}

func ParseStatus(raw json.RawMessage) (*StatusData, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s StatusData
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func ParseOrigin(raw json.RawMessage) Origin {
	var o Origin
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &o)
	}
	return o
}

type ToolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type StepDetail struct {
	IsModelText bool
	Content     string
	Reasoning   string
	ToolCalls   []ToolCall
	Args        string
	Result      string
	Code        string
	Stdout      string
	Stderr      string
	ExitCode    *int
	WallTime    *float64
	TimedOut    bool
	Latency     json.RawMessage
	Usage       json.RawMessage
	Raw         json.RawMessage
}

func ParseStepDetail(step Step) StepDetail {
	d := StepDetail{IsModelText: step.DetailIsModelText, Raw: step.Detail}
	if len(step.Detail) == 0 || string(step.Detail) == "null" {
		return d
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(step.Detail, &fields); err != nil {
		return d
	}
	if step.DetailIsModelText {
		d.Content = rawString(fields["content"])
		d.Reasoning = rawString(fields["reasoning_excerpt"])
		d.Latency = fields["latency"]
		d.Usage = fields["usage"]
		if tc, ok := fields["tool_calls"]; ok {
			_ = json.Unmarshal(tc, &d.ToolCalls)
		}
		return d
	}

	d.Args = rawJSONText(fields["args"])
	d.Result = rawJSONText(fields["result"])
	d.Code = extractString(d.Args, "code")
	d.Stdout = extractString(d.Result, "stdout")
	d.Stderr = extractString(d.Result, "stderr")
	d.ExitCode = extractInt(d.Result, "exit_code")
	d.WallTime = extractFloat(d.Result, "wall_time")
	d.TimedOut = extractBool(d.Result, "timed_out")
	return d
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return ""
}

func rawJSONText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// The API stores args/result as JSON strings; unwrap one layer when present.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var v any
	if err := json.Unmarshal(raw, &v); err == nil {
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b)
	}
	return string(raw)
}

func extractString(text, key string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func extractInt(text, key string) *int {
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return nil
	}
	if v, ok := m[key].(float64); ok {
		i := int(v)
		return &i
	}
	return nil
}

func extractFloat(text, key string) *float64 {
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return nil
	}
	if v, ok := m[key].(float64); ok {
		return &v
	}
	return nil
}

func extractBool(text, key string) bool {
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return false
	}
	v, _ := m[key].(bool)
	return v
}

func Values(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode object: %w", err)
	}
	return m, nil
}

func Pretty(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}
