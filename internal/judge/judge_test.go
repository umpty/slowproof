package judge_test

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

func contract() *record.Contract {
	return &record.Contract{
		ID:   1,
		Down: record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000},
		Up:   record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000},
	}
}

func quiet() record.Run {
	return record.Run{
		ContractID: 1,
		Origin:     record.OriginPlan,
		State:      record.StateDone,
		DownBps:    900_000_000,
		UpBps:      90_000_000,
		Around: record.Surroundings{
			Link: record.LinkEthernet, LinkMbit: 1000, CPUBefore: 3, CPUDuring: 9,
			IdleRx: 1000, IdleTx: 1000, IdleAfterRx: 1000, IdleAfterTx: 1000, ForeignDown: 2000, ForeignUp: 2000,
		},
	}
}

func TestEveryDisturbanceSetsARunAside(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		change func(*record.Surroundings)
		reason judge.Reason
	}{
		{"wifi", func(a *record.Surroundings) { a.Link = record.LinkWiFi }, judge.ReasonWiFi},
		{"vpn", func(a *record.Surroundings) { a.Link = record.LinkVPN }, judge.ReasonVPN},
		{"other link", func(a *record.Surroundings) { a.Link = record.LinkOther }, judge.ReasonLinkOther},
		{"unknown link", func(a *record.Surroundings) { a.Link = record.LinkUnknown }, judge.ReasonLinkUnknown},
		{"link kind that does not exist", func(a *record.Surroundings) { a.Link = "carrier pigeon" }, judge.ReasonLinkUnknown},
		{"link speed unknown", func(a *record.Surroundings) { a.LinkMbit = 0 }, judge.ReasonLinkSpeedUnknown},
		{"port too slow", func(a *record.Surroundings) { a.LinkMbit = 100 }, judge.ReasonLinkSlow},
		{"port at the edge", func(a *record.Surroundings) { a.LinkMbit = 850 }, judge.ReasonLinkSlow},
		{"cpu busy before", func(a *record.Surroundings) { a.CPUBefore = 50 }, judge.ReasonCPUBusy},
		{"cpu busy during", func(a *record.Surroundings) { a.CPUDuring = 70 }, judge.ReasonCPUBusy},
		{"cpu unknown", func(a *record.Surroundings) { a.CPUBefore = record.Unknown }, judge.ReasonCPUUnknown},
		{"traffic during the test unknown", func(a *record.Surroundings) { a.ForeignUp = record.Unknown }, judge.ReasonTrafficUnknown},
		{"traffic after the test unknown", func(a *record.Surroundings) { a.IdleAfterRx = record.Unknown }, judge.ReasonTrafficUnknown},
		{"traffic unknown", func(a *record.Surroundings) { a.IdleRx = record.Unknown }, judge.ReasonTrafficUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			run := quiet()
			test.change(&run.Around)

			verdict := judge.Judge(&run, contract())
			if verdict.Group != judge.GroupSetAside || verdict.Primary() != test.reason {
				t.Errorf("got %+v, want set aside for %s", verdict, test.reason)
			}
		})
	}
}

func TestQuietWiredRunCounts(t *testing.T) {
	t.Parallel()

	run := quiet()
	if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupCounted || verdict.Primary() != "" {
		t.Errorf("got %+v", verdict)
	}

	run.Around.IdleRx = 40_000_000
	run.Around.LinkMbit = 860

	if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupCounted {
		t.Errorf("limits are inclusive of their edge: got %+v", verdict)
	}
}

func TestSpeedNeverDecidesTheGroup(t *testing.T) {
	t.Parallel()

	for _, speed := range []int64{0, 1, 50_000_000, 5_000_000_000} {
		run := quiet()
		run.DownBps, run.UpBps = speed, speed

		if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupCounted {
			t.Errorf("speed %d changed the group to %s", speed, verdict.Group)
		}
	}
}

func TestTrafficBeyondTheAllowanceHasItsOwnGroup(t *testing.T) {
	t.Parallel()

	for name, change := range map[string]func(*record.Surroundings){
		"during the download": func(a *record.Surroundings) { a.ForeignDown = 80_000_001 },
		"during the upload":   func(a *record.Surroundings) { a.ForeignUp = 8_000_001 },
		"before the test":     func(a *record.Surroundings) { a.IdleRx = 40_000_001 },
	} {
		run := quiet()
		change(&run.Around)

		verdict := judge.Judge(&run, contract())
		is(t, name+": group", verdict.Group, judge.GroupOtherTraffic)
		is(t, name+": a reason", len(verdict.Reasons), 1)
	}

	run := quiet()
	run.Around.ForeignDown = 80_000_000

	is(t, "at the limit of the allowance", judge.Judge(&run, contract()).Group, judge.GroupCounted)

	run.Around.ForeignDown, run.Around.Link = 900_000_000, record.LinkWiFi
	is(t, "traffic and Wi-Fi cannot be told apart", judge.Judge(&run, contract()).Group, judge.GroupSetAside)
}

func TestPortThatCannotShowTheUploadIsSetAside(t *testing.T) {
	t.Parallel()

	slowUp := &record.Contract{ID: 1, Down: record.Speeds{Max: 100_000, Normal: 50_000, Min: 30_000}, Up: record.Speeds{Max: 100_000, Normal: 80_000, Min: 30_000}}
	run := quiet()
	run.Around.LinkMbit = 70

	verdict := judge.Judge(&run, slowUp)
	is(t, "group", verdict.Group, judge.GroupSetAside)
	is(t, "reason", verdict.Primary(), judge.ReasonLinkSlow)

	run.Around.LinkMbit = 86
	is(t, "a port that can show both", judge.Judge(&run, slowUp).Group, judge.GroupCounted)
}

func TestServerInTheHomeIsNotTheConnection(t *testing.T) {
	t.Parallel()

	for host, want := range map[string]judge.Group{
		"10.1.2.3": judge.GroupSetAside, "192.168.1.5": judge.GroupSetAside, "127.0.0.1": judge.GroupSetAside, "169.254.1.1": judge.GroupSetAside,
		"localhost": judge.GroupSetAside, "198.51.100.7": judge.GroupCounted, "": judge.GroupCounted, "test.example.org": judge.GroupCounted,
	} {
		run := quiet()
		run.ServerHost = host

		is(t, "server "+host, judge.Judge(&run, contract()).Group, want)
	}
}

func TestOtherGroups(t *testing.T) {
	t.Parallel()

	manual := quiet()
	manual.Origin = record.OriginManual

	missed := quiet()
	missed.State, missed.Reason = record.StateNotMeasured, record.ReasonMissed

	failed := quiet()
	failed.State, failed.Reason = record.StateFailed, record.ReasonTimeout
	failed.Around.ForeignDown, failed.Around.ForeignUp = record.Unknown, record.Unknown

	failedOnWiFi := failed
	failedOnWiFi.Around.Link = record.LinkWiFi

	running := quiet()
	running.State = record.StateRunning

	for _, test := range []struct {
		name    string
		run     record.Run
		group   judge.Group
		reasons int
	}{
		{"manual", manual, judge.GroupManual, 0},
		{"missed", missed, judge.GroupNotMeasured, 0},
		{"failed on a quiet cable", failed, judge.GroupFailed, 0},
		{"failed on wifi", failedOnWiFi, judge.GroupFailed, 1},
		{"never finished", running, judge.GroupFailed, 0},
	} {
		verdict := judge.Judge(&test.run, contract())
		if verdict.Group != test.group || len(verdict.Reasons) != test.reasons {
			t.Errorf("%s: got %+v", test.name, verdict)
		}
	}
}

func TestGroupsAddUpToTheRuns(t *testing.T) {
	t.Parallel()

	generator := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // invented data needs no secrecy
	links := []record.Link{record.LinkEthernet, record.LinkWiFi, record.LinkVPN, record.LinkOther, record.LinkUnknown}
	states := []record.State{record.StateDone, record.StateFailed, record.StateNotMeasured, record.StateRunning}

	runs := make([]record.Run, 5000)
	for index := range runs {
		run := quiet()
		run.Origin = []record.Origin{record.OriginPlan, record.OriginPlan, record.OriginManual}[generator.IntN(3)]
		run.State = states[generator.IntN(len(states))]
		run.Around.Link = links[generator.IntN(len(links))]
		run.Around.LinkMbit = generator.IntN(3) * 500
		run.Around.CPUBefore = float64(generator.IntN(110) - 5)
		run.Around.IdleRx = int64(generator.IntN(100_000_000)) - 1
		run.Reason = "x"
		runs[index] = run
	}

	tally := judge.Count(runs, map[int64]*record.Contract{1: contract()})
	if tally.Total != len(runs) || tally.Sum() != len(runs) {
		t.Fatalf("total %d, groups add up to %d, runs %d", tally.Total, tally.Sum(), len(runs))
	}

	for _, group := range judge.Groups() {
		if tally.Group[group] == 0 {
			t.Errorf("the generator never made group %s", group)
		}
	}

	if tally.Quiet+tally.Disturbed != tally.Group[judge.GroupFailed] {
		t.Error("failed runs are not split into quiet and disturbed")
	}

	for _, group := range []judge.Group{judge.GroupSetAside, judge.GroupFailed} {
		sum := 0
		for _, count := range tally.Reason[group] {
			sum += count
		}

		if sum != tally.Group[group] {
			t.Errorf("reasons of %s add up to %d of %d", group, sum, tally.Group[group])
		}
	}
}

func TestReasonsAreListedInFixedOrder(t *testing.T) {
	t.Parallel()

	run := quiet()
	run.Around = record.Surroundings{Link: record.LinkWiFi, CPUBefore: 99, IdleRx: 9_999_999_999, IdleTx: 0, ForeignDown: 0, ForeignUp: 0}

	got := judge.Disturbances(&run, contract())
	want := []judge.Reason{judge.ReasonWiFi, judge.ReasonCPUBusy, judge.ReasonTraffic}

	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if keys := judge.Sorted(map[word]int{"b": 1, "a": 2}); !slices.Equal(keys, []word{"a", "b"}) {
		t.Errorf("got %v", keys)
	}
}

type word string

func TestEachWayIsHeldAgainstItsOwnSpeed(t *testing.T) {
	t.Parallel()

	run := quiet()
	run.Around.ForeignUpOpp = 20_000_000

	if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupCounted {
		t.Errorf("20 Mbit/s received in the upload test is a quarter of a line of 800: got %+v", verdict)
	}

	run.Around.ForeignUpOpp, run.Around.ForeignDownOpp = 0, 20_000_000
	if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupOtherTraffic {
		t.Errorf("20 Mbit/s sent in the download test is a quarter of a line of 80: got %+v", verdict)
	}

	run.Around.ForeignDownOpp, run.Around.ForeignUpOpp = 0, record.Unknown
	if verdict := judge.Judge(&run, contract()); verdict.Group != judge.GroupSetAside {
		t.Errorf("a reading that is missing must not count: got %+v", verdict)
	}
}

func TestTrafficLimit(t *testing.T) {
	t.Parallel()

	if got := judge.TrafficLimit(800_000); got != 40_000_000 {
		t.Errorf("got %d", got)
	}

	if got := judge.TrafficLimit(1_000); got != judge.TrafficFloorBps {
		t.Errorf("got %d, want the floor", got)
	}
}

func runAt(day string, hour int, down int64) record.Run {
	run := quiet()
	run.Day = day
	run.At = time.Date(2027, time.January, 1, hour, 0, 0, 0, time.UTC)
	run.DownBps = down
	run.UpBps = 90_000_000

	return run
}

func is[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func evenings() []record.Run {
	var runs []record.Run

	for day := 1; day <= 10; day++ {
		name := time.Date(2027, time.January, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		runs = append(runs, runAt(name, 8, 900_000_000), runAt(name, 21, 300_000_000))
	}

	wifi := runAt("2027-01-01", 9, 10_000_000)
	wifi.Around.Link = record.LinkWiFi

	return append(runs, wifi)
}

func TestSummaryCountsAndShares(t *testing.T) {
	t.Parallel()

	summary := judge.Summarize(evenings(), contract())
	down := summary.CountedDown

	is(t, "counted", summary.Tally.Group[judge.GroupCounted], 20)
	is(t, "set aside", summary.Tally.Group[judge.GroupSetAside], 1)
	is(t, "results", down.N, 20)
	is(t, "at least normal", down.AtLeastNormal, 10)
	is(t, "at least minimum", down.AtLeastMin, 10)
	is(t, "at least maximum", down.AtLeastMax, 0)
	is(t, "days", down.Days, 10)
	is(t, "days below the minimum", down.BelowMinDays, 10)
}

func TestSummarySpeedsAndHours(t *testing.T) {
	t.Parallel()

	summary := judge.Summarize(evenings(), contract())
	down := summary.CountedDown

	is(t, "lowest", down.Lowest, 300_000_000)
	is(t, "highest", down.Highest, 900_000_000)
	is(t, "median", down.Median, 600_000_000)
	is(t, "evening median", down.Hours[21].Median, 300_000_000)
	is(t, "morning results", down.Hours[8].N, 10)
	is(t, "night results", down.Hours[3].N, 0)
	is(t, "set aside results", summary.AsideDown.N, 1)
	is(t, "set aside median", summary.AsideDown.Median, 10_000_000)
}

func TestSummaryNamesTheWindowAndThePeriod(t *testing.T) {
	t.Parallel()

	summary := judge.Summarize(evenings(), contract())

	if summary.CountedDown.Window == nil {
		t.Fatal("no window for results that are all in one hour")
	}

	is(t, "window from", summary.CountedDown.Window.From, 21)
	is(t, "window to", summary.CountedDown.Window.To, 22)
	is(t, "window count", summary.CountedDown.Window.Count, 10)
	is(t, "attempts", summary.Attempts, 21)
	is(t, "days", summary.Days, 10)
	is(t, "first day", summary.FirstDay, "2027-01-01")
	is(t, "last day", summary.LastDay, "2027-01-10")
}

func TestWindowIsOnlyNamedForAClearMajority(t *testing.T) {
	t.Parallel()

	spread := make([]record.Run, 0, 20)

	for hour := range 20 {
		spread = append(spread, runAt("2027-01-01", hour, 100_000_000))
	}

	if window := judge.Summarize(spread, contract()).CountedDown.Window; window != nil {
		t.Errorf("a spread out set of results got the window %+v", window)
	}

	few := []record.Run{runAt("2027-01-01", 20, 1), runAt("2027-01-02", 20, 1), runAt("2027-01-03", 20, 1)}
	if window := judge.Summarize(few, contract()).CountedDown.Window; window != nil {
		t.Errorf("three results got the window %+v", window)
	}
}

func TestEmptyPeriodHasNoStatistics(t *testing.T) {
	t.Parallel()

	summary := judge.Summarize(nil, contract())
	if summary.CountedDown.N != 0 || summary.Tally.Total != 0 || summary.Days != 0 {
		t.Errorf("%+v", summary)
	}
}

func TestWilsonIntervalIsWideForFewResults(t *testing.T) {
	t.Parallel()

	low, high := judge.Wilson(41, 67)
	if low < 0.48 || low > 0.50 || high < 0.71 || high > 0.73 {
		t.Errorf("41 of 67: %.3f to %.3f", low, high)
	}

	if low, high := judge.Wilson(0, 0); low != 0 || high != 1 {
		t.Errorf("nothing measured: %.2f to %.2f", low, high)
	}

	if low, high := judge.Wilson(3, 3); high != 1 || low > 0.5 {
		t.Errorf("3 of 3: %.2f to %.2f", low, high)
	}

	if got := judge.Mbit(811_340_000); got != 811.3 {
		t.Errorf("got %v", got)
	}
}

func TestAResultAtThePromisedSpeedReachesItAndOneBelowDoesNot(t *testing.T) {
	t.Parallel()

	runs := []record.Run{runAt("2027-01-01", 8, 800_000_000), runAt("2027-01-02", 8, 799_999_999), runAt("2027-01-03", 8, 600_000_000), runAt("2027-01-04", 8, 599_999_999)}
	down := judge.Summarize(runs, contract()).CountedDown

	is(t, "at least normal", down.AtLeastNormal, 1)
	is(t, "at least minimum", down.AtLeastMin, 3)
	is(t, "days below the minimum", down.BelowMinDays, 1)
}

func TestHoursAreLocalHours(t *testing.T) {
	t.Parallel()

	run := runAt("2027-01-01", 18, 300_000_000)
	run.At = time.Date(2027, time.January, 1, 21, 0, 0, 0, time.FixedZone("", 3*3600))

	down := judge.Summarize([]record.Run{run}, contract()).CountedDown
	is(t, "local hour", down.Hours[21].N, 1)
	is(t, "utc hour", down.Hours[18].N, 0)
}

func TestPortSpeedIsAFixedShare(t *testing.T) {
	t.Parallel()

	is(t, "a gigabit port", judge.PortPayloadKbit(1000), 940_000)
	is(t, "the promise itself is the payload", judge.Bps(800_000), 800_000_000)
}
