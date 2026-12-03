package chart

import (
	"strings"
	"testing"
)

func TestProbeFigure(t *testing.T) {
	points := []Point{
		{X: 0, Y: 0, Y1: -0.16, Y2: 0.14, Session: "S-1111111111111111", ID: "OBS-0000000000000001"},
		{X: 1, Y: 0, Y1: 1.31, Y2: 0.51, Session: "S-2222222222222222", ID: "OBS-0000000000000002"},
	}
	series := []Series{
		{Key: "S-1111111111111111", Label: "first", Class: "probe-dot-a"},
		{Key: "S-2222222222222222", Label: "second", Class: "probe-dot-b probe-square"},
	}
	out := string(ProbeFigure(points, series))
	for _, want := range []string{"<svg", "probe-dot-a", "probe-dot-b", "<figcaption>", "first"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if ProbeFigure(nil, nil) != "" {
		t.Fatal("empty data should render nothing")
	}
}
