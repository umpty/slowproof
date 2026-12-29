package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

const bitsPerMbit = 1_000_000

const runUsage = `usage: slowproof run [--now] [--quiet] [--db file]

Records what is due and measures when a planned test is due. A planned test that was missed is
recorded as not measured. Meant to be called every quarter of an hour by a timer, see slowproof timer.

  --now     measure at once, outside the plan; such a run is kept but never counted
  --quiet   print nothing but errors
  --db      the database file

A test that fails is recorded and the exit code stays 0: the failure is a result. Exit codes:
0 success, 1 failure to record or not set up, 2 wrong usage, 130 and 143 stopped by a signal.

Example: slowproof run
`

func run(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("run")
	now := set.Bool("now", false, "")
	quiet := set.Bool("quiet", false, "")
	path := set.String("db", "", "")

	if err := parse(set, arguments, runUsage, env); err != nil {
		return err
	}

	opened, err := openStore(ctx, *path, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		base := env.Getenv("SLOWPROOF_LOCATE_URL")
		if base == "" {
			base = ndt7.MLabLocate
		}

		runner := &measure.Runner{
			Store: opened, Clock: env.Clock, Machine: env.Machine, Tester: env.Tester, Route: env.Route,
			Locate: func(ctx context.Context) ([]ndt7.Target, error) {
				return ndt7.Locate(ctx, env.HTTP, base, "slowproof/"+env.Version)
			},
		}

		origin := record.OriginPlan
		if *now {
			origin = record.OriginManual
		}

		outcome, err := runner.Once(ctx, origin)

		var adviceErr error
		if !*quiet {
			adviceErr = tell(ctx, opened, env, &outcome)
		}

		if err != nil {
			return fmt.Errorf("measuring: %w", err)
		}

		return adviceErr
	}())
}

// tell prints what this call did.
func tell(ctx context.Context, opened *store.Store, env *Environment, outcome *measure.Outcome) error {
	if outcome.Run != nil {
		if current, err := opened.Contract(ctx); err == nil {
			outln(env.Stdout, describeRun(outcome.Run, current))
		}
	}

	reportOutcome(env, outcome)

	return adviseOnTraffic(ctx, opened, env)
}

func reportOutcome(env *Environment, outcome *measure.Outcome) {
	if outcome.Missed > 0 {
		outf(env.Stderr, "%d planned tests were found past their time and recorded as not measured\n", outcome.Missed)
	}

	if outcome.Run == nil {
		if outcome.Next.IsZero() {
			outln(env.Stdout, "nothing is due")

			return
		}

		outf(env.Stdout, "nothing is due, the next test is at %s\n", outcome.Next.Format("2006-01-02 15:04"))
	}
}

func reasonWords(reason string) string {
	words := map[string]string{
		record.ReasonMissed: "the computer was off or asleep", record.ReasonSlept: "the computer slept during the test",
		record.ReasonDataLimit: "the data limit of the month", record.ReasonRefused: "the server refused the test",
		record.ReasonInterrupted: "the program was stopped", record.ReasonDNS: "the name of the server was not found",
		record.ReasonConnect: "no connection to the server", record.ReasonTimeout: "the test took too long",
		record.ReasonAborted: "the connection broke", record.ReasonProtocol: "the server did not answer as a test server",
		record.ReasonServerUnknown: "no server could be used", record.ReasonUnreachable: "the test server was not reachable",
		record.ReasonServerLocal: "the test server is on this computer",
	}

	return words[reason]
}

func describeRun(run *record.Run, current *record.Contract) string {
	verdict := judge.Judge(run, current)

	switch run.State {
	case record.StateDone:
		text := fmt.Sprintf("download %s Mbit/s, upload %s Mbit/s: ", mbitText(run.DownBps), mbitText(run.UpBps))

		switch verdict.Group {
		case judge.GroupCounted:
			return text + "counted"
		case judge.GroupManual:
			return text + "outside the plan, not counted"
		case judge.GroupFailed, judge.GroupNotMeasured, judge.GroupSetAside, judge.GroupOtherTraffic:
			names := make([]string, 0, len(verdict.Reasons))
			for _, reason := range verdict.Reasons {
				names = append(names, string(reason))
			}

			return text + "not counted (" + strings.Join(names, ", ") + ")"
		}
	case record.StateFailed:
		return "failed: " + reasonWords(run.Reason)
	case record.StateNotMeasured:
		return "not measured: " + reasonWords(run.Reason)
	case record.StateRunning:
	}

	return string(run.State)
}

func mbitText(bps int64) string {
	return fmt.Sprintf("%.1f", float64(bps)/bitsPerMbit)
}

const statusUsage = `usage: slowproof status [--db file]

Shows the contract, the server, the data used this month, what was recorded and the next planned test.
It changes nothing and uses no network. Exit codes: 0 success, 1 failure, 2 wrong usage.

Example: slowproof status
`

func status(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("status")
	path := set.String("db", "", "")

	if err := parse(set, arguments, statusUsage, env); err != nil {
		return err
	}

	opened, err := openStore(ctx, *path, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		if err := showContract(ctx, opened, env); err != nil && !errors.Is(err, errNoContract) {
			return err
		}

		settings, err := opened.Settings(ctx)
		if err != nil {
			return fmt.Errorf("reading the settings: %w", err)
		}

		describeServer(ctx, env, &settings)

		if err := showRecord(ctx, opened, &settings, env); err != nil {
			return err
		}

		return adviseOnTraffic(ctx, opened, env)
	}())
}

func showRecord(ctx context.Context, opened *store.Store, settings *store.Settings, env *Environment) error {
	now := env.Clock.Now()

	used, err := opened.DataUsed(ctx, now.Format("2006-01"))
	if err != nil {
		return fmt.Errorf("adding up the data used: %w", err)
	}

	outf(env.Stdout, "Data used in %s: %s of %s\n", now.Format("2006-01"), record.FormatSize(used), record.FormatSize(settings.MonthLimit))

	runs, err := opened.Runs(ctx, "", "")
	if err != nil {
		return fmt.Errorf("reading the runs: %w", err)
	}

	contracts, err := opened.Contracts(ctx)
	if err != nil {
		return fmt.Errorf("reading the contracts: %w", err)
	}

	tally := judge.Count(runs, contracts)
	outf(env.Stdout, "Runs: %d (counted %d, other traffic %d, set aside %d, failed %d, not measured %d, outside the plan %d)\n", tally.Total,
		tally.Group[judge.GroupCounted], tally.Group[judge.GroupOtherTraffic], tally.Group[judge.GroupSetAside], tally.Group[judge.GroupFailed], tally.Group[judge.GroupNotMeasured], tally.Group[judge.GroupManual])

	if next, found, nextErr := opened.NextSlot(ctx, now); nextErr == nil && found {
		outf(env.Stdout, "Next planned test: %s\n", next.In(now.Location()).Format(time.DateTime))
	} else {
		outln(env.Stdout, "Next planned test: decided at the next run")
	}

	return nil
}

// adviseOnTraffic says, when most tests are lost to other traffic, how little of it this line allows.
func adviseOnTraffic(ctx context.Context, opened *store.Store, env *Environment) error {
	current, err := opened.Contract(ctx)
	if errors.Is(err, store.ErrNoContract) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("reading the contract: %w", err)
	}

	runs, err := opened.Runs(ctx, "", "")
	if err != nil {
		return fmt.Errorf("reading the runs: %w", err)
	}

	if !judge.Crowded(runs, current) {
		return nil
	}

	outf(env.Stdout, "Most tests are not counted because this computer has other traffic.\n"+
		"Allowed on this line: %s Mbit/s received and %s Mbit/s sent in the seconds before and after a test, "+
		"and beyond the test itself %s Mbit/s received and %s Mbit/s sent during it.\n"+
		"Close programs that sync, back up, update or stream, or measure with another computer.\n",
		limitText(judge.TrafficLimit(current.Down.Normal)), limitText(judge.TrafficLimit(current.Up.Normal)),
		limitText(judge.TrafficDuringLimit(current.Down.Normal)), limitText(judge.TrafficDuringLimit(current.Up.Normal)))

	return nil
}

func limitText(bps int64) string {
	const bitsPerKbit = 1000

	return record.FormatMbit(bps / bitsPerKbit)
}
