package report_test

import (
	"strings"
	"testing"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/report"
)

func is[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func contains(t *testing.T, what, text, want string) {
	t.Helper()

	if !strings.Contains(text, want) {
		t.Errorf("%s lacks %q", what, want)
	}
}

func renderWith(t *testing.T, runs []record.Run, current *record.Contract, outside judge.Outside, options *report.Options) string {
	t.Helper()

	summary := judge.Summarize(runs, current)
	summary.Outside = outside

	var out strings.Builder

	noError(t, report.HTML(&out, &summary, runs, options))

	return out.String()
}

func results(speed int64, days int) []record.Run {
	runs := months()[:days*4]
	for index := range runs {
		runs[index].Origin, runs[index].State, runs[index].Reason = record.OriginPlan, record.StateDone, ""
		runs[index].Around = record.Surroundings{Link: record.LinkEthernet, LinkMbit: 1000, CPUBefore: 3, CPUDuring: 9, IdleRx: 10, IdleTx: 10, IdleAfterRx: 10, IdleAfterTx: 10, ForeignDown: 10, ForeignUp: 10}
		runs[index].DownBps, runs[index].UpBps = speed, 90_000_000
	}

	return runs
}

func TestAtLeastIsOnlyWrittenForTheSpeedThatWasReached(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(780_000_000, 10), contract(), judge.Outside{}, &report.Options{Lang: "en"})

	contains(t, "the page", page, "At least 800 Mbit/s in 0 of 40 results")
	contains(t, "the page", page, "Below 600 Mbit/s on 0 of 10 days")

	page = renderWith(t, results(800_000_000, 10), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "the page", page, "At least 800 Mbit/s in 40 of 40 results")
	contains(t, "the page", page, "94 %")
}

func TestAPortThatCannotShowThePromiseSaysSo(t *testing.T) {
	t.Parallel()

	big := &record.Contract{ID: 1, Down: record.Speeds{Max: 2_000_000, Normal: 900_000, Min: 600_000}, Up: record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000}}
	page := renderWith(t, results(920_000_000, 10), big, judge.Outside{}, &report.Options{Lang: "en"})

	contains(t, "the page", page, "cannot be shown with this port")
	is(t, "once for the maximum of the download only", strings.Count(page, "cannot be shown with this port"), 1)
}

func TestAReportOverPartOfTheRecordSaysWhatLiesOutsideIt(t *testing.T) {
	t.Parallel()

	outside := judge.Outside{Runs: 216, FirstDay: "2027-01-01", LastDay: "2027-03-21", Counted: 150, ReachedDown: 140, ReachedUp: 149}
	page := renderWith(t, results(800_000_000, 6), contract(), outside, &report.Options{Lang: "en"})

	contains(t, "the page", page, "The record holds 216 more runs, from 2027-01-01 to 2027-03-21")
	contains(t, "the page", page, "Of the 150 of them that counted, 140 reached the normal download speed and 149 the normal upload speed")

	none := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	if strings.Contains(none, "more runs") {
		t.Error("a report of the whole record says that more runs exist")
	}
}

func TestFirstPageSaysHowToGetTheStrongestProof(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "the page", page, "one computer on a cable, every other device switched off")
	is(t, "before the first number", strings.Index(page, "every other device") < strings.Index(page, "Measured "), true)
}

func TestWhatCannotBeSeenIsNamed(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})

	for _, want := range []string{"Other devices in the home cannot be seen by this program", "the test server", "the cable, router or modem at home", "and the provider", "no other traffic seen on this computer"} {
		contains(t, "the page", page, want)
	}

	if strings.Contains(page, "and no other traffic.") {
		t.Error("the page says that there was no other traffic")
	}
}

func TestTheRulesSayOnlyWhatWasRead(t *testing.T) {
	t.Parallel()

	read := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "rules with both readings", read, "under 50 % before the test and under 70 % during it, and both were read")
	contains(t, "rules", read, "averaged over all processors")

	unread := results(800_000_000, 6)
	for index := range unread {
		unread[index].Around.CPUDuring = record.Unknown
	}

	page := renderWith(t, unread, contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "rules without the reading", page, "The load during the test was not read on this system")

	if strings.Contains(page, "both were read") {
		t.Error("the report claims a reading that was never made")
	}
}

func TestTheMethodListsEveryWayTheTestsWereMade(t *testing.T) {
	t.Parallel()

	runs := results(800_000_000, 10)

	for index := range runs {
		if index%4 == 0 {
			runs[index].Connections, runs[index].Seconds, runs[index].ServerKind, runs[index].ServerHost = 8, 15, record.ServerOwn, "own.example.org"
		} else {
			runs[index].Connections, runs[index].Seconds, runs[index].ServerKind, runs[index].ServerHost = 1, 6, record.ServerMLab, "mlab"+string(rune('a'+index%5))+".example.org"
		}
	}

	page := renderWith(t, runs, contract(), judge.Outside{}, &report.Options{Lang: "en"})

	contains(t, "the page", page, "30 runs: 1 connection(s), 6 seconds per direction")
	contains(t, "the page", page, "10 runs: 8 connection(s), 15 seconds per direction")
	contains(t, "the page", page, "A single connection can measure less than the line gives")
	contains(t, "the page", page, "Test servers used by the counted results: 6")
	contains(t, "the page", page, "30 runs with M-Lab")
	contains(t, "the page", page, "10 runs with a server that the user runs")
}

func TestTheChartDrawsNotCountedResultsOpen(t *testing.T) {
	t.Parallel()

	runs := results(800_000_000, 10)
	for index := range runs[:7] {
		runs[index].Around.Link = record.LinkWiFi
	}

	page := renderWith(t, runs, contract(), judge.Outside{}, &report.Options{Lang: "en"})
	_, afterStart, _ := strings.Cut(page, "<svg")
	downloadChart, _, _ := strings.Cut(afterStart, "</svg>")

	is(t, "open dots", strings.Count(downloadChart, `class="dot aside"`), 7+1)
	is(t, "filled dots", strings.Count(downloadChart, `class="dot"`), 33+1)
	contains(t, "the chart", downloadChart, "Speed of every result (Mbit/s)")
	contains(t, "the chart", downloadChart, "normal 800")
	contains(t, "the chart", downloadChart, "minimum 600")
}

func TestTheAxisEndsJustAboveTheHighestValue(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 10), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "the download chart", page, ">1000<")
	contains(t, "the upload chart", page, ">100<")
}

func TestPrintedPagesAreNotCutAtEverySection(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})

	if strings.Contains(page, "section { break-inside: avoid; }") {
		t.Error("a section is kept whole, which leaves the first printed page nearly empty")
	}

	contains(t, "the page", page, "table, svg, .scroll { break-inside: avoid; }")
}
