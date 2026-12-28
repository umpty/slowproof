package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/umpty/slowproof/internal/timer"
)

const timerUsage = `usage: slowproof timer systemd|launchd|cron [--timer] [--db file]

Prints the file that makes the system call slowproof run every quarter of an hour. It installs nothing.

  systemd   the service; with --timer the timer that calls it
  launchd   the property list of a launch agent
  cron      one line for a crontab
  --db      the database file the calls use, when it is not the usual one

Exit codes: 0 success, 1 failure, 2 wrong usage.

Example, systemd as a user:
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

	if err := parse(set, arguments[1:], timerUsage, env); err != nil {
		return err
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

	var (
		text string
		err  error
	)

	switch kind {
	case "systemd":
		text, err = timer.SystemdService(env.Executable, database)
	case "systemd-timer":
		text = timer.SystemdTimer()
	case "launchd":
		text, err = timer.Launchd(env.Executable, database)
	case "cron":
		text, err = timer.Cron(env.Executable, database)
	default:
		return "", usageError("%q is not systemd, launchd or cron", sanitize(kind))
	}

	if err != nil {
		return "", fmt.Errorf("writing the file: %w", err)
	}

	return text, nil
}
