package measure_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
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
	l.runner.Route = func(context.Context, string) (string, bool) { return "lo", true }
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
	l.runner.Route = func(context.Context, string) (string, bool) { return "wg0", false }
	l.firstDue(t)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "the tunnel was read", slices.Contains(l.machine.asked, "wg0"), true)
	is(t, "the default route was not", slices.Contains(l.machine.asked, "default0"), false)
}

func TestWhenTheRouteIsNotKnownTheDefaultInterfaceIsUsed(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.runner.Route = func(context.Context, string) (string, bool) { return "", false }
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
