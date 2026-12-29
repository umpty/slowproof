package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

const contractUsage = `usage: slowproof contract [--down max/normal/minimum --up max/normal/minimum] [--db file]

  --down, --up   the three speeds of the contract in Mbit/s, each at most the one before
  --db           the database file

With no speeds it shows the contract. Exit codes: 0 success, 1 failure, 2 wrong usage.

Example: slowproof contract --down 1000/800/600 --up 100/80/50
`

func contract(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("contract")
	down := set.String("down", "", "")
	up := set.String("up", "", "")
	path := set.String("db", "", "")

	if err := parse(set, arguments, contractUsage, env); err != nil {
		return err
	}

	if (*down == "") != (*up == "") {
		return usageError("give both --down and --up")
	}

	open := openStore
	if *down != "" {
		open = createStore
	}

	opened, err := open(ctx, *path, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		if *down != "" {
			if err := saveContract(ctx, opened, [2]string{*down, *up}, env); err != nil {
				return err
			}
		}

		return showContract(ctx, opened, env)
	}())
}

func saveContract(ctx context.Context, opened *store.Store, speeds [2]string, env *Environment) error {
	downSpeeds, err := record.ParseSpeeds(speeds[0])
	if err != nil {
		return usageError("--down: %v", err)
	}

	upSpeeds, err := record.ParseSpeeds(speeds[1])
	if err != nil {
		return usageError("--up: %v", err)
	}

	runs, err := opened.Runs(ctx, "", "")
	if err != nil {
		return fmt.Errorf("reading the runs: %w", err)
	}

	if _, err := opened.SetContract(ctx, &record.Contract{SetAt: env.Clock.Now(), Down: downSpeeds, Up: upSpeeds}); err != nil {
		return fmt.Errorf("saving the contract: %w", err)
	}

	if len(runs) > 0 {
		outf(env.Stderr, "slowproof: %d earlier runs stay under the earlier contract; a report covers one contract at a time\n", len(runs))
	}

	return nil
}

func showContract(ctx context.Context, opened *store.Store, env *Environment) error {
	current, err := opened.Contract(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errNoContract, err)
	}

	settings, err := opened.Settings(ctx)
	if err != nil {
		return fmt.Errorf("reading the settings: %w", err)
	}

	outf(env.Stdout, "Download  %s Mbit/s (maximum / normal / minimum)\n", triple(current.Down))
	outf(env.Stdout, "Upload    %s Mbit/s\n", triple(current.Up))
	useLines(env, current, &settings)
	portLines(ctx, env, current)

	return nil
}

// portLines says at once when the port of this computer cannot show a normal speed of the contract, so that nobody
// finds out only in a report after weeks that no run can count.
func portLines(ctx context.Context, env *Environment, current *record.Contract) {
	if env.Machine == nil {
		return
	}

	link := env.Machine.Link(ctx, env.Machine.Default(ctx))
	if link.Kind != record.LinkEthernet || link.Mbit <= 0 {
		return
	}

	port := judge.PortPayloadKbit(link.Mbit)
	if port >= current.Down.Normal && port >= current.Up.Normal {
		return
	}

	outf(env.Stdout, "Note: the cable port of this computer (%d Mbit/s) shows at most %s Mbit/s of payload, which is less than the normal speed of the contract. No test over this port can count.\n",
		link.Mbit, record.FormatMbit(port))
}

func triple(speeds record.Speeds) string {
	return record.FormatMbit(speeds.Max) + " / " + record.FormatMbit(speeds.Normal) + " / " + record.FormatMbit(speeds.Min)
}

// useLines says how much data the tests take, which is what the user has to know before agreeing to run them for weeks.
func useLines(env *Environment, current *record.Contract, settings *store.Settings) {
	use := measure.Estimate(current, settings)

	outf(env.Stdout, "Tests: %d a day, %d seconds each way, %d connection(s)\n", measure.PerDay(settings), settings.Seconds, settings.Connections)
	outf(env.Stdout, "Data: about %s a test at the normal speed, at most %s. About %s a month, at most %s.\n",
		record.FormatSize(use.PerTest), record.FormatSize(use.Worst), record.FormatSize(use.PerMonth), record.FormatSize(use.WorstMonth))
	outf(env.Stdout, "Limit: %s a month", record.FormatSize(settings.MonthLimit))

	if use.PerMonth > settings.MonthLimit {
		outf(env.Stdout, ", which lasts about %d days at that rate: tests stop for the rest of the month. Change it with slowproof limits", use.DaysInLimit)
	}

	outln(env.Stdout)
}

const limitsUsage = `usage: slowproof limits [--per-day n] [--month size] [--seconds n] [--connections n] [--db file]

  --per-day       planned tests a day, 1 to 16 (4 at most for M-Lab)
  --month         the most data a month, such as 50GB; a test that could pass it is not made
  --seconds       length of a test in each direction, 2 to 15 (10 at most for M-Lab)
  --connections   parallel connections, 1 to 8, only for a server of your own
  --db            the database file

With no options it shows the settings. Exit codes: 0 success, 1 failure, 2 wrong usage.

Example: slowproof limits --per-day 2 --month 30GB
`

const (
	maxPerDay      = 16
	minSeconds     = 2
	maxSeconds     = 15
	maxConnections = 8
	mlabSeconds    = 10
)

type limitOptions struct {
	perDay      int
	month       string
	seconds     int
	connections int
}

func (chosen *limitOptions) any() bool {
	return chosen.perDay != 0 || chosen.month != "" || chosen.seconds != 0 || chosen.connections != 0
}

func limits(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("limits")
	chosen := &limitOptions{}
	set.IntVar(&chosen.perDay, "per-day", 0, "")
	set.StringVar(&chosen.month, "month", "", "")
	set.IntVar(&chosen.seconds, "seconds", 0, "")
	set.IntVar(&chosen.connections, "connections", 0, "")
	path := set.String("db", "", "")

	if err := parse(set, arguments, limitsUsage, env); err != nil {
		return err
	}

	opened, err := createStore(ctx, *path, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		settings, err := opened.Settings(ctx)
		if err != nil {
			return fmt.Errorf("reading the settings: %w", err)
		}

		if limitErr := applyLimits(&settings, chosen); limitErr != nil {
			return limitErr
		}

		if chosen.any() {
			if err = opened.SaveSettings(ctx, &settings); err != nil {
				return fmt.Errorf("saving the settings: %w", err)
			}
		}

		current, err := opened.Contract(ctx)
		if errors.Is(err, store.ErrNoContract) {
			outf(env.Stdout, "Tests: %d a day, %d seconds each way, %d connection(s), limit %s a month\n", settings.PerDay, settings.Seconds, settings.Connections, record.FormatSize(settings.MonthLimit))

			return nil
		}

		if err != nil {
			return fmt.Errorf("reading the contract: %w", err)
		}

		useLines(env, current, &settings)

		return nil
	}())
}

func applyLimits(settings *store.Settings, chosen *limitOptions) error {
	if err := rangeCheck("--per-day", chosen.perDay, 1, maxPerDay); err != nil {
		return err
	}

	if err := rangeCheck("--seconds", chosen.seconds, minSeconds, maxSeconds); err != nil {
		return err
	}

	if err := rangeCheck("--connections", chosen.connections, 1, maxConnections); err != nil {
		return err
	}

	if chosen.month != "" {
		size, err := record.ParseSize(chosen.month)
		if err != nil {
			return usageError("--month: %v", err)
		}

		settings.MonthLimit = size
	}

	settings.PerDay = orKept(chosen.perDay, settings.PerDay)
	settings.Seconds = orKept(chosen.seconds, settings.Seconds)
	settings.Connections = orKept(chosen.connections, settings.Connections)

	if settings.ServerKind == record.ServerMLab && (settings.Seconds > mlabSeconds || settings.Connections > 1) {
		return usageError("M-Lab takes tests of at most %d seconds over one connection", mlabSeconds)
	}

	return nil
}

func rangeCheck(name string, value, lowest, highest int) error {
	if value != 0 && (value < lowest || value > highest) {
		return usageError("%s is from %d to %d", name, lowest, highest)
	}

	return nil
}

func orKept(chosen, kept int) int {
	if chosen != 0 {
		return chosen
	}

	return kept
}

const serverUsage = `usage: slowproof server --mlab [--yes] | --url address [--token-file file] [--db file]

  --mlab         test against the servers of M-Lab. M-Lab publishes every test together with the
                 public address of this computer. Asks first; --yes answers
  --url          a server of your own, such as wss://test.example.org or ws://192.168.1.5:8080
  --token-file   a file that holds the secret the server asks for
  --db           the database file

With no options it shows the server. Nothing is sent anywhere by this command.
Exit codes: 0 success, 1 failure, 2 wrong usage.

Example: slowproof server --url wss://test.example.org --token-file ~/.slowproof-token
`

type serverOptions struct {
	mlab      bool
	yes       bool
	address   string
	tokenFile string
	path      string
}

func (chosen *serverOptions) check() error {
	switch {
	case chosen.mlab && chosen.address != "":
		return usageError("choose --mlab or --url, not both")
	case chosen.tokenFile != "" && chosen.address == "":
		return usageError("--token-file goes with --url")
	default:
		return nil
	}
}

func server(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("server")
	chosen := &serverOptions{}
	set.BoolVar(&chosen.mlab, "mlab", false, "")
	set.BoolVar(&chosen.yes, "yes", false, "")
	set.StringVar(&chosen.address, "url", "", "")
	set.StringVar(&chosen.tokenFile, "token-file", "", "")
	set.StringVar(&chosen.path, "db", "", "")

	if err := parse(set, arguments, serverUsage, env); err != nil {
		return err
	}

	if err := chosen.check(); err != nil {
		return err
	}

	opened, err := serverStore(ctx, chosen, env)
	if err != nil {
		return err
	}

	return closeAfter(opened, func() error {
		settings, err := opened.Settings(ctx)
		if err != nil {
			return fmt.Errorf("reading the settings: %w", err)
		}

		if err := choose(ctx, opened, &settings, chosen, env); err != nil {
			return err
		}

		describeServer(ctx, env, &settings)

		return nil
	}())
}

func serverStore(ctx context.Context, chosen *serverOptions, env *Environment) (*store.Store, error) {
	if chosen.mlab || chosen.address != "" {
		return createStore(ctx, chosen.path, env)
	}

	return openStore(ctx, chosen.path, env)
}

func choose(ctx context.Context, opened *store.Store, settings *store.Settings, chosen *serverOptions, env *Environment) error {
	switch {
	case chosen.mlab:
		if !chosen.yes {
			if err := askAgreement(env); err != nil {
				return err
			}
		}

		settings.ServerKind, settings.MLabConsent, settings.ServerURL, settings.TokenFile = record.ServerMLab, env.Clock.Now().Format(time.DateOnly), "", ""
		settings.Seconds, settings.Connections = min(settings.Seconds, mlabSeconds), 1
		settings.PerDay = min(settings.PerDay, measure.MLabPerDay)
	case chosen.address != "":
		if err := chooseOwn(settings, chosen.address, chosen.tokenFile); err != nil {
			return err
		}
	default:
		return nil
	}

	if err := opened.SaveSettings(ctx, settings); err != nil {
		return fmt.Errorf("saving the settings: %w", err)
	}

	return nil
}

const mlabWarning = `M-Lab runs the servers. It publishes every test in an open data set, together with the public address of this computer, and anyone can read that set. Asking M-Lab where to test also tells it this address.
`

// askAgreement asks on a terminal. Without one, the answer has to come from --yes.
func askAgreement(env *Environment) error {
	if !env.Terminal {
		return usageError("M-Lab publishes the public address of this computer with every test; add --yes to agree")
	}

	outs(env.Stderr, mlabWarning, "Type yes to agree: ")

	var answer string

	fmt.Fscanln(env.Stdin, &answer) //nolint:errcheck,gosec // an empty answer is a no

	if !strings.EqualFold(answer, "yes") {
		return errNoAnswer
	}

	return nil
}

func chooseOwn(settings *store.Settings, address, tokenFile string) error {
	target, err := ndt7.WithPath(address, "")
	if err != nil {
		return usageError("--url: %v", err)
	}

	if ndt7.Loopback(target.Host()) {
		return usageError("--url: a test server on this computer would not cross the connection")
	}

	if tokenFile != "" {
		resolved, err := absolute(tokenFile)
		if err != nil {
			return err
		}

		info, err := os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("--token-file %s %w", sanitize(tokenFile), errNoFile)
		}

		tokenFile = resolved
	}

	settings.ServerKind, settings.ServerURL, settings.TokenFile = record.ServerOwn, address, tokenFile

	return nil
}

func describeServer(ctx context.Context, env *Environment, settings *store.Settings) {
	switch settings.ServerKind {
	case record.ServerMLab:
		outf(env.Stdout, "Server: M-Lab, agreed on %s. Every test is published with the public address of this computer.\n", settings.MLabConsent)
	case record.ServerOwn:
		host, private := "unusable address", false

		if target, err := ndt7.WithPath(settings.ServerURL, ""); err == nil {
			host = target.Host()
			private = ndt7.Private(host) || env.Route != nil && env.Route(ctx, target.HostPort()).Private
		}

		token := "no token"
		if settings.TokenFile != "" {
			token = "token from " + sanitize(settings.TokenFile)
		}

		outf(env.Stdout, "Server: your own, %s (%s)\n", sanitize(host), token)

		if private {
			outln(env.Stdout, "Note: this server is in a private network, so every result is set aside: it would measure the home network and not the connection")
		}
	default:
		outln(env.Stdout, "Server: none chosen yet, see slowproof server --help")
	}
}
