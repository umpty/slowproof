package report_test

import (
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/report"
)

func mbitUp(bps int64) string {
	return strconv.FormatFloat(math.Ceil(float64(bps)/100_000)/10, 'f', -1, 64)
}

func percentUp(bps, normalKbit int64) int64 {
	return (bps*100 + normalKbit*1000 - 1) / (normalKbit * 1000)
}

func TestTheRuleAndTheSentenceTakeTheirNumberFromOnePlace(t *testing.T) {
	t.Parallel()

	for _, line := range [][2]int64{
		{14_000, 1_000},
		{14_000, 700},
		{45_000, 2_000},
		{45_000, 5_000},
		{90_000, 10_000},
		{270_000, 30_000},
		{450_000, 36_000},
		{800_000, 18_000},
		{800_000, 800_000},
		{90_000, 90_000},
	} {
		current := &record.Contract{
			ID: 1, Down: record.Speeds{Max: line[0] * 11 / 10, Normal: line[0], Min: line[0] / 2},
			Up: record.Speeds{Max: line[1] * 11 / 10, Normal: line[1], Min: line[1] / 2},
		}

		page := renderWith(t, counted(results(800_000_000, 6)), current, judge.Outside{}, &report.Options{Lang: "en"})

		sameDown, oppositeDown := judge.UnseenCounted(line[0], line[1])
		sameUp, oppositeUp := judge.UnseenCounted(line[1], line[0])

		contains(t, "download test", page, fmt.Sprintf("up to about %s Mbit/s received (%d %% of the normal download speed) and up to about %s Mbit/s sent (%d %% of the normal upload speed)",
			mbitUp(sameDown), percentUp(sameDown, line[0]), mbitUp(oppositeDown), percentUp(oppositeDown, line[1])))
		contains(t, "upload test", page, fmt.Sprintf("up to about %s Mbit/s sent (%d %% of the normal upload speed) and up to about %s Mbit/s received (%d %% of the normal download speed)",
			mbitUp(sameUp), percentUp(sameUp, line[1]), mbitUp(oppositeUp), percentUp(oppositeUp, line[0])))

		runs := counted(results(800_000_000, 6))

		runs[0].Around.ForeignDownOpp = oppositeDown
		is(t, "at the limit the run counts", judge.Judge(&runs[0], current).Group, judge.GroupCounted)

		runs[0].Around.ForeignDownOpp = oppositeDown + 1
		is(t, "beyond the limit the run is other traffic", judge.Judge(&runs[0], current).Group, judge.GroupOtherTraffic)
	}
}

func TestAFullUploadOnASlowLineIsNeverLetPass(t *testing.T) {
	t.Parallel()

	current := &record.Contract{ID: 1, Down: record.Speeds{Max: 16_000, Normal: 14_000, Min: 8_000}, Up: record.Speeds{Max: 1_000, Normal: 1_000, Min: 500}}
	runs := counted(results(14_000_000, 6))
	runs[0].Around.ForeignDownOpp = 830_000

	is(t, "steady", judge.Judge(&runs[0], current).Group, judge.GroupOtherTraffic)

	runs[0].Around.ForeignDownOpp, runs[0].Around.IdleAfterTx = 0, 900_000
	is(t, "after the test", judge.Judge(&runs[0], current).Group, judge.GroupOtherTraffic)

	runs[0].Around.IdleAfterTx = 0
	is(t, "a quiet run", judge.Judge(&runs[0], current).Group, judge.GroupCounted)
}
