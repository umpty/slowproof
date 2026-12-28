package measure

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

const bitsPerSecondPerByte = 8

// transfer reads the surroundings, tests both directions and writes what happened into the run.
func (runner *Runner) transfer(ctx context.Context, settings *store.Settings, contract *record.Contract, targets []ndt7.Target, run *record.Run) {
	link := runner.Machine.Link(ctx)
	run.Around.Link, run.Around.LinkMbit = link.Kind, link.Mbit

	wallStart, monoStart := runner.Clock.Now().Round(0), time.Now()
	target := targets[0]
	run.ServerHost = target.Host()

	idle := runner.Idle
	if idle <= 0 {
		idle = IdleWindow
	}

	quiet, err := runner.Machine.Quiet(ctx, idle)
	if err != nil {
		finish(run, err)

		return
	}

	run.Around.CPUBefore = quiet.CPU
	run.Around.IdleRx = rate(quiet.RxBytes, quiet.Seconds)
	run.Around.IdleTx = rate(quiet.TxBytes, quiet.Seconds)

	rtt, err := runner.Tester.RTT(ctx, target.Download)
	if err != nil {
		finish(run, err)

		return
	}

	run.RTTMillis = float64(rtt.Microseconds()) / 1000 //nolint:mnd // microseconds to milliseconds

	connections := max(settings.Connections, 1)
	options := ndt7.Options{Seconds: settings.Seconds, Connections: connections}

	options.MaxBytes = Cap(contract.Down, settings.Seconds) / int64(connections)
	first := runner.Machine.Snapshot(ctx)
	down, target, err := runner.download(ctx, targets, options)
	second := runner.Machine.Snapshot(ctx)

	run.ServerHost = target.Host()
	run.DownBps, run.DownBytes, run.DataBytes = down.Bps, down.Bytes, Moved(down.Moved)

	downDelta := around.Between(first, second)
	run.Around.ForeignDown = foreign(&downDelta, down.Moved)

	if err != nil {
		finish(run, err)

		return
	}

	options.MaxBytes = Cap(contract.Up, settings.Seconds) / int64(connections)
	up, err := runner.Tester.Upload(ctx, target.Upload, options)
	err = wrapTest(err)
	third := runner.Machine.Snapshot(ctx)

	run.UpBps, run.UpBytes, run.DataBytes = up.Bps, up.Bytes, run.DataBytes+Moved(up.Moved)

	upDelta := around.Between(second, third)
	run.Around.ForeignUp = foreign(&upDelta, up.Moved)
	run.Around.CPUDuring = busiest(downDelta.CPU, upDelta.CPU)

	if err != nil {
		finish(run, err)
	} else {
		run.State = record.StateDone
		runner.after(ctx, run, idle)
	}

	slept := runner.Clock.Now().Round(0).Sub(wallStart) - time.Since(monoStart)
	if slept > sleepSlack {
		run.State, run.Reason = record.StateNotMeasured, record.ReasonSlept
		run.Detail = "the computer slept during the test"
	}
}

// after watches the computer once more when the test is over.
func (runner *Runner) after(ctx context.Context, run *record.Run, idle time.Duration) {
	quiet, err := runner.Machine.Quiet(ctx, idle)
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

// finish records why the run stopped. A server that said no is the other side's doing, which is not a failure of the line.
func finish(run *record.Run, err error) {
	run.Reason = ndt7.Reason(err)
	run.Detail = err.Error()

	if run.Reason == record.ReasonRefused {
		run.State = record.StateNotMeasured

		return
	}

	run.State = record.StateFailed
}

func wrapTest(err error) error {
	if err != nil {
		return fmt.Errorf("testing: %w", err)
	}

	return nil
}

func rate(bytes int64, seconds float64) int64 {
	if bytes < 0 || seconds <= 0 {
		return record.Unknown
	}

	return int64(float64(bytes) * bitsPerSecondPerByte / seconds)
}

// foreign is the traffic of other programs: what went through the interface beyond what the test itself moved.
func foreign(delta *around.Delta, moved int64) int64 {
	if delta.RxBytes < 0 || delta.TxBytes < 0 || delta.Seconds <= 0 {
		return record.Unknown
	}

	other := max(0, delta.RxBytes+delta.TxBytes-moved*foreignPct/percent)

	return rate(other, delta.Seconds)
}

func busiest(first, second float64) float64 {
	return max(first, second)
}
