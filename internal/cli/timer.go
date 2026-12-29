package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/umpty/slowproof/internal/timer"
)

const timerUsage = `usage: slowproof timer systemd|launchd|cron [--timer] [--program file] [--db file]

Prints the file that makes the system call slowproof run every quarter of an hour. It installs nothing.

  systemd   the service; with --timer the timer that calls it
  launchd   the property list of a launch agent
  cron      one line for a crontab
  --program the program the calls start, when it is not where this one runs from: a link that survives an update
  --db      the database file the calls use, when it is not the usual one

Exit codes: 0 success, 1 failure, 2 wrong usage.

Example, systemd as a user:
  mkdir -p ~/.config/systemd/user
  slowproof timer systemd > ~/.config/systemd/user/slowproof.service
  slowproof timer systemd --timer > ~/.config/systemd/user/slowproof.timer
  systemctl --user enable --now slowproof.timer
`

func timerCommand(_ context.Context, arguments []string, env *Environment) error {
	if len(arguments) == 0 || strings.HasPrefix(arguments[0], "-") {
		if len(arguments) > 0 && (arguments[0] == "-h" || arguments[0] == "--help") {
			outs(env.Stdout, timerUsage)

			return nil
		}

		return usageError("name systemd, launchd or cron")
	}

	kind := arguments[0]
	set := flags("timer")
	onlyTimer := set.Bool("timer", false, "")
	path := set.String("db", "", "")
	program := set.String("program", "", "")

	if err := parse(set, arguments[1:], timerUsage, env); err != nil {
		return err
	}

	if *program != "" {
		changed := *env
		changed.Executable = *program
		env = &changed
	}

	if *onlyTimer {
		kind += "-timer"
	}

	text, err := timerText(kind, env, *path)
	if err != nil {
		return err
	}

	outs(env.Stdout, text)

	return nil
}

func timerText(kind string, env *Environment, path string) (string, error) {
	if !slices.Contains([]string{"systemd", "systemd-timer", "launchd", "cron"}, kind) {
		return "", usageError("%q is not systemd, launchd or cron", sanitize(strings.TrimSuffix(kind, "-timer")))
	}

	if !filepath.IsAbs(env.Executable) {
		return "", fmt.Errorf("%w (%s), so it cannot be written into a file", errNoPlace, sanitize(env.Executable))
	}

	database := ""

	if path != "" {
		resolved, err := absolute(path)
		if err != nil {
			return "", err
		}

		database = resolved
	}

	return renderTimer(kind, env.Executable, database)
}

func renderTimer(kind, executable, database string) (string, error) {
	var (
		text string
		err  error
	)

	switch kind {
	case "systemd":
		text, err = timer.SystemdService(executable, database)
	case "systemd-timer":
		text = timer.SystemdTimer()
	case "launchd":
		text, err = timer.Launchd(executable, database)
	default:
		text, err = timer.Cron(executable, database)
	}

	if err != nil {
		return "", fmt.Errorf("rendering %s: %w", kind, err)
	}

	return text, nil
}
