package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// One program at a time: they all write their coverage to the same file, and two at once get in each other's way.
//
//nolint:gochecknoglobals // it guards a directory that all tests share
var coverage sync.Mutex

const commandContract = "contract"

func TestAnswersArguments(t *testing.T) {
	t.Parallel()

	const usage = "usage: slowproof "

	binary := build(t)

	for _, test := range []struct {
		name      string
		arguments []string
		code      int
		stdout    string
		stderr    string
	}{
		{name: "no arguments", code: 2, stderr: usage},
		{name: "help", arguments: []string{"--help"}, stdout: usage},
		{name: "short help", arguments: []string{"-h"}, stdout: usage},
		{name: "version", arguments: []string{"--version"}, stdout: "slowproof "},
		{name: "unknown command", arguments: []string{"unknown"}, code: 2, stderr: usage},
		{name: "unknown option", arguments: []string{commandContract, "--unknown"}, code: 2, stderr: "slowproof contract: wrong usage"},
		{name: "contract help", arguments: []string{commandContract, "--help"}, stdout: "usage: slowproof contract"},
		{name: "timer", arguments: []string{"timer", "cron"}, stdout: "'run' '--quiet'"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var stdout, stderr strings.Builder

			command := exec.CommandContext(t.Context(), binary, test.arguments...)
			command.Stdout = &stdout
			command.Stderr = &stderr
			command.Env = isolated(t)

			if got := exitCode(t, run(command)); got != test.code {
				t.Errorf("exit code = %d, want %d", got, test.code)
			}

			expect(t, "stdout", stdout.String(), test.stdout)
			expect(t, "stderr", stderr.String(), test.stderr)
		})
	}
}

// isolated gives a program an empty home, so that no test reads or writes the real data of the user.
func isolated(t *testing.T) []string {
	t.Helper()

	home := t.TempDir()

	return []string{"GOCOVERDIR=" + os.Getenv("GOCOVERDIR"), "HOME=" + home, "XDG_DATA_HOME=" + filepath.Join(home, "data"), "LOCALAPPDATA=" + home, "PATH=" + os.Getenv("PATH")}
}

func TestSetupAndReportThroughTheBinary(t *testing.T) {
	t.Parallel()

	binary := build(t)
	env := isolated(t)
	dir := t.TempDir()

	call := func(arguments ...string) (string, string, int) {
		var stdout, stderr strings.Builder

		command := exec.CommandContext(t.Context(), binary, arguments...)
		command.Stdout, command.Stderr, command.Env, command.Dir = &stdout, &stderr, env, dir

		code := exitCode(t, run(command))

		return stdout.String(), stderr.String(), code
	}

	if _, stderr, code := call("run"); code != 1 || !strings.Contains(stderr, "nothing is recorded yet") {
		t.Errorf("run before setup: %d %q", code, stderr)
	}

	for _, arguments := range [][]string{
		{commandContract, "--down", "1000/800/600", "--up", "100/80/50"},
		{"server", "--url", "wss://198.51.100.9:8080"},
		{"status"},
	} {
		if stdout, stderr, code := call(arguments...); code != 0 {
			t.Fatalf("%v: %d %s %s", arguments, code, stdout, stderr)
		}
	}

	if stdout, _, code := call("report"); code != 1 || stdout != "" {
		t.Errorf("a report of nothing: %d %q", code, stdout)
	}

	if _, err := os.Stat(filepath.Join(dir, "report.html")); err == nil {
		t.Error("a report of nothing was written")
	}
}

func TestFailsWhenOutputCannotBeWritten(t *testing.T) {
	t.Parallel()

	readOnly, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}

	t.Cleanup(func() { closeFile(t, readOnly) })

	var stderr strings.Builder

	command := exec.CommandContext(t.Context(), build(t), "--version")
	command.Stdout = readOnly
	command.Stderr = &stderr

	if got := exitCode(t, run(command)); got != 1 {
		t.Errorf("exit code = %d, want 1", got)
	}

	expect(t, "stderr", stderr.String(), "slowproof: ")
}

func TestStopsQuietlyWhenOutputIsClosed(t *testing.T) {
	t.Parallel()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}

	t.Cleanup(func() { closeFile(t, writer) })
	closeFile(t, reader)

	var stderr strings.Builder

	command := exec.CommandContext(t.Context(), build(t), "--help")
	command.Stdout = writer
	command.Stderr = &stderr

	err = run(command)
	if runtime.GOOS == "windows" {
		if err != nil {
			t.Errorf("run: %v, want success", err)
		}
	} else if !killedBy(err, syscall.SIGPIPE) {
		t.Errorf("run: %v, want %v", err, syscall.SIGPIPE)
	}

	expect(t, "stderr", stderr.String(), "")
}

func run(command *exec.Cmd) error {
	coverage.Lock()
	defer coverage.Unlock()

	if err := command.Run(); err != nil {
		return fmt.Errorf("%s: %w", command.Path, err)
	}

	return nil
}

func expect(t *testing.T, stream, got, want string) {
	t.Helper()

	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s = %q, want %q", stream, got, want)
	}
}

func exitCode(t *testing.T, err error) int {
	t.Helper()

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode()
	}

	if err != nil {
		t.Fatalf("run: %v", err)
	}

	return 0
}

func killedBy(err error, signal syscall.Signal) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}

	status, ok := exit.Sys().(syscall.WaitStatus)

	return ok && status.Signaled() && status.Signal() == signal
}

func closeFile(t *testing.T, file *os.File) {
	t.Helper()

	if err := file.Close(); err != nil {
		t.Errorf("close %s: %v", file.Name(), err)
	}
}

func build(t *testing.T) string {
	t.Helper()

	binary := filepath.Join(t.TempDir(), "slowproof")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}

	arguments := []string{"build", "-o", binary}
	if os.Getenv("GOCOVERDIR") != "" {
		arguments = append(arguments, "-cover", "-covermode=atomic")
	}

	if output, err := exec.CommandContext(t.Context(), "go", arguments...).CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}

	return binary
}
