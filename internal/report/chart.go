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
	chartWidth   = 720.0
	chartHeight  = 260.0
	marginLeft   = 56.0
	marginRight  = 12.0
	marginTop    = 14.0
	marginBottom = 34.0
	headroom     = 1.08
	dotRadius    = 3.2
	tickGap      = 4.0
	labelDrop    = 8.0
	labelHours   = 6
	hoursInDay   = 24
	barInset     = 2.0
	barNarrowing = 4.0
	decimalBase  = 10.0
	halfStep     = 2.0
	axisGap      = 6.0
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

func niceTop(value float64) float64 {
	if value <= 0 {
		return 1
	}

	magnitude := math.Pow(decimalBase, math.Floor(math.Log10(value)))
	for _, step := range []float64{1, 2, 2.5, 5, decimalBase} {
		if step*magnitude >= value {
			return step * magnitude
		}
	}

	return decimalBase * magnitude
}

func speedOf(run *record.Run, which way) int64 {
	if which == down {
		return run.DownBps
	}

	return run.UpBps
}

// speedChart draws every finished run as a dot: counted ones filled, set aside ones open.
func speedChart(text *Words, runs []record.Run, contract *record.Contract, which way) template.HTML {
	promised, share := contract.Up, contract.SharePercent
	if which == down {
		promised = contract.Down
	}

	var finished []*record.Run

	highest := float64(judge.PayloadBps(promised.Max, share))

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

	sc := scale{top: niceTop(highest * headroom), plotW: chartWidth - marginLeft - marginRight, plotH: chartHeight - marginTop - marginBottom}
	sc.first, sc.last = finished[0].At.Unix(), finished[len(finished)-1].At.Unix()

	var out strings.Builder

	fmt.Fprintf(&out, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, chartWidth, chartHeight, html.EscapeString(text.Chartspeed))
	axes(&out, text, &sc, &promised, share)

	for _, run := range finished {
		class := "dot"
		if judge.Judge(run, contract).Group != judge.GroupCounted {
			class = "dot aside"
		}

		fmt.Fprintf(&out, `<circle class="%s" cx="%.1f" cy="%.1f" r="%.1f"/>`, class, sc.x(run.At.Unix()), sc.y(float64(speedOf(run, which))), dotRadius)
	}

	fmt.Fprintf(&out, `<text class="tick" x="%.1f" y="%.1f">%s</text>`, marginLeft, chartHeight-labelDrop, html.EscapeString(finished[0].Day))
	fmt.Fprintf(&out, `<text class="tick end" x="%.1f" y="%.1f">%s</text>`, chartWidth-marginRight, chartHeight-labelDrop, html.EscapeString(finished[len(finished)-1].Day))
	out.WriteString(`</svg>`)

	return template.HTML(out.String()) //nolint:gosec // every value in it is a number or was escaped above
}

func axes(out *strings.Builder, text *Words, sc *scale, promised *record.Speeds, share int) {
	fmt.Fprintf(out, `<line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, marginLeft, sc.y(0), chartWidth-marginRight, sc.y(0))
	fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">0</text>`, marginLeft-axisGap, sc.y(0)+tickGap)
	fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">%s</text>`, marginLeft-axisGap, sc.y(sc.top)+tickGap, mbit(int64(sc.top)))

	for _, line := range []struct {
		name  string
		speed int64
	}{{text.Axisnormal, promised.Normal}, {text.Axismin, promised.Min}} {
		bps := float64(judge.PayloadBps(line.speed, share))
		fmt.Fprintf(out, `<line class="level" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, marginLeft, sc.y(bps), chartWidth-marginRight, sc.y(bps))
		fmt.Fprintf(out, `<text class="tick end" x="%.1f" y="%.1f">%s</text>`, marginLeft-axisGap, sc.y(bps)+tickGap, mbit(int64(bps)))
	}
}

// hourChart shows the median of the counted results for each hour of the day.
func hourChart(text *Words, series *judge.Series, promised *record.Speeds, share int) template.HTML {
	if series.N == 0 {
		return ""
	}

	highest := float64(judge.PayloadBps(promised.Max, share))
	for _, hour := range series.Hours {
		highest = math.Max(highest, float64(hour.Median))
	}

	sc := scale{top: niceTop(highest * headroom), plotW: chartWidth - marginLeft - marginRight, plotH: chartHeight - marginTop - marginBottom}
	step := sc.plotW / hoursInDay

	var out strings.Builder

	fmt.Fprintf(&out, `<svg class="chart" viewBox="0 0 %.0f %.0f" role="img" aria-label="%s">`, chartWidth, chartHeight, html.EscapeString(text.Charthour))
	axes(&out, text, &sc, promised, share)

	for hour, stat := range series.Hours {
		if stat.N == 0 {
			continue
		}

		top := sc.y(float64(stat.Median))
		fmt.Fprintf(&out, `<rect class="bar" x="%.1f" y="%.1f" width="%.1f" height="%.1f"/>`, marginLeft+float64(hour)*step+barInset, top, step-barNarrowing, sc.y(0)-top)
	}

	for _, hour := range []int{0, labelHours, 2 * labelHours, 3 * labelHours} {
		fmt.Fprintf(&out, `<text class="tick" x="%.1f" y="%.1f">%02d:00</text>`, marginLeft+float64(hour)*step, chartHeight-labelDrop, hour)
	}

	out.WriteString(`</svg>`)

	return template.HTML(out.String()) //nolint:gosec // every value in it is a number or was escaped above
}
