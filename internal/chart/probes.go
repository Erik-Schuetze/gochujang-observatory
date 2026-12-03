// Package chart renders small, data-backed SVG figures. The only figure in v1
// is the synthetic-probe record: four small multiples showing recorded inputs
// against recorded outputs. It draws raw observations, not a fitted surface.
package chart

import (
	"fmt"
	"html/template"
	"math"
	"strings"
)

type Point struct {
	X, Y, Y1, Y2 float64
	Session      string
	ID           string
}

type Series struct {
	Key   string
	Label string
	Class string
}

func ProbeFigure(points []Point, series []Series) template.HTML {
	if len(points) < 2 {
		return ""
	}
	yMin, yMax := math.Inf(1), math.Inf(-1)
	for _, p := range points {
		for _, v := range []float64{p.Y1, p.Y2} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			yMin = math.Min(yMin, v)
			yMax = math.Max(yMax, v)
		}
	}
	if math.IsInf(yMin, 0) || math.IsInf(yMax, 0) {
		return ""
	}
	if yMax-yMin < 0.2 {
		yMin -= 0.2
		yMax += 0.2
	}
	pad := (yMax - yMin) * 0.10
	yMin -= pad
	yMax += pad

	// Stable drawing order by session so later sessions sit on top.
	classFor := map[string]string{}
	for _, s := range series {
		classFor[s.Key] = s.Class
	}

	const (
		width  = 760.0
		height = 560.0
		left   = 52.0
		top    = 28.0
		right  = 14.0
		bottom = 36.0
		gapX   = 38.0
		gapY   = 42.0
	)
	panelW := (width - left - right - gapX) / 2
	panelH := (height - top - bottom - gapY) / 2
	xDomain := 1.08

	var b strings.Builder
	b.WriteString(`<figure class="probe-figure">`)
	b.WriteString(`<svg viewBox="0 0 760 560" role="img" aria-labelledby="probe-title probe-desc">`)
	b.WriteString(`<title id="probe-title">Recorded synthetic probe draws</title>`)
	b.WriteString(`<desc id="probe-desc">Four scatter panels of recorded probe inputs and outputs from the synthetic calibration world. Circles and squares distinguish sessions.</desc>`)

	type panelSpec struct {
		title string
		xLab  string
		yLab  string
		xOf   func(Point) float64
		yOf   func(Point) float64
	}
	panels := []panelSpec{
		{"y₁ against x", "x", "y₁", func(p Point) float64 { return p.X }, func(p Point) float64 { return p.Y1 }},
		{"y₁ against y", "y", "y₁", func(p Point) float64 { return p.Y }, func(p Point) float64 { return p.Y1 }},
		{"y₂ against x", "x", "y₂", func(p Point) float64 { return p.X }, func(p Point) float64 { return p.Y2 }},
		{"y₂ against y", "y", "y₂", func(p Point) float64 { return p.Y }, func(p Point) float64 { return p.Y2 }},
	}

	for i, spec := range panels {
		col := i % 2
		row := i / 2
		px := left + float64(col)*(panelW+gapX)
		py := top + float64(row)*(panelH+gapY)
		plotW := panelW
		plotH := panelH - 24 // room for title/axis labels

		xScale := func(v float64) float64 {
			return px + (v+xDomain)/(2*xDomain)*plotW
		}
		yScale := func(v float64) float64 {
			return py + 18 + (1-(v-yMin)/(yMax-yMin))*plotH
		}

		b.WriteString(`<g class="probe-panel">`)
		fmt.Fprintf(&b, `<text class="probe-title" x="%.1f" y="%.1f">%s</text>`, px, py+11, template.HTMLEscapeString(spec.title))

		// Horizontal grid at output ticks.
		for t := 0; t <= 4; t++ {
			v := yMin + (yMax-yMin)*float64(t)/4
			y := yScale(v)
			fmt.Fprintf(&b, `<line class="probe-grid" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, px, y, px+plotW, y)
			fmt.Fprintf(&b, `<text class="probe-tick probe-tick-y" x="%.1f" y="%.1f">%s</text>`, px-6, y+3, shortNum(v))
		}
		// Vertical grid at -1, 0, 1.
		for _, v := range []float64{-1, 0, 1} {
			x := xScale(v)
			fmt.Fprintf(&b, `<line class="probe-grid probe-grid-x" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, x, py+18, x, py+18+plotH)
			fmt.Fprintf(&b, `<text class="probe-tick" x="%.1f" y="%.1f">%s</text>`, x, py+18+plotH+14, shortNum(v))
		}
		// Axes at zero where visible.
		if yMin <= 0 && yMax >= 0 {
			y0 := yScale(0)
			fmt.Fprintf(&b, `<line class="probe-axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, px, y0, px+plotW, y0)
		}
		x0 := xScale(0)
		fmt.Fprintf(&b, `<line class="probe-axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, x0, py+18, x0, py+18+plotH)

		for _, p := range points {
			xv, yv := spec.xOf(p), spec.yOf(p)
			if math.IsNaN(xv) || math.IsNaN(yv) || math.IsInf(xv, 0) || math.IsInf(yv, 0) {
				continue
			}
			cx, cy := xScale(xv), yScale(yv)
			cls := classFor[p.Session]
			if cls == "" {
				cls = "probe-dot-a"
			}
			title := fmt.Sprintf("x=%s y=%s y1=%s y2=%s · %s", shortNum(p.X), shortNum(p.Y), shortNum(p.Y1), shortNum(p.Y2), p.ID)
			if strings.Contains(cls, "square") {
				fmt.Fprintf(&b, `<rect class="probe-dot %s" x="%.1f" y="%.1f" width="5" height="5"><title>%s</title></rect>`, cls, cx-2.5, cy-2.5, template.HTMLEscapeString(title))
			} else {
				fmt.Fprintf(&b, `<circle class="probe-dot %s" cx="%.1f" cy="%.1f" r="3.2"><title>%s</title></circle>`, cls, cx, cy, template.HTMLEscapeString(title))
			}
		}

		fmt.Fprintf(&b, `<text class="probe-axis-label" x="%.1f" y="%.1f">%s</text>`, px+plotW-4, py+18+plotH+14, template.HTMLEscapeString(spec.xLab))
		b.WriteString(`</g>`)
	}

	b.WriteString(`</svg>`)
	b.WriteString(`<figcaption><span class="fig-label">Fig. 01</span> Raw synthetic probe draws from the recorded sessions, plotted without a fitted surface. Each panel uses the same recorded inputs and outputs; circles and squares distinguish sessions.</figcaption>`)
	b.WriteString(`<div class="probe-legend">`)
	for _, s := range series {
		fmt.Fprintf(&b, `<span class="probe-key"><span class="probe-swatch %s"></span>%s</span>`, template.HTMLEscapeString(s.Class), template.HTMLEscapeString(s.Label))
	}
	b.WriteString(`</div>`)
	b.WriteString(`</figure>`)
	return template.HTML(b.String())
}

func shortNum(v float64) string {
	if math.Abs(v) >= 10 {
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.2f", v)
}
