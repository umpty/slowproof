package judge

import (
	"slices"

	"github.com/umpty/slowproof/internal/record"
)

const (
	crowdedFrom = 4
	crowdedOver = 8
)

// Crowded says whether most of the latest planned tests of this contract were not counted because of other traffic on
// this computer. It only reads verdicts, so that the user can be told long before a report.
func Crowded(runs []record.Run, contract *record.Contract) bool {
	tests, busy := 0, 0

	for index := len(runs) - 1; index >= 0 && tests < crowdedOver; index-- {
		run := &runs[index]
		if run.ContractID != contract.ID || run.Origin != record.OriginPlan || run.State != record.StateDone {
			continue
		}

		tests++

		if slices.ContainsFunc(Judge(run, contract).Reasons, seenTraffic) {
			busy++
		}
	}

	return tests >= crowdedFrom && 2*busy > tests
}
