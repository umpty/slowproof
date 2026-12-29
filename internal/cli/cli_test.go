package cli_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/cli"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
)

const (
	cardName      = "eth0"
	flagHelp      = "--help"
	flagDown      = "--down"
	flagUp        = "--up"
	flagListen    = "--listen"
	cmdContract   = "contract"
	cmdReport     = "report"
	cmdRun        = "run"
	cmdServer     = "server"
	cmdServe      = "serve"
	cmdStatus     = "status"
	cmdTimer      = "timer"
	flagNow       = "--now"
	flagH         = "-h"
	flagO         = "-o"
	flagOverwrite = "--overwrite"
	flagCSV       = "--csv"
	flagMLab      = "--mlab"
	flagDB        = "--db"
	flagURL       = "--url"
	flagToken     = "--token-file"
	flagFrom      = "--from"
	cmdLimits     = "limits"
	ones          = "1/1/1"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type machine struct{ syncing bool }

func (machine) Link(context.Context, string) around.Link {
	return around.Link{Kind: record.LinkEthernet, Mbit: 1000}
}

func (machine) Default(context.Context) string { return cardName }

func (m machine) Quiet(context.Context, string, time.Duration) (around.Delta, error) {
	delta := around.Delta{Seconds: 1.5, RxBytes: 10, TxBytes: 10, CPU: 2}
	if m.syncing {
		delta.TxBytes = 10_000_000
	}

	return delta, nil
}

func (machine) Snapshot(context.Context, string) around.Snapshot {
	return around.Snapshot{At: time.Now(), Counters: around.Counters{OK: true}, CPU: around.Ticks{OK: true, Busy: 1, Total: 100}}
}

type tester struct{ calls atomic.Int32 }

func (t *tester) RTT(context.Context, string) (time.Duration, error) {
	t.calls.Add(1)

	return time.Millisecond, nil
}

func (*tester) Download(context.Context, string, ndt7.Options) (ndt7.Result, error) {
	return ndt7.Result{Bytes: 100_000_000, Bps: 700_000_000, Moved: 100_000_000}, nil
}

func (*tester) Upload(context.Context, string, ndt7.Options) (ndt7.Result, error) {
	return ndt7.Result{Bytes: 10_000_000, Bps: 80_000_000, Moved: 10_000_000}, nil
}

type buffer struct {
	mutex sync.Mutex
	data  bytes.Buffer
}

func (b *buffer) Write(data []byte) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	written, err := b.data.Write(data)
	if err != nil {
		return written, fmt.Errorf("buffering: %w", err)
	}

	return written, nil
}

func (b *buffer) String() string {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	return b.data.String()
}

type session struct {
	t      *testing.T
	env    *cli.Environment
	out    *buffer
	err    *buffer
	dir    string
	tester *tester
	clock  *clock
}

func newSession(t *testing.T) *session {
	t.Helper()

	dir := t.TempDir()
	s := &session{t: t, out: &buffer{}, err: &buffer{}, dir: dir, tester: &tester{}, clock: &clock{now: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)}}
	s.env = &cli.Environment{
		Stdin: strings.NewReader(""), Stdout: s.out, Stderr: s.err,
		Getenv:     func(key string) string { return map[string]string{"SLOWPROOF_DB": filepath.Join(dir, "db")}[key] },
		Executable: filepath.Join(dir, "slowproof"), GOOS: "linux", Version: "v0.0.0", Clock: s.clock, Machine: machine{}, Tester: s.tester,
		HTTP: http.DefaultClient, Route: func(context.Context, string) around.Path { return around.Path{Iface: cardName} },
	}

	return s
}

func (s *session) run(arguments ...string) (code int, out, errText string) {
	s.t.Helper()

	s.out, s.err = &buffer{}, &buffer{}
	s.env.Stdout, s.env.Stderr = s.out, s.err
	code = cli.Main(s.t.Context(), arguments, s.env)

	return code, s.out.String(), s.err.String()
}

// fails runs a command that must end with the exit code and say the text on standard error.
func (s *session) fails(code int, text string, arguments ...string) {
	s.t.Helper()

	got, _, errText := s.run(arguments...)
	if got != code || !strings.Contains(errText, text) {
		s.t.Errorf("slowproof %v: exit %d, want %d with %q in %q", arguments, got, code, text, errText)
	}
}

func contains(t *testing.T, what, text, want string) {
	t.Helper()

	if !strings.Contains(text, want) {
		t.Errorf("%s lacks %q: %q", what, want, text)
	}
}

func (s *session) must(arguments ...string) string {
	s.t.Helper()

	code, out, errText := s.run(arguments...)
	if code != 0 {
		s.t.Fatalf("slowproof %v: exit %d: %s", arguments, code, errText)
	}

	return out
}

func (s *session) setUp() {
	s.t.Helper()
	s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")
	s.must(cmdServer, flagURL, "wss://198.51.100.9:8080")
}

func TestHelpVersionAndWrongUsage(t *testing.T) {
	t.Parallel()

	s := newSession(t)

	for _, arguments := range [][]string{{flagHelp}, {flagH}, {"help"}, {cmdContract, flagHelp}, {cmdReport, flagH}, {cmdRun, flagHelp}, {cmdLimits, flagH}, {cmdServer, flagH}, {cmdServe, flagH}, {cmdStatus, flagH}, {cmdTimer, flagH}} {
		code, out, _ := s.run(arguments...)
		if code != 0 || !strings.Contains(out, "usage: slowproof") || !strings.Contains(out, "Exit codes") {
			t.Errorf("%v: exit %d, %q", arguments, code, out)
		}
	}

	if code, out, _ := s.run("--version"); code != 0 || out != "slowproof v0.0.0\n" {
		t.Errorf("version: %d %q", code, out)
	}

	for _, test := range []struct {
		arguments []string
		want      string
	}{
		{nil, "usage: slowproof"},
		{[]string{"rep0rt"}, `did you mean "report"`},
		{[]string{"nonsense"}, "unknown command"},
		{[]string{cmdContract, "--bogus"}, "flag provided but not defined"},
		{[]string{cmdContract, "extra"}, "unexpected argument"},
		{[]string{cmdContract, flagDown, "1000/800/600"}, "give both"},
		{[]string{cmdContract, flagDown, "600/800/1000", flagUp, ones}, "each at most the one before"},
		{[]string{cmdContract, flagDown, "x", flagUp, ones}, "max/normal/min"},
		{[]string{cmdContract, flagDown, ones, flagUp, ones, "--share", "100"}, "flag provided but not defined"},
		{[]string{cmdLimits, "--per-day", "99"}, "from 1 to 16"},
		{[]string{cmdLimits, "--seconds", "1"}, "from 2 to 15"},
		{[]string{cmdLimits, "--connections", "9"}, "from 1 to 8"},
		{[]string{cmdLimits, "--month", "lots"}, "kB, MB, GB or TB"},
		{[]string{cmdServer, flagMLab, flagURL, "wss://x"}, "not both"},
		{[]string{cmdServer, flagToken, "x"}, "goes with --url"},
		{[]string{cmdServer, flagURL, "http://example.org"}, "wss://"},
		{[]string{cmdReport, flagFrom, "yesterday"}, "date such as"},
		{[]string{cmdReport, flagFrom, "2027-02-01", "--to", "2027-01-01"}, "after --to"},
		{[]string{cmdReport, "--lang", "fr"}, "--lang is one of"},
		{[]string{cmdTimer}, "name systemd"},
		{[]string{cmdTimer, "windows"}, "not systemd"},
		{[]string{cmdServe, "--cert", "x"}, "go together"},
		{[]string{cmdServe, "--max-tests", "0"}, "at least 1"},
	} {
		code, _, errText := s.run(test.arguments...)
		if code != 2 || !strings.Contains(errText, test.want) {
			t.Errorf("%v: exit %d, %q", test.arguments, code, errText)
		}
	}
}

func TestNothingIsMadeOrSentWithoutSetup(t *testing.T) {
	t.Parallel()

	s := newSession(t)

	for _, arguments := range [][]string{{cmdRun}, {cmdStatus}, {cmdReport}, {cmdRun, flagNow}} {
		code, _, errText := s.run(arguments...)
		if code != 1 || !strings.Contains(errText, "nothing is recorded yet") {
			t.Errorf("%v: exit %d, %q", arguments, code, errText)
		}
	}

	if _, err := os.Stat(filepath.Join(s.dir, "db")); err == nil {
		t.Error("a command that only reads made the database")
	}

	if s.tester.calls.Load() != 0 {
		t.Error("the network was used")
	}
}

func TestContractShowsTheUseOfDataBeforeAnythingRuns(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	out := s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")

	for _, want := range []string{"1000 / 800 / 600", "Data: about", "a month", "Limit: 50.0 GB a month", "tests stop"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}

	if again := s.must(cmdContract); !strings.Contains(again, "1000 / 800 / 600") {
		t.Errorf("the contract was not kept: %q", again)
	}

	s.must(cmdLimits, "--per-day", "1", "--month", "200GB")

	if out := s.must(cmdLimits); strings.Contains(out, "tests stop") || !strings.Contains(out, "1 a day") {
		t.Errorf("got %q", out)
	}
}

func mlabSession(t *testing.T) (*session, *atomic.Int32) {
	t.Helper()

	var asked atomic.Int32

	locate := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(writer, "no", http.StatusServiceUnavailable)
	}))
	t.Cleanup(locate.Close)

	s := newSession(t)
	base := s.env.Getenv
	s.env.Getenv = func(key string) string {
		if key == "SLOWPROOF_LOCATE_URL" {
			return locate.URL
		}

		return base(key)
	}
	s.env.HTTP = locate.Client()
	s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")

	return s, &asked
}

func TestMLabNeedsAnAnswerAndNothingIsAskedUntilThen(t *testing.T) {
	t.Parallel()

	s, asked := mlabSession(t)

	s.fails(2, "public address", cmdServer, flagMLab)
	s.fails(1, "not set up", cmdRun, flagNow)

	s.env.Terminal = true
	s.env.Stdin = strings.NewReader("no\n")
	s.fails(1, "not agreed", cmdServer, flagMLab)

	s.env.Stdin = strings.NewReader("no\n")
	s.fails(1, "publishes every test in an open data set, together with the public address of this computer", cmdServer, flagMLab)

	if strings.Contains(s.must(cmdServer), "agreed on") {
		t.Error("a no was taken for a yes")
	}

	s.fails(1, "not set up", cmdRun, flagNow)

	if asked.Load() != 0 {
		t.Fatalf("M-Lab was asked %d times before the user agreed", asked.Load())
	}
}

func TestMLabAfterAgreementIsAskedAndLimited(t *testing.T) {
	t.Parallel()

	s, asked := mlabSession(t)
	s.env.Terminal = true
	s.env.Stdin = strings.NewReader("yes\n")

	contains(t, "the answer", s.must(cmdServer, flagMLab), "published with the public address")
	contains(t, "what became of the run", s.must(cmdRun, flagNow), "not measured")

	if asked.Load() != 1 {
		t.Errorf("M-Lab was asked %d times", asked.Load())
	}

	contains(t, "the limits", s.must(cmdLimits), "4 a day")
	s.fails(2, "M-Lab", cmdLimits, "--seconds", "12")
}

func TestRunMeasuresAndTellsWhatBecameOfIt(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()

	if out := s.must(cmdRun); !strings.Contains(out, "nothing is due, the next test is at") {
		t.Fatalf("got %q", out)
	}

	out := s.must(cmdRun, flagNow)
	if !strings.Contains(out, "download 700.0 Mbit/s, upload 80.0 Mbit/s: outside the plan, not counted") {
		t.Errorf("got %q", out)
	}

	if quiet := s.must(cmdRun, flagNow, "--quiet"); quiet != "" {
		t.Errorf("--quiet printed %q", quiet)
	}

	status := s.must(cmdStatus)
	for _, want := range []string{"Runs: 2", "outside the plan 2", "Data used in 2027-03", "Server: your own, 198.51.100.9"} {
		if !strings.Contains(status, want) {
			t.Errorf("status lacks %q: %s", want, status)
		}
	}

	s.clock.now = s.clock.now.AddDate(0, 0, 2)

	_, _, errText := s.run(cmdRun)
	contains(t, "the message", errText, "planned tests were found past their time")
}

func TestReportWritesBothFiles(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)
	s.must(cmdRun, flagNow)

	page, table := filepath.Join(s.dir, "r.html"), filepath.Join(s.dir, "r.csv")

	out := s.must(cmdReport, flagO, page, flagCSV, table, "--lang", "nl")
	contains(t, "the terminal text", out, "Measured 0 times")
	contains(t, "the terminal text", out, "Not in it: public address")

	html, err := os.ReadFile(page) //nolint:gosec // a file of the test
	noError(t, err)
	contains(t, "the report", string(html), "geen gecertificeerde meting")

	rows, err := os.ReadFile(table) //nolint:gosec // a file of the test
	noError(t, err)

	if got := strings.Count(string(rows), "\n"); got != 3 {
		t.Errorf("the table has %d lines, want a header and two runs", got)
	}
}

func TestReportDoesNotReplaceWhatIsThere(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)

	page := filepath.Join(s.dir, "r.html")
	s.must(cmdReport, flagO, page)

	before, err := os.ReadFile(page) //nolint:gosec // a file of the test
	noError(t, err)

	s.fails(1, flagOverwrite, cmdReport, flagO, page)

	after, err := os.ReadFile(page) //nolint:gosec // a file of the test
	noError(t, err)

	if !bytes.Equal(before, after) {
		t.Error("the report was changed by a refused call")
	}

	s.must(cmdReport, flagO, page, flagOverwrite)

	entries, err := os.ReadDir(s.dir)
	noError(t, err)

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".slowproof-") {
			t.Errorf("a temporary file stayed: %s", entry.Name())
		}
	}

	s.fails(2, "two different files", cmdReport, flagO, page, flagCSV, page)
}

func TestReportToStandardOutputIsAlone(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)

	out := s.must(cmdReport, flagO, "-")
	if !strings.HasPrefix(out, "<!doctype html>") {
		t.Errorf("standard output starts with %q", out[:min(40, len(out))])
	}

	s.fails(1, "nothing to report", cmdReport, flagFrom, "2030-01-01", flagO, filepath.Join(s.dir, "none.html"))
}

func TestReportRefusesTwoContracts(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)
	s.must(cmdContract, flagDown, "500/400/300", flagUp, "50/40/30")
	s.must(cmdRun, flagNow)

	code, _, errText := s.run(cmdReport, flagO, filepath.Join(s.dir, "x.html"))
	if code != 1 || !strings.Contains(errText, "two contracts") {
		t.Errorf("got %d %q", code, errText)
	}
}

func TestTimerFilesNameTheProgramAndTheDatabase(t *testing.T) {
	t.Parallel()

	s := newSession(t)

	service := s.must(cmdTimer, "systemd", flagDB, filepath.Join(s.dir, "my data.db"))
	program := strings.ReplaceAll(s.env.Executable, `\`, `\\`)
	if !strings.Contains(service, `ExecStart="`+program+`" "run" "--quiet" "--db" "`) || !strings.Contains(service, "my data.db") {
		t.Errorf("got %q", service)
	}

	if timerText := s.must(cmdTimer, "systemd", "--timer"); !strings.Contains(timerText, "OnCalendar=*:0/15") || !strings.Contains(timerText, "Persistent=true") {
		t.Errorf("got %q", timerText)
	}

	if plist := s.must(cmdTimer, "launchd"); !strings.Contains(plist, "<integer>900</integer>") {
		t.Errorf("got %q", plist)
	}

	if line := s.must(cmdTimer, "cron"); !strings.HasPrefix(line, "*/15 * * * * '"+s.env.Executable+"' 'run' '--quiet'") {
		t.Errorf("got %q", line)
	}

	s.env.Executable = "slowproof"
	if code, _, _ := s.run(cmdTimer, "cron"); code != 1 {
		t.Errorf("a program without a known place gave %d", code)
	}

	s.env.Executable = "/odd\npath/slowproof"
	if code, _, _ := s.run(cmdTimer, "cron"); code != 1 {
		t.Errorf("a path with a line break gave %d", code)
	}
}

func TestServeNeedsProtectionBeyondThisComputer(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	short := filepath.Join(s.dir, "short")

	noError(t, os.WriteFile(short, []byte("tiny\n"), 0o600))

	for _, test := range []struct {
		arguments []string
		want      string
	}{
		{[]string{cmdServe, flagListen, "0.0.0.0:0"}, "give --token-file and --cert"},
		{[]string{cmdServe, flagListen, "8.8.8.8:0", flagToken, short}, "fewer than 16"},
		{[]string{cmdServe, flagListen, "example.org:0"}, "give --token-file and --cert"},
	} {
		if code, _, errText := s.run(test.arguments...); code != 2 || !strings.Contains(errText, test.want) {
			t.Errorf("%v: %d %q", test.arguments, code, errText)
		}
	}

	if code, _, _ := s.run(cmdServe, flagToken, filepath.Join(s.dir, "missing")); code != 1 {
		t.Errorf("a missing token file gave %d", code)
	}

	if code, _, _ := s.run(cmdServe, "--cert", "missing", "--key", "missing"); code != 1 {
		t.Errorf("a missing certificate gave %d", code)
	}
}

func TestServeAnswersAndStops(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)

	go func() { done <- cli.Main(ctx, []string{cmdServe, flagListen, "127.0.0.1:0"}, s.env) }()

	var address string

	for range 200 {
		if line := s.err.String(); strings.HasPrefix(line, "listening on ") {
			address = strings.TrimSpace(strings.TrimPrefix(line, "listening on "))

			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	if address == "" {
		t.Fatal("the server never said where it listens")
	}

	target, err := ndt7.WithPath("ws://"+address, "")
	noError(t, err)

	if _, err := ndt7.NewMeter().Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 20, Connections: 1}); err != nil {
		t.Error(err)
	}

	cancel()

	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
}

func TestRealEnvironment(t *testing.T) {
	t.Parallel()

	env := cli.Real("v1")
	if env.Version != "v1" || env.Clock == nil || env.Machine == nil || env.Tester == nil || env.GOOS == "" {
		t.Errorf("%+v", env)
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func TestServerOnThisComputerIsRefusedAndOneInTheHomeIsWarnedAbout(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")
	s.fails(2, "would not cross the connection", cmdServer, flagURL, "ws://127.0.0.1:9")
	s.fails(2, "would not cross the connection", cmdServer, flagURL, "ws://localhost:9")

	contains(t, "the server", s.must(cmdServer, flagURL, "ws://192.168.1.5:8080"), "every result is set aside")
	contains(t, "the status", s.must(cmdStatus), "private network")
}

func TestTheSameContractTypedAgainIsTheSameContract(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)
	s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")
	s.must(cmdRun, flagNow)

	page := filepath.Join(s.dir, "r.html")
	s.must(cmdReport, flagO, page)
}

func TestAServerNameThatLeadsToTheHomeIsWarnedAboutToo(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.env.Route = func(context.Context, string) around.Path { return around.Path{Iface: cardName, Private: true} }
	s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50")

	contains(t, "the server", s.must(cmdServer, flagURL, "wss://test.home.example:8443"), "every result is set aside")
	contains(t, "the status", s.must(cmdStatus), "private network")
}

func TestAReportOverPartOfTheRecordNamesTheRunsOutsideIt(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()
	s.must(cmdRun, flagNow)
	s.clock.now = s.clock.now.AddDate(0, 0, 2)
	s.must(cmdRun, flagNow)

	whole := s.must(cmdReport, flagO, "-")
	if strings.Contains(whole, "more runs") {
		t.Error("a report over everything names runs outside it")
	}

	part := s.must(cmdReport, flagFrom, "2027-03-03", flagO, "-")
	contains(t, "the part", part, "more runs, from 2027-03-01 to 2027-03-0")
}

func TestTheProgramOfTheTimerCanBeGiven(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	program := filepath.Join(s.dir, "stable", "slowproof")

	line := s.must(cmdTimer, "cron", "--program", program)
	if !strings.Contains(line, "'"+program+"' 'run'") || strings.Contains(line, s.env.Executable) {
		t.Errorf("got %q", line)
	}
}

func TestAContractAboveWhatThePortShowsIsToldAtSetUp(t *testing.T) {
	t.Parallel()

	s := newSession(t)

	contains(t, "the contract", s.must(cmdContract, flagDown, "1000/950/900", flagUp, "100/80/50"), "shows at most 940 Mbit/s of payload")

	if out := s.must(cmdContract, flagDown, "1000/800/600", flagUp, "100/80/50"); strings.Contains(out, "shows at most") {
		t.Errorf("a contract the port can show gets a warning: %s", out)
	}
}
