// Package judge decides, by rules that are fixed before any measuring, which runs count as the connection.
package judge

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/umpty/slowproof/internal/record"
)

// Group is the one place a run ends up in. Every run is in exactly one group.
type Group string

// The groups, in the order the rules look at a run.
const (
	GroupManual       Group = "manual"
	GroupNotMeasured  Group = "not_measured"
	GroupFailed       Group = "failed"
	GroupSetAside     Group = "set_aside"
	GroupOtherTraffic Group = "other_traffic"
	GroupCounted      Group = "counted"
)

// Groups lists every group once.
func Groups() []Group {
	return []Group{GroupCounted, GroupOtherTraffic, GroupSetAside, GroupFailed, GroupNotMeasured, GroupManual}
}

// Reason is a condition that makes a result unable to speak for the connection alone.
type Reason string

// The reasons, in the order they are named when there are several. The last two are traffic that was seen: they
// put a run in its own group. Every other reason puts it in the group of results that cannot be told apart.
const (
	ReasonWiFi             Reason = "wifi"
	ReasonVPN              Reason = "vpn"
	ReasonLinkOther        Reason = "link_other"
	ReasonLinkUnknown      Reason = "link_unknown"
	ReasonLinkSpeedUnknown Reason = "link_speed_unknown"
	ReasonLinkSlow         Reason = "link_slow"
	ReasonServerLocal      Reason = "server_local"
	ReasonCPUBusy          Reason = "cpu_busy"
	ReasonCPUUnknown       Reason = "cpu_unknown"
	ReasonTrafficUnknown   Reason = "traffic_unknown"
	ReasonTraffic          Reason = "traffic"
	ReasonTrafficDuring    Reason = "traffic_during"
)

// Reasons lists every reason in the order it is named.
func Reasons() []Reason {
	return []Reason{
		ReasonWiFi, ReasonVPN, ReasonLinkOther, ReasonLinkUnknown, ReasonLinkSpeedUnknown, ReasonLinkSlow, ReasonServerLocal,
		ReasonCPUBusy, ReasonCPUUnknown, ReasonTrafficUnknown, ReasonTraffic, ReasonTrafficDuring,
	}
}

func seenTraffic(reason Reason) bool {
	return reason == ReasonTraffic || reason == ReasonTrafficDuring
}

// The fixed limits. They stand in the report and change only with a new version of the program.
const (
	CPUBeforeLimit = 50.0
	CPUDuringLimit = 70.0
	// TrafficPercent is the traffic of other programs, in the seconds before and after the test, that is let pass.
	TrafficPercent = 5
	// TrafficDuringPercent is the traffic during the test, beyond what the test itself carried and the allowance for
	// packets that were sent again, that is let pass.
	TrafficDuringPercent = 10
	// TrafficFloorBps is the least traffic of other programs that is let pass: the noise of a quiet computer, far below
	// the upload of the slowest line. The confirmations of the test itself are in the count of the system, not in this.
	TrafficFloorBps = 100_000
	// AllowancePercent is what the interface may count beyond the payload of a test without that being other traffic:
	// the headers and the answers, data that sits in the buffers when the test stops, and packets that were sent again.
	// Measured in the lab with 0, 1, 3 and 5 % of the packets lost: the counters stood at 1.08 to 1.39 times the payload.
	AllowancePercent = 40
	// WireAllowancePercent is the same when the system counted the connections of the test itself, resent packets
	// included. Measured in the lab with up to 10 % of the packets lost: the counters stood at 0.87 to 1.00 of that count.
	WireAllowancePercent = 5
	// PortPayloadPercent is how much of the speed of an Ethernet port the payload of a connection can reach.
	PortPayloadPercent = 94
	percent            = 100
	bitsPerKilobit     = 1000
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
	case len(reasons) == 0:
		return Verdict{Group: GroupCounted}
	case slices.ContainsFunc(reasons, func(reason Reason) bool { return !seenTraffic(reason) }):
		return Verdict{Group: GroupSetAside, Reasons: reasons}
	default:
		return Verdict{Group: GroupOtherTraffic, Reasons: reasons}
	}
}

// Disturbances lists what was around the run that could make the result lower than the connection gives.
func Disturbances(run *record.Run, contract *record.Contract) []Reason {
	found := make(map[Reason]bool)

	linkReasons(found, &run.Around, contract)

	if run.Around.ServerPrivate || localServer(run.ServerHost) {
		found[ReasonServerLocal] = true
	}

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

// localServer says whether the address of a test server is this computer or a private network, which would measure
// the home network and not the line. Only an address that is written as a number can be seen.
func localServer(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	address, err := netip.ParseAddr(host)

	return err == nil && (address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast())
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

func trafficReasons(found map[Reason]bool, run *record.Run, contract *record.Contract) {
	around := &run.Around

	if trafficUnread(run) {
		found[ReasonTrafficUnknown] = true
	}

	down := TrafficLimit(contract.Down.Normal)
	up := TrafficLimit(contract.Up.Normal)

	if around.IdleRx > down || around.IdleTx > up || around.IdleAfterRx > down || around.IdleAfterTx > up {
		found[ReasonTraffic] = true
	}

	sameWay := around.ForeignDown > TrafficDuringLimit(contract.Down.Normal) || around.ForeignUp > TrafficDuringLimit(contract.Up.Normal)
	otherWay := around.ForeignDownOpp > TrafficDuringLimit(contract.Up.Normal) || around.ForeignUpOpp > TrafficDuringLimit(contract.Down.Normal)

	if sameWay || otherWay {
		found[ReasonTrafficDuring] = true
	}
}

func trafficUnread(run *record.Run) bool {
	return run.Around.IdleRx < 0 || run.Around.IdleTx < 0 || run.State == record.StateDone && unreadAfter(&run.Around)
}

// unreadAfter says whether anything that a finished run should have read after the test, or during it, is missing.
func unreadAfter(around *record.Surroundings) bool {
	return around.IdleAfterRx < 0 || around.IdleAfterTx < 0 || around.ForeignDown < 0 || around.ForeignUp < 0 ||
		around.ForeignDownOpp < 0 || around.ForeignUpOpp < 0
}

// TrafficLimit is the traffic of other programs, in bit/s, that a direction with this normal speed (kbit/s) can carry
// in the seconds before and after a test before the result stops speaking for the connection alone.
func TrafficLimit(normalKbit int64) int64 {
	return max(TrafficFloorBps, normalKbit*bitsPerKilobit*TrafficPercent/percent)
}

// UnseenCounted is the traffic of other programs, in bit/s, that can stay unseen on average during a test of a direction
// with this normal speed (kbit/s), when the system counted the connections of the test: in the direction of the test and
// in the other one, whose normal speed is given. The rules and the report take it from here.
func UnseenCounted(normalKbit, otherKbit int64) (same, opposite int64) {
	return normalKbit*bitsPerKilobit*WireAllowancePercent/percent + TrafficDuringLimit(normalKbit), TrafficDuringLimit(otherKbit)
}

// UnseenUncounted is the same without that count: the other direction is not seen at all.
func UnseenUncounted(normalKbit, otherKbit int64) (same, opposite int64) {
	return normalKbit*bitsPerKilobit*AllowancePercent/percent + TrafficDuringLimit(normalKbit), otherKbit * bitsPerKilobit
}

// TrafficDuringLimit is the same for the traffic that was counted during the test beyond what the test carried.
func TrafficDuringLimit(normalKbit int64) int64 {
	return max(TrafficFloorBps, normalKbit*bitsPerKilobit*TrafficDuringPercent/percent)
}

// PortPayloadKbit is the payload speed, in kbit/s, that a port of this speed in Mbit/s can show.
func PortPayloadKbit(linkMbit int) int64 {
	return int64(linkMbit) * bitsPerKilobit * PortPayloadPercent / percent
}

func linkTooSlow(linkMbit int, contract *record.Contract) bool {
	port := PortPayloadKbit(linkMbit)

	return port < contract.Down.Normal || port < contract.Up.Normal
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
		tally.add(run, Judge(run, contracts[run.ContractID]))
	}

	return tally
}

func (tally *Tally) add(run *record.Run, verdict Verdict) {
	tally.Total++
	tally.Group[verdict.Group]++

	switch verdict.Group {
	case GroupSetAside, GroupOtherTraffic:
		tally.countReason(verdict)
	case GroupFailed:
		tally.countReason(verdict)
		tally.countCause(verdict.Group, run.Reason)

		if len(verdict.Reasons) == 0 {
			tally.Quiet++
		} else {
			tally.Disturbed++
		}
	case GroupNotMeasured:
		tally.countCause(verdict.Group, run.Reason)
	case GroupManual, GroupCounted:
	}
}

func (tally *Tally) countReason(verdict Verdict) {
	if tally.Reason[verdict.Group] == nil {
		tally.Reason[verdict.Group] = make(map[Reason]int)
	}

	tally.Reason[verdict.Group][verdict.Primary()]++
}

func (tally *Tally) countCause(group Group, cause string) {
	if tally.Cause[group] == nil {
		tally.Cause[group] = make(map[string]int)
	}

	tally.Cause[group][cause]++
}

// Sum adds the groups. It equals Total when no run was lost.
func (tally *Tally) Sum() int {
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
