package judge

import (
	"math"
	"slices"

	"github.com/umpty/slowproof/internal/record"
)

const (
	hoursPerDay      = 24
	windowHours      = 5
	windowMinResults = 5
	windowShare      = 0.6
	wilsonZ          = 1.96
	bitsPerMbit      = 1_000_000
	pair             = 2
	four             = 4
	decimalShift     = 10
)

// HourStat is what the counted results of one hour of the day were.
type HourStat struct {
	N      int
	Median int64
}

// Window is a stretch of hours that holds most of the results below the minimum speed.
type Window struct {
	From  int
	To    int
	Count int
	Of    int
}

// Series is every counted (or every set aside) result of one direction.
type Series struct {
	N             int
	Lowest        int64
	Median        int64
	Highest       int64
	AtLeastMax    int
	AtLeastNormal int
	AtLeastMin    int
	Days          int
	BelowMinDays  int
	// PortKbit is the payload speed of the slowest port among these results, in kbit/s.
	PortKbit int64
	Window   *Window
	Hours    [hoursPerDay]HourStat
}

// Summary is everything the report states about the runs of a period.
type Summary struct {
	Tally       Tally
	Contract    *record.Contract
	FirstDay    string
	LastDay     string
	Days        int
	Attempts    int
	DataBytes   int64
	CountedDown Series
	CountedUp   Series
	AsideDown   Series
	AsideUp     Series
	// Outside is what the record holds beyond the period of this summary.
	Outside Outside
}

type sample struct {
	run *record.Run
	bps int64
}

// Summarize judges the runs and measures what the counted ones show.
func Summarize(runs []record.Run, contract *record.Contract) Summary {
	tally := Count(runs, map[int64]*record.Contract{contract.ID: contract})
	summary := Summary{Tally: tally, Contract: contract}

	var countedDown, countedUp, asideDown, asideUp []sample

	days := make(map[string]bool)

	for index := range runs {
		run := &runs[index]
		summary.note(run, days)

		switch Judge(run, contract).Group {
		case GroupCounted:
			countedDown = append(countedDown, sample{run, run.DownBps})
			countedUp = append(countedUp, sample{run, run.UpBps})
		case GroupSetAside, GroupOtherTraffic:
			asideDown = append(asideDown, sample{run, run.DownBps})
			asideUp = append(asideUp, sample{run, run.UpBps})
		case GroupManual, GroupNotMeasured, GroupFailed:
		}
	}

	summary.Days = len(days)
	summary.CountedDown = series(countedDown, contract.Down)
	summary.CountedUp = series(countedUp, contract.Up)
	summary.AsideDown = series(asideDown, contract.Down)
	summary.AsideUp = series(asideUp, contract.Up)

	return summary
}

// note adds what one run says about the period: its days, the data it took and whether it was an attempt.
func (summary *Summary) note(run *record.Run, days map[string]bool) {
	summary.DataBytes += run.DataBytes

	if summary.FirstDay == "" || run.Day < summary.FirstDay {
		summary.FirstDay = run.Day
	}

	if run.Day > summary.LastDay {
		summary.LastDay = run.Day
	}

	if run.Origin == record.OriginPlan && (run.State == record.StateDone || run.State == record.StateFailed) {
		summary.Attempts++
		days[run.Day] = true
	}
}

// Bps is a promised speed in kbit/s as bit/s. The promise is the speed of the payload.
func Bps(kbit int64) int64 {
	return kbit * bitsPerKilobit
}

func series(samples []sample, promised record.Speeds) Series {
	var result Series

	if len(samples) == 0 {
		return result
	}

	maxBps := Bps(promised.Max)
	normalBps := Bps(promised.Normal)
	minBps := Bps(promised.Min)
	days := make(map[string]bool)
	belowDays := make(map[string]bool)
	perHour := make([][]int64, hoursPerDay)
	below := make([]int, 0, len(samples))
	speeds := make([]int64, 0, len(samples))

	for _, one := range samples {
		speeds = append(speeds, one.bps)
		days[one.run.Day] = true

		result.PortKbit = slowerPort(result.PortKbit, one.run.Around.LinkMbit)
		hour := one.run.At.Hour()
		perHour[hour] = append(perHour[hour], one.bps)

		if one.bps >= maxBps {
			result.AtLeastMax++
		}

		if one.bps >= normalBps {
			result.AtLeastNormal++
		}

		if one.bps >= minBps {
			result.AtLeastMin++
		}

		if one.bps < minBps {
			belowDays[one.run.Day] = true

			below = append(below, hour)
		}
	}

	slices.Sort(speeds)
	result.N = len(speeds)
	result.Lowest = speeds[0]
	result.Highest = speeds[len(speeds)-1]
	result.Median = median(speeds)
	result.Days = len(days)
	result.BelowMinDays = len(belowDays)
	result.Window = clusterWindow(below)

	for hour, values := range perHour {
		slices.Sort(values)

		result.Hours[hour] = HourStat{N: len(values), Median: median(values)}
	}

	return result
}

func median(sorted []int64) int64 {
	switch count := len(sorted); {
	case count == 0:
		return 0
	case count%2 == 1:
		return sorted[count/2]
	default:
		return (sorted[count/2-1] + sorted[count/2]) / pair
	}
}

// clusterWindow finds the stretch of at most windowHours hours that holds most of the given hours, and says so
// only when that is a clear majority of enough results.
func clusterWindow(hours []int) *Window {
	if len(hours) < windowMinResults {
		return nil
	}

	var counts [hoursPerDay]int

	for _, hour := range hours {
		counts[hour]++
	}

	best, bestFrom := 0, 0

	for from := 0; from+windowHours <= hoursPerDay; from++ {
		total := 0
		for hour := from; hour < from+windowHours; hour++ {
			total += counts[hour]
		}

		if total > best {
			best, bestFrom = total, from
		}
	}

	if float64(best) < windowShare*float64(len(hours)) {
		return nil
	}

	first, last := bestFrom, bestFrom+windowHours-1
	for counts[first] == 0 {
		first++
	}

	for counts[last] == 0 {
		last--
	}

	return &Window{From: first, To: last + 1, Count: best, Of: len(hours)}
}

// Wilson is the 95 percent interval of a share of n, as fractions. It is wide for few results on purpose.
func Wilson(hits, total int) (low, high float64) {
	if total == 0 {
		return 0, 1
	}

	count := float64(total)
	share := float64(hits) / count
	square := wilsonZ * wilsonZ
	centre := (share + square/(pair*count)) / (1 + square/count)
	spread := wilsonZ * math.Sqrt(share*(1-share)/count+square/(four*count*count)) / (1 + square/count)

	return max(0, centre-spread), min(1, centre+spread)
}

// Mbit writes a speed in bit/s as Mbit/s with at most one decimal.
func Mbit(bps int64) float64 {
	return math.Round(float64(bps)/bitsPerMbit*decimalShift) / decimalShift
}

// Outside is what the record holds that is not in the period of a report.
type Outside struct {
	Runs        int
	FirstDay    string
	LastDay     string
	Counted     int
	ReachedDown int
	ReachedUp   int
}

// OutsideOf describes runs that a report does not hold, each judged under its own contract: how many there are,
// from when to when, and how many of the counted ones reached the normal speed.
func OutsideOf(runs []record.Run, contracts map[int64]*record.Contract) Outside {
	var outside Outside

	for index := range runs {
		run := &runs[index]
		outside.Runs++

		if outside.FirstDay == "" || run.Day < outside.FirstDay {
			outside.FirstDay = run.Day
		}

		if run.Day > outside.LastDay {
			outside.LastDay = run.Day
		}

		contract := contracts[run.ContractID]
		if contract == nil || Judge(run, contract).Group != GroupCounted {
			continue
		}

		outside.Counted++

		if run.DownBps >= Bps(contract.Down.Normal) {
			outside.ReachedDown++
		}

		if run.UpBps >= Bps(contract.Up.Normal) {
			outside.ReachedUp++
		}
	}

	return outside
}

// slowerPort keeps the lower of the payload speed so far and that of a port, unless the speed of the port is unknown.
func slowerPort(sofar int64, linkMbit int) int64 {
	if linkMbit <= 0 {
		return sofar
	}

	port := PortPayloadKbit(linkMbit)
	if sofar == 0 || port < sofar {
		return port
	}

	return sofar
}
