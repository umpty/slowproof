package measure

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

const (
	bitsPerSecondPerByte = 8
	millisPerMicro       = 1000.0
)

// transfer reads the surroundings, tests both directions and writes what happened into the run. A server of the
// user's own is given; for M-Lab the servers are asked for first, and when that fails the surroundings are still read.
func (runner *Runner) transfer(ctx context.Context, settings *store.Settings, contract *record.Contract, own *ndt7.Target, run *record.Run) {
	idle := runner.Idle
	if idle <= 0 {
		idle = IdleWindow
	}

	iface := runner.Machine.Default(ctx)

	var (
		targets []ndt7.Target
		path    around.Path
	)

	if own != nil {
		targets = []ndt7.Target{*own}
		path = runner.route(ctx, own)
	} else {
		found, err := runner.Locate(ctx)
		if err != nil {
			runner.surroundings(ctx, run, iface, idle)
			finishLocate(run, err)

			return
		}

		targets = found
		path = runner.route(ctx, &found[0])
	}

	if path.Iface != "" {
		iface = path.Iface
	}

	run.Around.ServerPrivate = path.Private || path.Loopback

	target := targets[0]
	run.ServerHost = target.Host()

	if !runner.surroundings(ctx, run, iface, idle) {
		return
	}

	if path.Loopback {
		run.State, run.Reason = record.StateNotMeasured, record.ReasonServerLocal
		run.Detail = "the test server is on this computer, so the test would not cross the connection"

		return
	}

	rtt, err := runner.Tester.RTT(ctx, target.Download)
	if err != nil {
		finish(run, err)

		return
	}

	run.RTTMillis = float64(rtt.Microseconds()) / millisPerMicro

	runner.directions(ctx, settings, contract, targets, iface, run, idle)
}

// route finds the way to the test server, which is what the link and the counters are read from.
func (runner *Runner) route(ctx context.Context, target *ndt7.Target) around.Path {
	find := runner.Route
	if find == nil {
		find = around.Route
	}

	return find(ctx, target.HostPort())
}

// surroundings reads the link and watches the computer for a moment. It says false when the program was stopped.
func (runner *Runner) surroundings(ctx context.Context, run *record.Run, iface string, idle time.Duration) bool {
	link := runner.Machine.Link(ctx, iface)
	run.Around.Link, run.Around.LinkMbit = link.Kind, link.Mbit

	quiet, err := runner.Machine.Quiet(ctx, iface, idle)
	if err != nil {
		finish(run, err)

		return false
	}

	run.Around.CPUBefore = quiet.CPU
	run.Around.IdleRx = rate(quiet.RxBytes, quiet.Seconds)
	run.Around.IdleTx = rate(quiet.TxBytes, quiet.Seconds)

	return true
}

func (runner *Runner) directions(ctx context.Context, settings *store.Settings, contract *record.Contract, targets []ndt7.Target, iface string, run *record.Run, idle time.Duration) {
	connections := max(settings.Connections, 1)
	options := ndt7.Options{Seconds: settings.Seconds, Connections: connections}

	options.MaxBytes = Cap(contract.Down, settings.Seconds) / int64(connections)
	first := runner.Machine.Snapshot(ctx, iface)
	down, target, err := runner.download(ctx, targets, options)
	second := runner.Machine.Snapshot(ctx, iface)

	run.ServerHost = target.Host()
	run.DownBps, run.DownBytes, run.DataBytes = down.Bps, down.Bytes, Moved(down.Moved)

	downDelta := around.Between(first, second)
	run.Around.OwnDown = down.Wire()
	run.Around.ServerPrivate = run.Around.ServerPrivate || down.Private
	received, sent, counted := foreign(&downDelta, &down)
	run.Around.ForeignDown, run.Around.ForeignDownOpp = received, sent

	if !counted {
		run.Around.ForeignDown, run.Around.ForeignDownOpp = received, 0
	}

	if err != nil {
		finish(run, err)

		return
	}

	options.MaxBytes = Cap(contract.Up, settings.Seconds) / int64(connections)
	up, err := runner.Tester.Upload(ctx, target.Upload, options)
	third := runner.Machine.Snapshot(ctx, iface)

	run.UpBps, run.UpBytes, run.DataBytes = up.Bps, up.Bytes, run.DataBytes+Moved(up.Moved)

	upDelta := around.Between(second, third)
	run.Around.OwnUp = up.Wire()
	run.Around.ServerPrivate = run.Around.ServerPrivate || up.Private
	received, sent, counted = foreign(&upDelta, &up)
	run.Around.ForeignUpOpp, run.Around.ForeignUp = received, sent

	if !counted {
		run.Around.ForeignUpOpp, run.Around.ForeignUp = 0, received
	}
	run.Around.CPUDuring = busiest(downDelta.CPU, upDelta.CPU)

	if err = wrapTest(err); err != nil {
		finish(run, err)

		return
	}

	run.State = record.StateDone
	runner.after(ctx, run, iface, idle)
}

// after watches the computer once more when the test is over.
func (runner *Runner) after(ctx context.Context, run *record.Run, iface string, idle time.Duration) {
	quiet, err := runner.Machine.Quiet(ctx, iface, idle)
	if err != nil {
		finish(run, err)

		return
	}

	run.Around.IdleAfterRx = rate(quiet.RxBytes, quiet.Seconds)
	run.Around.IdleAfterTx = rate(quiet.TxBytes, quiet.Seconds)
}

func (runner *Runner) download(ctx context.Context, targets []ndt7.Target, options ndt7.Options) (ndt7.Result, ndt7.Target, error) {
	var (
		result ndt7.Result
		err    error
	)

	for _, target := range targets {
		result, err = runner.Tester.Download(ctx, target.Download, options)
		if !errors.Is(err, ndt7.ErrRefused) {
			return result, target, wrapTest(err)
		}
	}

	return result, targets[len(targets)-1], wrapTest(err)
}

func wrapTest(err error) error {
	if err != nil {
		return fmt.Errorf("testing: %w", err)
	}

	return nil
}

// finish records why the run stopped. A server that said no or that does not speak the protocol (or whose certificate
// is not right) is the other side's doing, and a program that was stopped by this computer was not measuring: none
// of these is a failure of the line.
func finish(run *record.Run, err error) {
	run.Reason = ndt7.Reason(err)
	run.Detail = err.Error()

	switch run.Reason {
	case record.ReasonRefused, record.ReasonProtocol, record.ReasonInterrupted:
		run.State = record.StateNotMeasured
	default:
		run.State = record.StateFailed
	}
}

// finishLocate records why M-Lab could not be asked. When the connection itself was gone the run failed. When the
// service answered with something else, the server is not reachable, which says nothing about the line.
func finishLocate(run *record.Run, err error) {
	finish(run, err)

	if run.Reason == record.ReasonRefused || run.Reason == record.ReasonProtocol {
		run.Reason = record.ReasonUnreachable
	}
}

func rate(bytes int64, seconds float64) int64 {
	if bytes < 0 || seconds <= 0 {
		return record.Unknown
	}

	return int64(float64(bytes) * bitsPerSecondPerByte / seconds)
}

// foreign is the traffic that went through the interface beyond what the test carried, in bit/s, received and sent. When the system counted what the connections of the test received and sent,
// resent packets included, each way is held against its own count and only a small allowance is left. When it did
// not, the sum of both ways is held against the payload and an allowance that covers headers, answers and packets
// that were sent again, and is given as received, and the other direction is not seen.
func foreign(delta *around.Delta, result *ndt7.Result) (received, sent int64, counted bool) {
	if delta.RxBytes < 0 || delta.TxBytes < 0 || delta.Seconds <= 0 {
		return record.Unknown, record.Unknown, true
	}

	if result.Wire() < 0 {
		own := result.Moved * (percent + judge.AllowancePercent) / percent

		return rate(max(0, delta.RxBytes+delta.TxBytes-own), delta.Seconds), 0, false
	}

	received = rate(max(0, delta.RxBytes-result.WireRx*(percent+judge.WireAllowancePercent)/percent), delta.Seconds)
	sent = rate(max(0, delta.TxBytes-result.WireTx*(percent+judge.WireAllowancePercent)/percent), delta.Seconds)

	return received, sent, true
}

func busiest(first, second float64) float64 {
	return max(first, second)
}
