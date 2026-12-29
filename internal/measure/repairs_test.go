package measure_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

const opDial = "dial"

var errDown = errors.New("the connection is down")

func contractOf(t *testing.T, l *lab) *record.Contract {
	t.Helper()

	contract, err := l.store.Contract(t.Context())
	noError(t, err)

	return contract
}

func TestServerOnThisComputerIsNotTested(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.runner.Route = func(context.Context, string) around.Path { return around.Path{Iface: "lo", Loopback: true} }
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "state", outcome.Run.State, record.StateNotMeasured)
	is(t, "reason", outcome.Run.Reason, record.ReasonServerLocal)
	is(t, "the network was not used", len(l.tester.calls), 0)
}

func TestTheInterfaceOfTheRouteIsReadNotTheDefaultOne(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.runner.Route = func(context.Context, string) around.Path { return around.Path{Iface: "wg0"} }
	l.firstDue(t)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "the tunnel was read", slices.Contains(l.machine.asked, "wg0"), true)
	is(t, "the default route was not", slices.Contains(l.machine.asked, "default0"), false)
}

func TestWhenTheRouteIsNotKnownTheDefaultInterfaceIsUsed(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.runner.Route = func(context.Context, string) around.Path { return around.Path{} }
	l.firstDue(t)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "the default interface was read", slices.Contains(l.machine.asked, "default0"), true)
}

func TestMLabOutageIsAFailureAndAnAnsweringServiceIsNot(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		err    error
		state  record.State
		reason string
	}{
		"the connection is gone": {&net.OpError{Op: opDial, Err: errDown}, record.StateFailed, record.ReasonConnect},
		"no name":                {&net.DNSError{Err: "no such host", Name: "locate.example.org"}, record.StateFailed, record.ReasonDNS},
		"too slow to answer":     {context.DeadlineExceeded, record.StateFailed, record.ReasonTimeout},
		"the service says no":    {ndt7.ErrRefused, record.StateNotMeasured, record.ReasonUnreachable},
		"the service is odd":     {ndt7.ErrProtocol, record.StateNotMeasured, record.ReasonUnreachable},
	} {
		l := newLab(t, record.ServerMLab)
		l.runner.Locate = func(context.Context) ([]ndt7.Target, error) { return nil, test.err }
		l.firstDue(t)

		outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)
		is(t, name+": state", outcome.Run.State, test.state)
		is(t, name+": reason", outcome.Run.Reason, test.reason)
		is(t, name+": the link was read", outcome.Run.Around.Link, record.LinkEthernet)
		is(t, name+": the network was not used", len(l.tester.calls), 0)

		if test.state == record.StateFailed {
			is(t, name+": judged a failure with a quiet cable", judge.Judge(outcome.Run, contractOf(t, l)).Group, judge.GroupFailed)
		}
	}
}

func TestSleepThatBreaksTheConnectionIsNotAFailure(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.jump = 3 * time.Hour
	l.tester.downErrs = []error{&net.OpError{Op: "read", Err: errDown}}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "state", outcome.Run.State, record.StateNotMeasured)
	is(t, "reason", outcome.Run.Reason, record.ReasonSlept)
}

func TestSleepBeforeTheFirstStepIsNotAFailureEither(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.rttErr = &net.OpError{Op: opDial, Err: errDown}
	l.tester.rttJump = 3 * time.Hour
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "state", outcome.Run.State, record.StateNotMeasured)
	is(t, "reason", outcome.Run.Reason, record.ReasonSlept)
}

func TestAPlannedTestPastItsGraceIsNotStarted(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	next, found, err := l.store.NextSlot(t.Context(), l.clock.Now())
	noError(t, err)
	is(t, "a moment is planned", found, true)

	l.clock.set(next.Add(measure.Grace + time.Minute))

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "nothing measured", outcome.Run == nil || outcome.Run.State != record.StateDone, true)
	is(t, "the test was recorded as missed", outcome.Missed >= 1, true)
	is(t, "the network was not used", len(l.tester.calls), 0)
}

func TestTheDataLimitCountsTheHeadersToo(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	payload := int64(600_000_000 + 62_000_000)
	is(t, "more than the payload", outcome.Run.DataBytes > payload, true)
	is(t, "seven percent more", outcome.Run.DataBytes, payload*107/100)
}

func TestTrafficBeyondTheAllowanceDuringTheTestIsSeen(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	var step uint64

	l.machine.moved = func() (uint64, uint64) {
		step++

		return step * 900_000_000, step * 1000
	}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	verdict := judge.Judge(outcome.Run, contractOf(t, l))
	is(t, "group", verdict.Group, judge.GroupOtherTraffic)
	is(t, "reason", slices.Contains(verdict.Reasons, judge.ReasonTrafficDuring), true)
}

func TestLossyLineAtTheTopOfTheMeasuredRangeIsNotOtherTraffic(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	var step uint64

	// The lab counted up to 1.39 times the payload on a line that lost 5 % of the packets.
	l.machine.moved = func() (uint64, uint64) {
		step++

		switch step {
		case 1:
			return 0, 0
		case 2:
			return 600_000_000 * 139 / 100, 0
		default:
			return 600_000_000 * 139 / 100, 62_000_000 * 139 / 100
		}
	}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "group", judge.Judge(outcome.Run, contractOf(t, l)).Group, judge.GroupCounted)
}

func TestResentPacketsWithinTheAllowanceAreNotOtherTraffic(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	var step uint64

	// The test carries 600 MB down and 62 MB up. The card counts 15 % more for headers and answers.
	l.machine.moved = func() (uint64, uint64) {
		step++

		switch step {
		case 1:
			return 0, 0
		case 2:
			return 600_000_000 * 115 / 100, 0
		default:
			return 600_000_000 * 115 / 100, 62_000_000 * 115 / 100
		}
	}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "group", judge.Judge(outcome.Run, contractOf(t, l)).Group, judge.GroupCounted)
}

func (l *lab) cardCounts(down, up uint64) {
	var step uint64

	l.machine.moved = func() (uint64, uint64) {
		step++

		switch step {
		case 1:
			return 0, 0
		case 2:
			return down, 0
		default:
			return down, up
		}
	}
}

func TestTheCountOfTheSystemSeesWhatTheAllowanceHid(t *testing.T) {
	t.Parallel()

	const (
		wire  = 700_000_000
		other = 15_000_000
	)

	for name, test := range map[string]struct {
		wire  int64
		group judge.Group
	}{
		"the system counted": {wire, judge.GroupOtherTraffic},
		"the system did not": {0, judge.GroupCounted},
	} {
		l := newLab(t, record.ServerOwn)
		l.tester.down.WireRx, l.tester.down.WireTx = test.wire, test.wire/20
		l.tester.up.WireRx, l.tester.up.WireTx = test.wire/20, test.wire/10
		l.cardCounts(wire*105/100+other, 70_000_000*105/100)
		l.firstDue(t)

		outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)
		is(t, name, judge.Judge(outcome.Run, contractOf(t, l)).Group, test.group)
	}
}

func TestTheCountOfTheSystemStaysWithTheRun(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.down.WireRx, l.tester.down.WireTx = 630_000_000, 10_000_000
	l.tester.up.WireRx, l.tester.up.WireTx = 6_000_000, 60_000_000
	l.firstDue(t)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	run := l.runs(t)[0]
	is(t, "down", run.Around.OwnDown, int64(640_000_000))
	is(t, "up", run.Around.OwnUp, int64(66_000_000))
}

func TestAServerReachedByANameIsJudgedByTheAddressItLeadsTo(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.runner.Route = func(context.Context, string) around.Path { return around.Path{Iface: "eth7", Private: true} }
	l.settings(t, func(settings *store.Settings) { settings.ServerURL = "wss://test.home.example:8443" })
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	verdict := judge.Judge(outcome.Run, contractOf(t, l))
	is(t, "group", verdict.Group, judge.GroupSetAside)
	is(t, "reason", slices.Contains(verdict.Reasons, judge.ReasonServerLocal), true)
	is(t, "kept", l.runs(t)[0].Around.ServerPrivate, true)
}

func TestAServerOnTheInternetIsNotPrivate(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.firstDue(t)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "private", l.runs(t)[0].Around.ServerPrivate, false)
}

func TestAllowanceOfFortyPercentAndNotMore(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.cardCounts(600_000_000*150/100, 62_000_000*150/100)
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "group", judge.Judge(outcome.Run, contractOf(t, l)).Group, judge.GroupOtherTraffic)
	is(t, "the allowance", judge.AllowancePercent, 40)
	is(t, "the allowance with the count", judge.WireAllowancePercent, 5)
}

func (l *lab) cardCountsBoth(downRx, downTx, upRx, upTx uint64) {
	var step uint64

	l.machine.moved = func() (uint64, uint64) {
		step++

		switch step {
		case 1:
			return 0, 0
		case 2:
			return downRx, downTx
		default:
			return downRx + upRx, downTx + upTx
		}
	}
}

func TestAnUploadOfThisComputerDuringTheDownloadTestIsSeen(t *testing.T) {
	t.Parallel()

	const (
		ownRx = 630_000_000
		ownTx = 12_000_000
	)

	for name, test := range map[string]struct {
		counted bool
		extra   uint64
		group   judge.Group
	}{
		"quiet, with the count":              {true, 0, judge.GroupCounted},
		"a few megabits, with the count":     {true, 4_000_000, judge.GroupOtherTraffic},
		"a few megabits, without the count":  {false, 4_000_000, judge.GroupCounted},
		"just under the limit, with a count": {true, 500_000, judge.GroupCounted},
	} {
		l := newLab(t, record.ServerOwn)

		if test.counted {
			l.tester.down.WireRx, l.tester.down.WireTx = ownRx, ownTx
			l.tester.up.WireRx, l.tester.up.WireTx = 1_000_000, 60_000_000
		}

		l.cardCountsBoth(ownRx, ownTx+test.extra, 1_000_000, 60_000_000)
		l.firstDue(t)

		outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)
		is(t, name, judge.Judge(outcome.Run, contractOf(t, l)).Group, test.group)
	}
}

func TestADownloadDuringTheUploadTestIsSeenAgainstTheDownloadSpeed(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.down.WireRx, l.tester.down.WireTx = 630_000_000, 12_000_000
	l.tester.up.WireRx, l.tester.up.WireTx = 1_000_000, 60_000_000
	l.cardCountsBoth(630_000_000, 12_000_000, 1_000_000+200_000_000, 60_000_000)
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	verdict := judge.Judge(outcome.Run, contractOf(t, l))
	is(t, "group", verdict.Group, judge.GroupOtherTraffic)
	is(t, "the download of the other way", outcome.Run.Around.ForeignUpOpp > judge.TrafficDuringLimit(800_000), true)
}

func TestAConnectionThatWentToAPrivateAddressDoesNotCount(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.down.Private = true
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	verdict := judge.Judge(outcome.Run, contractOf(t, l))
	is(t, "group", verdict.Group, judge.GroupSetAside)
	is(t, "reason", slices.Contains(verdict.Reasons, judge.ReasonServerLocal), true)
}
