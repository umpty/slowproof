// Package cli reads the command line, calls the packages that do the work and writes what they found.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/store"
)

// Exit codes.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
)

// Environment is what the program reads from outside, so that a test can give it something else.
type Environment struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Getenv     func(string) string
	Terminal   bool
	Executable string
	GOOS       string
	Version    string
	Clock      measure.Clock
	Machine    around.Reader
	Tester     measure.Tester
	// Route finds the interface that carries a connection. The program uses the answer of the system.
	Route func(ctx context.Context, remote string) (name string, loopback bool)
	HTTP  *http.Client
}

// Real is the environment of the computer the program runs on.
func Real(version string) *Environment {
	executable, _ := os.Executable() //nolint:errcheck // an empty path is refused where it is needed

	info, err := os.Stdin.Stat()

	return &Environment{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Terminal:   err == nil && info.Mode()&os.ModeCharDevice != 0,
		Executable: executable, GOOS: runtime.GOOS, Version: version,
		Clock: measure.SystemClock{}, Machine: around.New(), Tester: ndt7.NewMeter(), Route: around.Route,
		HTTP: &http.Client{Transport: &http.Transport{Proxy: nil, TLSHandshakeTimeout: handshakeTimeout}},
	}
}

const handshakeTimeout = 10 * time.Second

var (
	errUsage    = errors.New("wrong usage")
	errNoStore  = errors.New("nothing is recorded yet")
	errNoFile   = errors.New("cannot be read as a file")
	errNoPlace  = errors.New("the place of the program is not known")
	errNoAnswer = errors.New("not agreed, nothing was changed")
)

func usageError(format string, arguments ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, arguments...))
}

const usage = `usage: slowproof <command> [options]

commands:
  contract   set the speeds the provider promised
  server     choose the server to test against
  limits     set the tests a day, the seconds of a test and the data of a month
  run        measure when a test is due, once (for a timer)
  status     show the setup, the data used and the next test
  report     write the report and the table of every measurement
  timer      print the file for systemd, launchd or cron
  serve      run a test server of your own

options: -h, --help   --version

Exit codes: 0 success, 1 failure, 2 wrong usage, 130 and 143 stopped by a signal.

Example: slowproof contract --down 1000/800/600 --up 100/80/50
`

// Main runs the program and returns its exit code.
func Main(ctx context.Context, arguments []string, outside *Environment) int {
	env := *outside
	out := &watched{writer: outside.Stdout}
	env.Stdout = out

	code := dispatch(ctx, arguments, &env)

	if out.err != nil && !closedPipe(out.err) {
		outf(env.Stderr, "slowproof: writing the output: %v\n", out.err)

		return ExitFailure
	}

	return code
}

// watched remembers the first failure to write, which the commands themselves do not check line by line.
type watched struct {
	writer io.Writer
	err    error
}

func (out *watched) Write(data []byte) (int, error) {
	written, err := out.writer.Write(data)
	if err != nil && out.err == nil {
		out.err = err
	}

	return written, err //nolint:wrapcheck // passed on to the caller of the writer
}

// closedPipe reports whether err says that the reader of the output is gone.
// On Unix the runtime ends the program with SIGPIPE before a write returns.
func closedPipe(err error) bool {
	const brokenPipe, noData = syscall.Errno(109), syscall.Errno(232)

	return runtime.GOOS == "windows" && (errors.Is(err, brokenPipe) || errors.Is(err, noData))
}

func dispatch(ctx context.Context, arguments []string, env *Environment) int {
	if len(arguments) == 0 {
		outs(env.Stderr, usage)

		return ExitUsage
	}

	command, rest := arguments[0], arguments[1:]

	switch command {
	case "-h", "--help", "help":
		outs(env.Stdout, usage)

		return ExitOK
	case "--version", "version":
		outf(env.Stdout, "slowproof %s\n", env.Version)

		return ExitOK
	}

	chosen, found := commands()[command]
	if !found {
		outf(env.Stderr, "slowproof: unknown command %q%s\n%s", command, suggest(command), usage)

		return ExitUsage
	}

	err := chosen.run(ctx, rest, env)

	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case errors.Is(err, errUsage):
		first, _, _ := strings.Cut(chosen.usage, "\n")
		outf(env.Stderr, "slowproof %s: %v\n%s\n", command, err, first)

		return ExitUsage
	default:
		outf(env.Stderr, "slowproof %s: %v\n", command, err)

		return ExitFailure
	}
}

type handler func(ctx context.Context, arguments []string, env *Environment) error

type command struct {
	run   handler
	usage string
}

func commands() map[string]command {
	return map[string]command{
		"contract": {contract, contractUsage}, "server": {server, serverUsage}, "limits": {limits, limitsUsage},
		"run": {run, runUsage}, "status": {status, statusUsage}, "report": {reportCommand, reportUsage},
		"timer": {timerCommand, timerUsage}, "serve": {serve, serveUsage},
	}
}

func suggest(command string) string {
	best, bestDistance := "", 3

	for name := range commands() {
		if distance := editDistance(command, name); distance < bestDistance {
			best, bestDistance = name, distance
		}
	}

	if best == "" {
		return ""
	}

	return fmt.Sprintf(", did you mean %q?", best)
}

func editDistance(first, second string) int {
	previous := make([]int, len(second)+1)
	for index := range previous {
		previous[index] = index
	}

	for row := 1; row <= len(first); row++ {
		current := make([]int, len(second)+1)
		current[0] = row

		for column := 1; column <= len(second); column++ {
			cost := 1
			if first[row-1] == second[column-1] {
				cost = 0
			}

			current[column] = min(previous[column]+1, current[column-1]+1, previous[column-1]+cost)
		}

		previous = current
	}

	return previous[len(second)]
}

// flags makes the flag set of a command, which neither prints nor exits by itself.
func flags(name string) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.Usage = func() {}

	return set
}

// parse reads the options. A help request prints the usage text and ends the command.
func parse(set *flag.FlagSet, arguments []string, usageText string, env *Environment) error {
	if err := set.Parse(arguments); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			outs(env.Stdout, usageText)

			return fmt.Errorf("help: %w", err)
		}

		return usageError("%v", err)
	}

	if set.NArg() > 0 {
		return usageError("unexpected argument %q", sanitize(set.Arg(0)))
	}

	return nil
}

// sanitize writes control characters out, so that a name cannot change what the terminal shows.
func sanitize(text string) string {
	var out strings.Builder

	for _, character := range text {
		switch {
		case character < ' ' || character == 0x7f:
			fmt.Fprintf(&out, "\\x%02x", character)
		default:
			out.WriteRune(character)
		}
	}

	return out.String()
}

func databasePath(path string, env *Environment) (string, error) {
	if path != "" {
		return path, nil
	}

	if fromEnv := env.Getenv("SLOWPROOF_DB"); fromEnv != "" {
		return fromEnv, nil
	}

	found, err := store.DefaultPath(env.Getenv, env.GOOS)
	if err != nil {
		return "", fmt.Errorf("choosing the database: %w", err)
	}

	return found, nil
}

func resolveDatabase(ctx context.Context, path string, env *Environment) (*store.Store, error) {
	resolved, err := databasePath(path, env)
	if err != nil {
		return nil, err
	}

	opened, err := store.Open(ctx, resolved)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}

	return opened, nil
}

// createStore opens the database and makes it when it is not there. Only the commands that set something up do.
func createStore(ctx context.Context, path string, env *Environment) (*store.Store, error) {
	return resolveDatabase(ctx, path, env)
}

// openStore opens the database that exists. A command that only reads or runs makes nothing.
func openStore(ctx context.Context, path string, env *Environment) (*store.Store, error) {
	resolved, err := databasePath(path, env)
	if err != nil {
		return nil, err
	}

	if _, err := os.Stat(resolved); err != nil {
		return nil, fmt.Errorf("%w, there is no database at %s: start with slowproof contract", errNoStore, sanitize(resolved))
	}

	return resolveDatabase(ctx, resolved, env)
}

func absolute(path string) (string, error) {
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", sanitize(path), err)
	}

	return resolved, nil
}

// The three functions that write to the terminal. Whether the output could be written is checked once, by the
// watched writer of Main, which turns the first failure into the exit code.

func outf(writer io.Writer, format string, arguments ...any) {
	fmt.Fprintf(writer, format, arguments...) //nolint:errcheck // checked by the watched writer
}

func outln(writer io.Writer, arguments ...any) {
	fmt.Fprintln(writer, arguments...) //nolint:errcheck // checked by the watched writer
}

func outs(writer io.Writer, arguments ...any) {
	fmt.Fprint(writer, arguments...) //nolint:errcheck // checked by the watched writer
}

// closeAfter closes the database once a command is done with it, and keeps the first error that came before.
func closeAfter(opened *store.Store, err error) error {
	if closeErr := opened.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}

	return err
}
