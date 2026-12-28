// Package judge decides, by rules that are fixed before any measuring, which runs count as the connection.
package judge

import (
	"slices"

	"github.com/umpty/slowproof/internal/record"
)

// Group is the one place a run ends up in. Every run is in exactly one group.
type Group string

// The groups, in the order the rules look at a run.
const (
	GroupManual      Group = "manual"
	GroupNotMeasured Group = "not_measured"
	GroupFailed      Group = "failed"
	GroupSetAside    Group = "set_aside"
	GroupCounted     Group = "counted"
)

// Groups lists every group once.
func Groups() []Group {
	return []Group{GroupCounted, GroupSetAside, GroupFailed, GroupNotMeasured, GroupManual}
}

// Reason is a condition that makes a result unable to speak for the connection alone.
type Reason string

// The reasons to set a run aside, in the order they are named when there are several.
const (
	ReasonWiFi             Reason = "wifi"
	ReasonVPN              Reason = "vpn"
	ReasonLinkOther        Reason = "link_other"
	ReasonLinkUnknown      Reason = "link_unknown"
	ReasonLinkSpeedUnknown Reason = "link_speed_unknown"
	ReasonLinkSlow         Reason = "link_slow"
	ReasonCPUBusy          Reason = "cpu_busy"
	ReasonCPUUnknown       Reason = "cpu_unknown"
	ReasonTraffic          Reason = "traffic"
	ReasonTrafficUnknown   Reason = "traffic_unknown"
)

// Reasons lists every reason in the order it is named.
func Reasons() []Reason {
	return []Reason{
		ReasonWiFi, ReasonVPN, ReasonLinkOther, ReasonLinkUnknown, ReasonLinkSpeedUnknown, ReasonLinkSlow,
		ReasonCPUBusy, ReasonCPUUnknown, ReasonTraffic, ReasonTrafficUnknown,
	}
}

// The fixed limits. They stand in the report and change only with a new version of the program.
const (
	CPUBeforeLimit  = 50.0
	CPUDuringLimit  = 70.0
	TrafficPercent  = 5
	TrafficFloorBps = 1_000_000
	percent         = 100
	bitsPerKilobit  = 1000
)

// Verdict is the group of a run and every condition that was found around it.
type Verdict struct {
	Group   Group
	Reasons []Reason
}

// Primary is the first reason, which the tally counts the run under.
func (verdict Verdict) Primary() Reason {
	if len(verdict.Reasons) == 0 {
		return ""
	}

	return verdict.Reasons[0]
}

// Judge puts a run in its group. It never looks at the speed that was measured.
func Judge(run *record.Run, contract *record.Contract) Verdict {
	switch {
	case run.Origin == record.OriginManual:
		return Verdict{Group: GroupManual}
	case run.State == record.StateNotMeasured:
		return Verdict{Group: GroupNotMeasured}
	}

	reasons := Disturbances(run, contract)

	switch {
	case run.State != record.StateDone:
		return Verdict{Group: GroupFailed, Reasons: reasons}
	case len(reasons) > 0:
		return Verdict{Group: GroupSetAside, Reasons: reasons}
	default:
		return Verdict{Group: GroupCounted}
	}
}

// Disturbances lists what was around the run that could make the result lower than the connection gives.
func Disturbances(run *record.Run, contract *record.Contract) []Reason {
	found := make(map[Reason]bool)

	linkReasons(found, &run.Around, contract)

	if run.Around.CPUBefore < 0 {
		found[ReasonCPUUnknown] = true
	}

	if run.Around.CPUBefore >= CPUBeforeLimit || run.Around.CPUDuring >= CPUDuringLimit {
		found[ReasonCPUBusy] = true
	}

	trafficReasons(found, run, contract)

	var list []Reason

	for _, reason := range Reasons() {
		if found[reason] {
			list = append(list, reason)
		}
	}

	return list
}

func knownLink(kind record.Link) record.Link {
	if slices.Contains([]record.Link{record.LinkEthernet, record.LinkWiFi, record.LinkVPN, record.LinkOther}, kind) {
		return kind
	}

	return record.LinkUnknown
}

func linkReasons(found map[Reason]bool, around *record.Surroundings, contract *record.Contract) {
	switch knownLink(around.Link) {
	case record.LinkWiFi:
		found[ReasonWiFi] = true
	case record.LinkVPN:
		found[ReasonVPN] = true
	case record.LinkOther:
		found[ReasonLinkOther] = true
	case record.LinkEthernet:
		switch {
		case around.LinkMbit <= 0:
			found[ReasonLinkSpeedUnknown] = true
		case linkTooSlow(around.LinkMbit, contract):
			found[ReasonLinkSlow] = true
		}
	case record.LinkUnknown:
		found[ReasonLinkUnknown] = true
	}
}

// trafficReasons reads the traffic of other programs in the seconds before and after the test. The traffic during the
// test is not used: the counters of an interface also count packets that were sent again, which cannot be told from
// the traffic of another program, and a line that loses packets must not be set aside for it.
func trafficReasons(found map[Reason]bool, run *record.Run, contract *record.Contract) {
	around := &run.Around
	down := TrafficLimit(contract.Down.Normal)
	up := TrafficLimit(contract.Up.Normal)

	if around.IdleRx < 0 || around.IdleTx < 0 {
		found[ReasonTrafficUnknown] = true
	}

	if run.State == record.StateDone && (around.IdleAfterRx < 0 || around.IdleAfterTx < 0) {
		found[ReasonTrafficUnknown] = true
	}

	if around.IdleRx > down || around.IdleTx > up || around.IdleAfterRx > down || around.IdleAfterTx > up {
		found[ReasonTraffic] = true
	}
}

// TrafficLimit is the traffic of other programs, in bit/s, that a direction with this normal speed (kbit/s) can carry
// before the result stops speaking for the connection alone.
func TrafficLimit(normalKbit int64) int64 {
	return max(TrafficFloorBps, normalKbit*bitsPerKilobit*TrafficPercent/percent)
}

func linkTooSlow(linkMbit int, contract *record.Contract) bool {
	payloadKbit := int64(linkMbit) * bitsPerKilobit * int64(contract.SharePercent) / percent

	return payloadKbit < contract.Down.Normal || payloadKbit < contract.Up.Normal
}

// Tally counts runs per group and, within a group, per reason or cause. The groups add up to the runs.
type Tally struct {
	Total     int
	Group     map[Group]int
	Reason    map[Group]map[Reason]int
	Cause     map[Group]map[string]int
	Quiet     int
	Disturbed int
}

// Count judges every run against the contract it was made under.
func Count(runs []record.Run, contracts map[int64]*record.Contract) Tally {
	tally := Tally{
		Group:  make(map[Group]int),
		Reason: make(map[Group]map[Reason]int),
		Cause:  make(map[Group]map[string]int),
	}

	for index := range runs {
		run := &runs[index]
		verdict := Judge(run, contracts[run.ContractID])
		tally.Total++
		tally.Group[verdict.Group]++

		if verdict.Group == GroupFailed {
			if len(verdict.Reasons) == 0 {
				tally.Quiet++
			} else {
				tally.Disturbed++
			}
		}

		if verdict.Group == GroupSetAside || verdict.Group == GroupFailed {
			if tally.Reason[verdict.Group] == nil {
				tally.Reason[verdict.Group] = make(map[Reason]int)
			}

			tally.Reason[verdict.Group][verdict.Primary()]++
		}

		if verdict.Group == GroupNotMeasured || verdict.Group == GroupFailed {
			if tally.Cause[verdict.Group] == nil {
				tally.Cause[verdict.Group] = make(map[string]int)
			}

			tally.Cause[verdict.Group][run.Reason]++
		}
	}

	return tally
}

// Sum adds the groups. It equals Total when no run was lost.
func (tally Tally) Sum() int {
	sum := 0
	for _, group := range Groups() {
		sum += tally.Group[group]
	}

	return sum
}

// Sorted returns the keys of a count in a stable order.
func Sorted[K ~string](counts map[K]int) []K {
	keys := make([]K, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	return keys
}
