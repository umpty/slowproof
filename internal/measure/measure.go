// Package measure runs one measurement: it keeps to the plan and the limits, reads the surroundings, tests both
// directions and stores what happened, also when it failed.
package measure

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/plan"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

// Errors a caller shows to the user.
var (
	ErrNotSetUp   = errors.New("not set up")
	ErrLimit      = errors.New("the data limit of this month leaves no room for a test")
	ErrDayLimit   = errors.New("the server allows no more tests today")
	ErrNoServer   = errors.New("no server could be reached to test against")
	ErrTokenFile  = errors.New("the token file cannot be read")
	ErrNotConsent = errors.New("the server of M-Lab was not agreed to")
)

// Timings of the plan.
const (
	// Grace is how long after its moment a planned test may still start. A computer that was asleep misses it.
	Grace = 30 * time.Minute
	// IdleWindow is how long the computer is watched before a test.
	IdleWindow = 1500 * time.Millisecond
	staleAfter = 10 * time.Minute
	sleepSlack = 5 * time.Second
	maxCatchUp = 400
	tokenLimit = 4096
)

// Clock is the time of the calendar. Transfers are timed by the real clock, whatever this says.
type Clock interface {
	Now() time.Time
}

// SystemClock is the time of the computer.
type SystemClock struct{}

// Now returns the local time.
func (SystemClock) Now() time.Time {
	return time.Now()
}

// Tester runs the transfers.
type Tester interface {
	RTT(ctx context.Context, address string) (time.Duration, error)
	Download(ctx context.Context, address string, options ndt7.Options) (ndt7.Result, error)
	Upload(ctx context.Context, address string, options ndt7.Options) (ndt7.Result, error)
}

// Runner holds what a measurement needs.
type Runner struct {
	Store   *store.Store
	Clock   Clock
	Machine around.Reader
	Tester  Tester
	// Locate asks M-Lab for servers. It is only called when the user agreed.
	Locate func(ctx context.Context) ([]ndt7.Target, error)
	// Route names the interface that carries a connection to an address. It defaults to the answer of the system.
	Route func(ctx context.Context, remote string) around.Path
	// Idle is how long the computer is watched before a test.
	Idle time.Duration
}

// Outcome is what a call to Once did.
type Outcome struct {
	// Run is what was recorded, nil when nothing was due.
	Run *record.Run
	// Missed is how many planned tests were found past their time.
	Missed int
	// Next is when the next planned test is due, when it is known.
	Next time.Time
}

// Once does what is due now: it records planned tests that were missed, and measures when one is due or, for a
// manual origin, at once.
func (runner *Runner) Once(ctx context.Context, origin record.Origin) (Outcome, error) {
	settings, contract, err := runner.ready(ctx)
	if err != nil {
		return Outcome{}, err
	}

	now := runner.Clock.Now()

	if _, failErr := runner.Store.FailStale(ctx, now.Add(-staleAfter)); failErr != nil {
		return Outcome{}, fmt.Errorf("closing runs that never finished: %w", failErr)
	}

	outcome := Outcome{}

	outcome.Missed, err = runner.catchUp(ctx, now, &settings, contract)
	if err != nil {
		return outcome, err
	}

	slot, found, err := runner.slotFor(ctx, now, origin)
	if err != nil {
		return outcome, err
	}

	if !found {
		outcome.Next, _, err = runner.Store.NextSlot(ctx, now)
		if err != nil {
			return outcome, fmt.Errorf("reading the plan: %w", err)
		}

		return outcome, nil
	}

	run, err := runner.measure(ctx, &settings, contract, origin, slot.At)
	outcome.Run = run

	if run != nil {
		outcome.Next, _, _ = runner.Store.NextSlot(ctx, now) //nolint:errcheck // only a hint for the message
	}

	return outcome, err
}

// slotFor takes the planned moment that is due, or for a manual run makes one of the present.
func (runner *Runner) slotFor(ctx context.Context, now time.Time, origin record.Origin) (store.Slot, bool, error) {
	if origin == record.OriginManual {
		return store.Slot{At: now}, true, nil
	}

	return runner.dueSlot(ctx, now)
}

func (runner *Runner) ready(ctx context.Context) (store.Settings, *record.Contract, error) {
	contract, err := runner.Store.Contract(ctx)
	if err != nil {
		return store.Settings{}, nil, fmt.Errorf("%w: %w, run slowproof contract first", ErrNotSetUp, err)
	}

	settings, err := runner.Store.Settings(ctx)
	if err != nil {
		return store.Settings{}, nil, fmt.Errorf("reading the settings: %w", err)
	}

	switch settings.ServerKind {
	case record.ServerOwn:
		if settings.ServerURL == "" {
			return settings, nil, fmt.Errorf("%w: no server address, run slowproof server first", ErrNotSetUp)
		}
	case record.ServerMLab:
		if settings.MLabConsent == "" {
			return settings, nil, fmt.Errorf("%w: %w, run slowproof server --mlab first", ErrNotSetUp, ErrNotConsent)
		}
	default:
		return settings, nil, fmt.Errorf("%w: no server chosen, run slowproof server first", ErrNotSetUp)
	}

	return settings, contract, nil
}

// catchUp plans every day from the last planned one to today, and records the planned tests that are too late.
func (runner *Runner) catchUp(ctx context.Context, now time.Time, settings *store.Settings, contract *record.Contract) (int, error) {
	seed, err := runner.Store.Seed(ctx)
	if err != nil {
		return 0, fmt.Errorf("reading the seed: %w", err)
	}

	last, err := runner.Store.LastPlannedDay(ctx)
	if err != nil {
		return 0, fmt.Errorf("reading the plan: %w", err)
	}

	today := midnight(now)

	for day := firstDay(last, today); !day.After(today); day = day.AddDate(0, 0, 1) {
		moments := plan.Day(seed, day, PerDay(settings))
		if last == "" {
			moments = keepFrom(moments, now.Add(-Grace))
		}

		if err := runner.planDay(ctx, day, moments); err != nil {
			return 0, err
		}
	}

	return runner.recordMissed(ctx, now, settings, contract)
}

// firstDay is the first day that may still need a plan: the day after the last planned one, or today.
func firstDay(last string, today time.Time) time.Time {
	parsed, err := time.ParseInLocation(time.DateOnly, last, today.Location())
	if err != nil || !parsed.Before(today) {
		return today
	}

	return maxTime(parsed.AddDate(0, 0, 1), today.AddDate(0, 0, -maxCatchUp))
}

func (runner *Runner) planDay(ctx context.Context, day time.Time, moments []time.Time) error {
	name := day.Format(time.DateOnly)

	planned, err := runner.Store.DayPlanned(ctx, name)
	if err != nil {
		return fmt.Errorf("reading the plan: %w", err)
	}

	if planned {
		return nil
	}

	if err := runner.Store.PlanDay(ctx, name, moments); err != nil {
		return fmt.Errorf("planning the tests: %w", err)
	}

	return nil
}

func keepFrom(moments []time.Time, from time.Time) []time.Time {
	var kept []time.Time

	for _, moment := range moments {
		if !moment.Before(from) {
			kept = append(kept, moment)
		}
	}

	return kept
}

func maxTime(first, second time.Time) time.Time {
	if first.After(second) {
		return first
	}

	return second
}

func midnight(moment time.Time) time.Time {
	year, month, day := moment.Date()

	return time.Date(year, month, day, 0, 0, 0, 0, moment.Location())
}

func (runner *Runner) recordMissed(ctx context.Context, now time.Time, settings *store.Settings, contract *record.Contract) (int, error) {
	slots, err := runner.Store.PendingSlots(ctx, now.Add(-Grace))
	if err != nil {
		return 0, fmt.Errorf("reading the plan: %w", err)
	}

	missed := 0

	for _, slot := range slots {
		slot.At = slot.At.In(now.Location())

		changed, err := runner.Store.MarkSlot(ctx, slot, store.SlotMissed)
		if err != nil {
			return missed, fmt.Errorf("closing a planned test that was missed: %w", err)
		}

		if !changed {
			continue
		}

		run := notMeasured(contract, settings, record.OriginPlan, slot.At, record.ReasonMissed, "slowproof was not running at the planned moment")
		run.PlannedAt = slot.At
		if err := runner.Store.AddRun(ctx, run); err != nil {
			return missed, fmt.Errorf("recording a planned test that was missed: %w", err)
		}

		missed++
	}

	return missed, nil
}

func wrapStore(err error) error {
	if err != nil {
		return fmt.Errorf("recording the run: %w", err)
	}

	return nil
}

func (runner *Runner) dueSlot(ctx context.Context, now time.Time) (store.Slot, bool, error) {
	slots, err := runner.Store.PendingSlots(ctx, now)
	if err != nil {
		return store.Slot{}, false, fmt.Errorf("reading the plan: %w", err)
	}

	for _, slot := range slots {
		changed, err := runner.Store.MarkSlot(ctx, slot, store.SlotTaken)
		if err != nil {
			return store.Slot{}, false, fmt.Errorf("taking a planned test: %w", err)
		}

		if changed {
			slot.At = slot.At.In(now.Location())

			return slot, true, nil
		}
	}

	return store.Slot{}, false, nil
}

func notMeasured(contract *record.Contract, settings *store.Settings, origin record.Origin, at time.Time, reason, detail string) *record.Run {
	return &record.Run{
		ContractID: contract.ID, At: at, Day: at.Format(time.DateOnly), Origin: origin, State: record.StateNotMeasured,
		Reason: reason, Detail: detail, ServerKind: settings.ServerKind, Seconds: settings.Seconds, Connections: settings.Connections,
		RTTMillis: record.Unknown,
		Around: record.Surroundings{
			Link: record.LinkUnknown, CPUBefore: record.Unknown, CPUDuring: record.Unknown,
			IdleRx: record.Unknown, IdleTx: record.Unknown, IdleAfterRx: record.Unknown, IdleAfterTx: record.Unknown, ForeignDown: record.Unknown, ForeignUp: record.Unknown,
			OwnDown: record.Unknown, OwnUp: record.Unknown, ForeignDownOpp: record.Unknown, ForeignUpOpp: record.Unknown,
		},
	}
}

// measure makes one run. The run is dated by the moment the test really began, and keeps the moment it was planned for.
func (runner *Runner) measure(ctx context.Context, settings *store.Settings, contract *record.Contract, origin record.Origin, planned time.Time) (*record.Run, error) {
	wallStart, monoStart := runner.Clock.Now().Round(0), time.Now()
	run := notMeasured(contract, settings, origin, wallStart, "", "")

	if origin == record.OriginPlan {
		run.PlannedAt = planned
	}

	if blocked := runner.blocked(ctx, settings, contract, run); blocked != nil {
		if origin == record.OriginManual {
			return nil, blocked
		}

		run.Reason, run.Detail = record.ReasonDataLimit, blocked.Error()

		return run, wrapStore(runner.Store.AddRun(ctx, run))
	}

	own, secrets, err := runner.ownTarget(settings)
	if err != nil {
		run.Reason, run.Detail = record.ReasonServerUnknown, Clean(err.Error(), secrets...)

		if addErr := runner.Store.AddRun(ctx, run); addErr != nil {
			return run, fmt.Errorf("recording the run: %w", addErr)
		}

		return run, err
	}

	run.State = record.StateRunning
	if err := runner.Store.AddRun(ctx, run); err != nil {
		return nil, fmt.Errorf("recording the run: %w", err)
	}

	runner.transfer(ctx, settings, contract, own, run)
	run.Detail = Clean(run.Detail, secrets...)

	if slept := runner.Clock.Now().Round(0).Sub(wallStart) - time.Since(monoStart); slept > sleepSlack {
		run.State, run.Reason = record.StateNotMeasured, record.ReasonSlept
		run.Detail = "the computer slept during the test"
	}

	if err := runner.Store.UpdateRun(context.WithoutCancel(ctx), run); err != nil {
		return run, fmt.Errorf("recording the run: %w", err)
	}

	return run, nil
}

// blocked says why a test must not start: the limit of data of the month or the limit of tests of the day.
func (runner *Runner) blocked(ctx context.Context, settings *store.Settings, contract *record.Contract, run *record.Run) error {
	used, err := runner.Store.DataUsed(ctx, run.Day[:len("2006-01")])
	if err != nil {
		return fmt.Errorf("adding up the data used: %w", err)
	}

	if worst := Estimate(contract, settings).Worst; used+worst > settings.MonthLimit {
		return fmt.Errorf("%w: %s used of %s, a test can take %s", ErrLimit, record.FormatSize(used), record.FormatSize(settings.MonthLimit), record.FormatSize(worst))
	}

	if settings.ServerKind == record.ServerMLab {
		today, err := runner.Store.CountDay(ctx, run.Day)
		if err != nil {
			return fmt.Errorf("counting today's tests: %w", err)
		}

		if today >= MLabPerDay {
			return fmt.Errorf("%w: M-Lab allows %d a day", ErrDayLimit, MLabPerDay)
		}
	}

	return nil
}

// ownTarget makes the address of the server of the user's own, with its token. For M-Lab it returns nothing: the
// servers are asked for when the test begins.
func (*Runner) ownTarget(settings *store.Settings) (*ndt7.Target, []string, error) {
	if settings.ServerKind == record.ServerMLab {
		return nil, nil, nil
	}

	token, err := readToken(settings.TokenFile)
	if err != nil {
		return nil, nil, err
	}

	target, err := ndt7.WithPath(settings.ServerURL, token)
	if err != nil {
		return nil, []string{token}, fmt.Errorf("the server address is not usable: %w", err)
	}

	return &target, []string{token}, nil
}

func readToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	data, err := os.ReadFile(path) //nolint:gosec // the user named this file
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrTokenFile, err)
	}

	if len(data) > tokenLimit {
		return "", fmt.Errorf("%w: it is larger than %d bytes", ErrTokenFile, tokenLimit)
	}

	return strings.TrimSpace(string(data)), nil
}
