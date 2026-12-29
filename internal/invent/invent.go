// Package invent makes months of invented measurements, for tests and for trying the report.
package invent

import (
	"math/rand/v2"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

// The shape of the invented connection.
const (
	perDay         = 4
	minuteSpread   = 50
	rttBase        = 8.0
	rttSpread      = 6.0
	cpuQuiet       = 2.0
	cpuQuietSpread = 8.0
	cpuLoadBase    = 5.0
	cpuLoadSpread  = 15.0
	trafficSpread  = 200_000
	foreignSpread  = 500_000
	ownBytes       = 100_000_000
	eveningFrom    = 19
	eveningTo      = 23
	dayFactorBase  = 0.93
	dayFactorRange = 0.06
	eveningBase    = 0.4
	eveningRange   = 0.55
	overDelivery   = 1.2
	uploadBase     = 0.97
	uploadRange    = 0.1
	seconds        = 6
	bitsPerByte    = 8
	overhead       = 107
	percent        = 100
	busyCPU        = 85
	busyTraffic    = 120_000_000
	kbit           = 1000
	linkMbit       = 1000
	rollWiFi       = 6
	rollBusy       = 9
	rollTraffic    = 13
	rollFailed     = 17
	rollMissed     = 22
	rollManual     = 24
)

// Months makes the runs of an invented connection that is slow in the evening, one day after the other from start.
func Months(contract *record.Contract, start time.Time, days int, seed uint64) []record.Run {
	generator := rand.New(rand.NewPCG(seed, seed+1)) //nolint:gosec // invented data needs no secrecy
	runs := make([]record.Run, 0, days*perDay)

	for day := range days {
		date := start.AddDate(0, 0, day)

		for _, hour := range []int{3, 9, 14, 20} {
			at := time.Date(date.Year(), date.Month(), date.Day(), hour, generator.IntN(minuteSpread), 0, 0, start.Location())
			runs = append(runs, one(contract, at, generator))
		}
	}

	return runs
}

func one(contract *record.Contract, at time.Time, generator *rand.Rand) record.Run {
	run := record.Run{
		ContractID: contract.ID, At: at, Day: at.Format(time.DateOnly), Origin: record.OriginPlan, State: record.StateDone,
		ServerKind: record.ServerOwn, ServerHost: "test.example.org", Connections: 1, Seconds: seconds,
		RTTMillis: rttBase + generator.Float64()*rttSpread,
		Around: record.Surroundings{
			Link: record.LinkEthernet, LinkMbit: linkMbit, CPUBefore: cpuQuiet + generator.Float64()*cpuQuietSpread,
			CPUDuring: cpuLoadBase + generator.Float64()*cpuLoadSpread,
			IdleRx:    int64(generator.IntN(trafficSpread)), IdleTx: int64(generator.IntN(trafficSpread)),
			IdleAfterRx: int64(generator.IntN(trafficSpread)), IdleAfterTx: int64(generator.IntN(trafficSpread)),
			ForeignDown: int64(generator.IntN(foreignSpread)), ForeignUp: int64(generator.IntN(foreignSpread)),
			OwnDown: ownBytes, OwnUp: ownBytes,
		},
	}

	factor := dayFactorBase + generator.Float64()*dayFactorRange
	if hour := at.Hour(); hour >= eveningFrom && hour < eveningTo {
		factor = eveningBase + generator.Float64()*eveningRange
	}

	payload := float64(kbit)
	run.DownBps = int64(float64(contract.Down.Normal) * payload * factor * overDelivery)
	run.UpBps = int64(float64(contract.Up.Normal) * payload * (uploadBase + generator.Float64()*uploadRange))
	run.DownBytes, run.UpBytes = run.DownBps/bitsPerByte*seconds, run.UpBps/bitsPerByte*seconds
	run.DataBytes = (run.DownBytes + run.UpBytes) * overhead / percent

	disturb(&run, generator.IntN(percent))

	return run
}

// disturb makes some of the runs go wrong in one of the ways a real one can.
func disturb(run *record.Run, roll int) {
	switch {
	case roll < rollWiFi:
		run.Around.Link, run.Around.LinkMbit = record.LinkWiFi, 0
		run.DownBps /= 2
	case roll < rollBusy:
		run.Around.CPUBefore = busyCPU
	case roll < rollTraffic:
		run.Around.IdleRx = busyTraffic
	case roll < rollFailed:
		run.State, run.Reason = record.StateFailed, record.ReasonTimeout
		run.DownBps, run.UpBps, run.DownBytes, run.UpBytes, run.DataBytes = 0, 0, 0, 0, 0
		run.Around.ForeignDown, run.Around.ForeignUp = record.Unknown, record.Unknown
	case roll < rollMissed:
		run.State, run.Reason = record.StateNotMeasured, record.ReasonMissed
		run.DownBps, run.UpBps, run.DownBytes, run.UpBytes, run.DataBytes, run.RTTMillis = 0, 0, 0, 0, 0, record.Unknown
		run.Around = record.Surroundings{
			Link: record.LinkUnknown, CPUBefore: record.Unknown, CPUDuring: record.Unknown, IdleRx: record.Unknown,
			IdleTx: record.Unknown, IdleAfterRx: record.Unknown, IdleAfterTx: record.Unknown, ForeignDown: record.Unknown, ForeignUp: record.Unknown,
			OwnDown: record.Unknown, OwnUp: record.Unknown,
		}
	case roll < rollManual:
		run.Origin = record.OriginManual
	}
}
