package report

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"strings"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

const (
	chartWidth    = 640.0
	chartHeight   = 320.0
	marginLeft    = 64.0
	marginRight   = 16.0
	marginTop     = 52.0
	marginBottom  = 40.0
	headroom      = 1.05
	dotRadius     = 4.0
	tickGap       = 6.0
	labelDrop     = 12.0
	hoursInDay    = 24
	barInset      = 1.5
	halfStep      = 2.0
	axisGap       = 8.0
	titleY        = 20.0
	legendY       = 40.0
	decimalBase   = 10.0
	significant   = 2
	hoursLabelled = 6
	legendLift    = 5.0
	legendGap     = 6.0
	legendStep    = 150.0
)

type scale struct {
	top   float64
	first int64
	last  int64
	plotW float64
	plotH float64
}

func (s *scale) y(bps float64) float64 {
	return marginTop + s.plotH - bps/s.top*s.plotH
}

func (s *scale) x(at int64) float64 {
	if s.last == s.first {
		return marginLeft + s.plotW/halfStep
	}

	return marginLeft + float64(at-s.first)/float64(s.last-s.first)*s.plotW
}

// niceTop rounds a value up to two significant digits, so that the axis ends a little above the highest value.
func niceTop(value float64) float64 {
	if value <= 0 {
		return 1
	}

	step := math.Pow(decimalBase, math.Floor(math.Log10(value))-(significant-1))

	return math.Ceil(value/step) * step
}

func newScale(highest float64) scale {
	return scale{top: niceTop(highest * headroom), plotW: chartWidth - marginLeft - marginRight, plotH: chartHeight - marginTop - marginBottom}
}

func speedOf(run *record.Run, which way) int64 {
	if which == down {
		return run.DownBps
	}

	return run.UpBps
}

func open(title string) *strings.Builder {
	var out strings.Builder

	fmt.Fprintf(&out, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, chartWidth, chartHeight, html.EscapeString(title))
	fmt.Fprintf(&out, `<text class="title" x="%.0f" y="%.0f">%s (%s)</text>`, marginLeft-axisGap, titleY, html.EscapeString(title), labelMbit)

	return &out
}

func legend(out *strings.Builder, text *Words) {
	x := marginLeft - axisGap

	for _, entry := range []struct{ class, name string }{{"dot", text.LegendCounted}, {"dot aside", text.LegendAside}} {
		fmt.Fprintf(out, `<circle class="%s" cx="%.0f" cy="%.0f" r="%.0f"/><text class="tick" x="%.0f" y="%.0f">%s</text>`,
			entry.class, x+dotRadius, legendY-legendLift, dotRadius, x+2*dotRadius+legendGap, legendY, html.EscapeString(entry.name))
		x += legendStep
	}
}

// speedChart draws every finished run as a dot: counted ones filled, the others open.
func speedChart(text *Words, runs []record.Run, contract *record.Contract, which way) template.HTML {
	promised := contract.Up
	if which == down {
		promised = contract.Down
	}

	var finished []*record.Run

	highest := float64(judge.Bps(promised.Max))

	for index := range runs {
		run := &runs[index]
		if run.State == record.StateDone && run.Origin == record.OriginPlan {
			finished = append(finished, run)
			highest = math.Max(highest, float64(speedOf(run, which)))
		}
	}

	if len(finished) == 0 {
		return ""
	}

	sc := newScale(highest)
	sc.first, sc.last = finished[0].At.Unix(), finished[len(finished)-1].At.Unix()

	out := open(text.ChartSpeed)
	legend(out, text)
	axes(out, text, &sc, &promised)

	for _, run := range finished {
		class := "dot"
		if judge.Judge(run, contract).Group != judge.GroupCounted {
			class = "dot aside"
		}

		fmt.Fprintf(out, `<circle class="%s" cx="%.1f" cy="%.1f" r="%.1f"/>`, class, sc.x(run.At.Unix()), sc.y(float64(speedOf(run, which))), dotRadius)
	}

	levelNames(out, text, &sc, &promised)
	fmt.Fprintf(out, `<text class="tick" x="%.1f" y="%.1f">%s</text>`, marginLeft, chartHeight-labelDrop, html.EscapeString(text.Date(finished[0].Day)))
	fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">%s</text>`, chartWidth-marginRight, chartHeight-labelDrop, html.EscapeString(text.Date(finished[len(finished)-1].Day)))
	out.WriteString(`</svg>`)

	return template.HTML(out.String()) //nolint:gosec // every value in it is a number or was escaped above
}

// axes draws the floor, the top of the scale and the two promised speeds. Their names come last, over the results.
func axes(out *strings.Builder, text *Words, sc *scale, promised *record.Speeds) {
	fmt.Fprintf(out, `<line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, marginLeft, sc.y(0), chartWidth-marginRight, sc.y(0))
	fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">0</text>`, marginLeft-axisGap, sc.y(0)+tickGap)
	fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">%s</text>`, marginLeft-axisGap, sc.y(sc.top)+tickGap, text.Mbit(int64(sc.top)))

	for _, line := range []struct {
		name string
		kbit int64
	}{{text.AxisNormal, promised.Normal}, {text.AxisMin, promised.Min}} {
		bps := float64(judge.Bps(line.kbit))
		fmt.Fprintf(out, `<line class="level" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, marginLeft, sc.y(bps), chartWidth-marginRight, sc.y(bps))
	}
}

// levelNames writes the names of the two promised speeds on the colour of the page, so that results never hide them.
func levelNames(out *strings.Builder, text *Words, sc *scale, promised *record.Speeds) {
	for _, line := range []struct {
		name string
		kbit int64
	}{{text.AxisNormal, promised.Normal}, {text.AxisMin, promised.Min}} {
		fmt.Fprintf(out, `<text class="tick end name" x="%.1f" y="%.1f">%s %s</text>`,
			chartWidth-marginRight, sc.y(float64(judge.Bps(line.kbit)))-tickGap, html.EscapeString(line.name), text.Kbit(line.kbit))
	}
}

// hourChart shows the median of the counted results for each hour of the day.
func hourChart(text *Words, series *judge.Series, promised *record.Speeds) template.HTML {
	if series.N == 0 {
		return ""
	}

	highest := float64(judge.Bps(promised.Max))
	for _, hour := range series.Hours {
		highest = math.Max(highest, float64(hour.Median))
	}

	sc := newScale(highest)
	step := sc.plotW / hoursInDay

	out := open(text.ChartHour)
	axes(out, text, &sc, promised)

	for hour, stat := range series.Hours {
		if stat.N == 0 {
			continue
		}

		top := sc.y(float64(stat.Median))
		fmt.Fprintf(out, `<rect class="bar" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`, marginLeft+float64(hour)*step+barInset, top, step-2*barInset, sc.y(0)-top)
	}

	levelNames(out, text, &sc, promised)

	for _, hour := range []int{0, hoursLabelled, 2 * hoursLabelled, 3 * hoursLabelled} {
		fmt.Fprintf(out, `<text class="tick" x="%.1f" y="%.1f">%02d %s</text>`, marginLeft+float64(hour)*step, chartHeight-labelDrop, hour, html.EscapeString(text.AxisHour))
	}

	out.WriteString(`</svg>`)

	return template.HTML(out.String()) //nolint:gosec // every value in it is a number or was escaped above
}
