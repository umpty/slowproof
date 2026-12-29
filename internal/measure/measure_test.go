package measure_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/measure"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

var errBroken = errors.New("broken")

type clock struct {
	mutex sync.Mutex
	now   time.Time
}

func (c *clock) Now() time.Time {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return c.now
}

func (c *clock) advance(duration time.Duration) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.now = c.now.Add(duration)
}

func (c *clock) set(moment time.Time) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	c.now = moment
}

type machine struct {
	link       around.Link
	quiet      around.Delta
	afterQuiet *around.Delta
	quiets     int
	asked      []string
	calls      int
	mutex      sync.Mutex
	at         time.Time
	rx, tx     uint64
	ticks      around.Ticks
	moved      func() (uint64, uint64)
}

func (m *machine) Link(_ context.Context, iface string) around.Link {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	m.asked = append(m.asked, iface)

	return m.link
}

func (*machine) Default(context.Context) string { return "default0" }

func (m *machine) Quiet(_ context.Context, iface string, _ time.Duration) (around.Delta, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	m.asked = append(m.asked, iface)

	m.quiets++
	if m.quiets > 1 && m.afterQuiet != nil {
		return *m.afterQuiet, nil
	}

	return m.quiet, nil
}

func (m *machine) Snapshot(_ context.Context, iface string) around.Snapshot {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	m.asked = append(m.asked, iface)

	m.calls++
	m.at = m.at.Add(time.Second)

	if m.moved != nil {
		m.rx, m.tx = m.moved()
	}

	return around.Snapshot{At: m.at, Counters: around.Counters{Rx: m.rx, Tx: m.tx, OK: true}, CPU: m.ticks}
}

type tester struct {
	clock    *clock
	down     ndt7.Result
	up       ndt7.Result
	downErrs []error
	upErr    error
	rttErr   error
	calls    []string
	jump     time.Duration
	rttJump  time.Duration
	mutex    sync.Mutex
}

func (t *tester) record(call string) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	t.calls = append(t.calls, call)
}

func (t *tester) RTT(_ context.Context, address string) (time.Duration, error) {
	t.record("rtt " + address)

	if t.rttJump > 0 {
		t.clock.advance(t.rttJump)
	}

	return 12 * time.Millisecond, t.rttErr
}

func (t *tester) Download(_ context.Context, address string, _ ndt7.Options) (ndt7.Result, error) {
	t.record("down " + address)

	t.mutex.Lock()
	defer t.mutex.Unlock()

	if t.jump > 0 {
		t.clock.advance(t.jump)
	}

	if len(t.downErrs) > 0 {
		err := t.downErrs[0]
		t.downErrs = t.downErrs[1:]

		return ndt7.Result{}, err
	}

	return t.down, nil
}

func (t *tester) Upload(_ context.Context, address string, _ ndt7.Options) (ndt7.Result, error) {
	t.record("up " + address)

	return t.up, t.upErr
}

type lab struct {
	store   *store.Store
	clock   *clock
	machine *machine
	tester  *tester
	runner  *measure.Runner
	locates int
	path    string
}

func newLab(t *testing.T, server string) *lab {
	t.Helper()

	l := &lab{clock: &clock{now: time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)}}
	l.path = filepath.Join(t.TempDir(), "slowproof.db")

	opened, err := store.Open(t.Context(), l.path)
	noError(t, err)

	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})

	l.store = opened
	l.machine = &machine{
		link:  around.Link{Kind: record.LinkEthernet, Mbit: 1000},
		quiet: around.Delta{Seconds: 1.5, RxBytes: 100, TxBytes: 100, CPU: 3},
		at:    l.clock.now,
		ticks: around.Ticks{Busy: 5, Total: 100, OK: true},
	}
	l.tester = &tester{
		clock: l.clock,
		down:  ndt7.Result{Bytes: 600_000_000, Bps: 800_000_000, Moved: 600_000_000, Elapsed: 6 * time.Second},
		up:    ndt7.Result{Bytes: 60_000_000, Bps: 80_000_000, Moved: 62_000_000, Elapsed: 6 * time.Second},
	}
	l.runner = &measure.Runner{
		Store: opened, Clock: l.clock, Machine: l.machine, Tester: l.tester, Idle: time.Millisecond,
		Route: func(context.Context, string) around.Path { return around.Path{Iface: "eth7"} },
		Locate: func(context.Context) ([]ndt7.Target, error) {
			l.locates++

			return []ndt7.Target{{Download: "wss://one.example.org/d", Upload: "wss://one.example.org/u"}, {Download: "wss://two.example.org/d", Upload: "wss://two.example.org/u"}}, nil
		},
	}

	contract := &record.Contract{
		SetAt: l.clock.now,
		Down:  record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000},
		Up:    record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000},
	}
	if _, err := opened.SetContract(t.Context(), contract); err != nil {
		t.Fatal(err)
	}

	settings := store.Defaults()
	settings.MonthLimit = 500_000_000_000

	switch server {
	case record.ServerOwn:
		settings.ServerKind, settings.ServerURL = record.ServerOwn, "wss://198.51.100.9:8080"
	case record.ServerMLab:
		settings.ServerKind, settings.MLabConsent = record.ServerMLab, "2027-03-01"
	}

	noError(t, opened.SaveSettings(t.Context(), &settings))

	return l
}

func (l *lab) settings(t *testing.T, change func(*store.Settings)) {
	t.Helper()

	settings, err := l.store.Settings(t.Context())
	noError(t, err)

	change(&settings)

	noError(t, l.store.SaveSettings(t.Context(), &settings))
}

func (l *lab) runs(t *testing.T) []record.Run {
	t.Helper()

	runs, err := l.store.Runs(t.Context(), "", "")
	noError(t, err)

	return runs
}

// nextDue moves the clock to the next planned moment and returns it.
func (l *lab) nextDue(t *testing.T) time.Time {
	t.Helper()

	next, found, err := l.store.NextSlot(t.Context(), l.clock.Now())
	noError(t, err)

	if !found {
		tomorrow := l.clock.Now().AddDate(0, 0, 1)
		l.clock.set(time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 1, 0, 0, time.UTC))

		_, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)

		if next, found, err = l.store.NextSlot(t.Context(), l.clock.Now()); err != nil || !found {
			t.Fatalf("no next slot: %v", err)
		}
	}

	l.clock.set(next.Add(2 * time.Minute))

	return next.In(time.UTC)
}

func TestNothingIsDueBeforeTheFirstPlannedMoment(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	if outcome.Run != nil || outcome.Next.IsZero() || outcome.Missed != 0 {
		t.Errorf("got %+v", outcome)
	}

	if len(l.tester.calls) != 0 {
		t.Errorf("the network was used with nothing due: %v", l.tester.calls)
	}

	if len(l.runs(t)) != 0 {
		t.Error("something was recorded with nothing due")
	}
}

func is[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// firstDue plans the day and moves the clock to the first planned moment.
func (l *lab) firstDue(t *testing.T) time.Time {
	t.Helper()

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	return l.nextDue(t)
}

func TestDueTestIsMeasured(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	due := l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	run := outcome.Run
	if run == nil {
		t.Fatal("nothing was measured at a planned moment")
	}

	is(t, "state", run.State, record.StateDone)
	is(t, "origin", run.Origin, record.OriginPlan)
	is(t, "planned moment", run.PlannedAt.Equal(due), true)
	is(t, "the test began when the clock says", run.At.Equal(due.Add(2*time.Minute)), true)
	is(t, "the day is the day the test began", run.Day, run.At.Format(time.DateOnly))
	is(t, "download", run.DownBps, 800_000_000)
	is(t, "upload", run.UpBps, 80_000_000)
	is(t, "server", run.ServerHost, "198.51.100.9")
	is(t, "round trip", run.RTTMillis, 12)
	is(t, "link", run.Around.Link, record.LinkEthernet)
	is(t, "processor", run.Around.CPUBefore, 3)
	is(t, "idle traffic", run.Around.IdleRx, 533)
	is(t, "data", run.DataBytes, measure.Moved(600_000_000+62_000_000))
}

func TestMeasuredTestCountsOnceAndOnlyOnce(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	due := l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	contract, err := l.store.Contract(t.Context())
	noError(t, err)
	is(t, "group", judge.Judge(outcome.Run, contract).Group, judge.GroupCounted)

	again, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "the same slot measured twice", again.Run != nil && again.Run.At.Equal(due), false)
}

func TestDaysWithoutTheComputerAreNotMeasuredNeverFailed(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	_, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	l.clock.set(l.clock.Now().AddDate(0, 0, 3).Add(7 * time.Hour))

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	runs := l.runs(t)
	missed := 0

	for index := range runs {
		if runs[index].State == record.StateNotMeasured {
			missed++

			is(t, "reason", runs[index].Reason, record.ReasonMissed)
		} else {
			is(t, "only the due test was measured", runs[index].At.Equal(outcome.Run.At), true)
		}
	}

	is(t, "missed counted", outcome.Missed, missed)
	is(t, "about twelve missed after three days of four a day", outcome.Missed >= 12 && outcome.Missed <= 16, true)

	contracts, err := l.store.Contracts(t.Context())
	noError(t, err)

	tally := judge.Count(runs, contracts)
	is(t, "groups add up to the runs", tally.Sum(), len(runs))
	is(t, "not measured", tally.Group[judge.GroupNotMeasured], outcome.Missed)
}

func TestSurroundingsSetARunAside(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		change func(*lab)
		reason judge.Reason
	}{
		"wifi":    {func(l *lab) { l.machine.link = around.Link{Kind: record.LinkWiFi} }, judge.ReasonWiFi},
		"vpn":     {func(l *lab) { l.machine.link = around.Link{Kind: record.LinkVPN} }, judge.ReasonVPN},
		"busy":    {func(l *lab) { l.machine.quiet.CPU = 90 }, judge.ReasonCPUBusy},
		"unknown": {func(l *lab) { l.machine.quiet.CPU = record.Unknown }, judge.ReasonCPUUnknown},
		"background download": {func(l *lab) {
			l.machine.quiet.RxBytes = 90_000_000
		}, judge.ReasonTraffic},
		"traffic after the test": {func(l *lab) {
			l.machine.afterQuiet = &around.Delta{Seconds: 1.5, RxBytes: 90_000_000, TxBytes: 100}
		}, judge.ReasonTraffic},
		"slow port": {func(l *lab) { l.machine.link.Mbit = 100 }, judge.ReasonLinkSlow},
	} {
		l := newLab(t, record.ServerOwn)
		test.change(l)

		_, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)

		l.nextDue(t)

		outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
		if err != nil || outcome.Run == nil {
			t.Fatalf("%s: %v %+v", name, err, outcome)
		}

		contract, err := l.store.Contract(t.Context())
		noError(t, err)

		verdict := judge.Judge(outcome.Run, contract)

		want := judge.GroupSetAside
		if test.reason == judge.ReasonTraffic {
			want = judge.GroupOtherTraffic
		}

		if verdict.Group != want || verdict.Primary() != test.reason {
			t.Errorf("%s: got %+v from %+v", name, verdict, outcome.Run.Around)
		}
	}
}

func TestFailuresAreRecordedWithTheirKind(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		prepare func(*lab)
		state   record.State
		reason  string
	}{
		"cannot connect":    {func(l *lab) { l.tester.rttErr = &net.OpError{Op: opDial, Err: errBroken} }, record.StateFailed, record.ReasonConnect},
		"times out":         {func(l *lab) { l.tester.downErrs = []error{context.DeadlineExceeded} }, record.StateFailed, record.ReasonTimeout},
		"upload fails":      {func(l *lab) { l.tester.upErr = errBroken }, record.StateFailed, record.ReasonAborted},
		"refused":           {func(l *lab) { l.tester.downErrs = []error{ndt7.ErrRefused} }, record.StateNotMeasured, record.ReasonRefused},
		"not a test server": {func(l *lab) { l.tester.downErrs = []error{ndt7.ErrProtocol} }, record.StateNotMeasured, record.ReasonProtocol},
		"interrupted":       {func(l *lab) { l.tester.downErrs = []error{context.Canceled} }, record.StateNotMeasured, record.ReasonInterrupted},
	} {
		l := newLab(t, record.ServerOwn)
		test.prepare(l)

		_, err := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, err)

		l.nextDue(t)

		outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
		if err != nil || outcome.Run == nil {
			t.Fatalf("%s: %v", name, err)
		}

		if outcome.Run.State != test.state || outcome.Run.Reason != test.reason {
			t.Errorf("%s: got %s %s", name, outcome.Run.State, outcome.Run.Reason)
		}

		if got := l.runs(t); len(got) != 1 || got[0].State != test.state {
			t.Errorf("%s: stored %+v", name, got)
		}
	}
}

func TestFailureBeforeTheTestStillHasItsSurroundings(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.rttErr = &net.OpError{Op: opDial, Err: errBroken}

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	if err != nil || outcome.Run == nil {
		t.Fatal(err)
	}

	contract, err := l.store.Contract(t.Context())
	noError(t, err)

	if verdict := judge.Judge(outcome.Run, contract); verdict.Group != judge.GroupFailed || len(verdict.Reasons) != 0 {
		t.Errorf("a failure on a quiet cable was judged %+v from %+v", verdict, outcome.Run.Around)
	}
}

func TestSleepDuringATestIsNotAFailure(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.tester.jump = 3 * time.Hour

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	if err != nil || outcome.Run == nil {
		t.Fatal(err)
	}

	if outcome.Run.State != record.StateNotMeasured || outcome.Run.Reason != record.ReasonSlept {
		t.Errorf("got %s %s", outcome.Run.State, outcome.Run.Reason)
	}
}

func TestManualRunIsOutsideThePlanAndKeepsTheSlot(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	manual, err := l.runner.Once(t.Context(), record.OriginManual)
	if err != nil || manual.Run == nil || manual.Run.Origin != record.OriginManual {
		t.Fatalf("got %+v, %v", manual, err)
	}

	planned, err := l.runner.Once(t.Context(), record.OriginPlan)
	if err != nil || planned.Run == nil || planned.Run.Origin != record.OriginPlan {
		t.Errorf("a manual run used up the planned slot: %+v %v", planned, err)
	}

	contract, err := l.store.Contract(t.Context())
	noError(t, err)

	if verdict := judge.Judge(manual.Run, contract); verdict.Group != judge.GroupManual {
		t.Errorf("got %+v", verdict)
	}
}

func TestDataLimitIsCountedAndKept(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	contract, err := l.store.Contract(t.Context())
	noError(t, err)

	settings, err := l.store.Settings(t.Context())
	noError(t, err)

	worst := measure.Estimate(contract, &settings).Worst
	limit := worst*3 + worst/2
	l.settings(t, func(s *store.Settings) { s.MonthLimit = limit })

	_, err = l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)

	var done, blocked int

	for range 8 {
		l.nextDue(t)

		outcome, step := l.runner.Once(t.Context(), record.OriginPlan)
		noError(t, step)

		if outcome.Run != nil && outcome.Run.State == record.StateDone {
			done++
		}

		if outcome.Run != nil && outcome.Run.Reason == record.ReasonDataLimit {
			blocked++
		}
	}

	is(t, "some tests were made", done >= 1, true)
	is(t, "some tests were stopped by the limit", blocked >= 1, true)

	used, err := l.store.DataUsed(t.Context(), "2027-03")
	noError(t, err)
	is(t, "the limit holds", used <= limit, true)
}

func TestManualRunCannotPassTheDataLimit(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.settings(t, func(s *store.Settings) { s.MonthLimit = 1000 })

	manual, err := l.runner.Once(t.Context(), record.OriginManual)
	is(t, "refused", errors.Is(err, measure.ErrLimit), true)
	is(t, "nothing recorded", manual.Run == nil, true)
	is(t, "the network was not used", len(l.tester.calls), 0)
}

func TestMLabNeedsAgreementFirst(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerMLab)
	l.settings(t, func(s *store.Settings) { s.MLabConsent = "" })

	for _, origin := range []record.Origin{record.OriginPlan, record.OriginManual} {
		_, err := l.runner.Once(t.Context(), origin)
		if !errors.Is(err, measure.ErrNotSetUp) || !errors.Is(err, measure.ErrNotConsent) {
			t.Errorf("got %v", err)
		}
	}

	if l.locates != 0 || len(l.tester.calls) != 0 {
		t.Errorf("M-Lab was asked %d times and the network used for %v before the user agreed", l.locates, l.tester.calls)
	}
}

func TestMLabTriesTheNextServerWhenOneRefuses(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerMLab)
	l.tester.downErrs = []error{ndt7.ErrRefused}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "state", outcome.Run.State, record.StateDone)
	is(t, "host", outcome.Run.ServerHost, "two.example.org")
	is(t, "M-Lab asked", l.locates, 1)
}

func TestMLabThatRefusesEveryServerIsNotAFailure(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerMLab)
	l.tester.downErrs = []error{ndt7.ErrRefused, ndt7.ErrRefused}
	l.firstDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	noError(t, err)
	is(t, "state", outcome.Run.State, record.StateNotMeasured)
	is(t, "reason", outcome.Run.Reason, record.ReasonRefused)
}

func TestMLabAllowsFourTestsADay(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerMLab)
	l.settings(t, func(s *store.Settings) { s.PerDay = 10 })

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.clock.set(time.Date(2027, time.March, 1, 23, 59, 0, 0, time.UTC))

	var made int

	for range 6 {
		outcome, err := l.runner.Once(t.Context(), record.OriginManual)
		if errors.Is(err, measure.ErrDayLimit) {
			continue
		}

		if err != nil || outcome.Run == nil {
			t.Fatal(err)
		}

		made++
	}

	if made != measure.MLabPerDay {
		t.Errorf("%d tests in one day at a server that allows %d", made, measure.MLabPerDay)
	}

	slots, err := l.store.PendingSlots(t.Context(), time.Date(2027, time.March, 2, 0, 0, 0, 0, time.UTC))
	noError(t, err)

	if planned := len(slots); planned > measure.MLabPerDay {
		t.Errorf("%d moments planned for a day", planned)
	}
}

func TestMissingOrLeakyTokenFile(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	l.settings(t, func(s *store.Settings) { s.TokenFile = filepath.Join(t.TempDir(), "missing") })

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	if !errors.Is(err, measure.ErrTokenFile) || outcome.Run == nil || outcome.Run.State != record.StateNotMeasured || outcome.Run.Reason != record.ReasonServerUnknown {
		t.Errorf("got %+v, %v", outcome.Run, err)
	}

	big := filepath.Join(t.TempDir(), "big")
	noError(t, os.WriteFile(big, []byte(strings.Repeat("x", 5000)), 0o600))

	l.settings(t, func(s *store.Settings) { s.TokenFile = big })

	if _, err := l.runner.Once(t.Context(), record.OriginManual); !errors.Is(err, measure.ErrTokenFile) {
		t.Errorf("got %v", err)
	}
}

func TestTokenNeverReachesTheDatabase(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)
	tokenFile := filepath.Join(t.TempDir(), "token")

	noError(t, os.WriteFile(tokenFile, []byte("hunter2-secret\n"), 0o600))

	l.settings(t, func(s *store.Settings) { s.TokenFile = tokenFile })
	l.tester.downErrs = []error{errors.New(`Get "wss://127.0.0.1:9/ndt/v7/download?access_token=hunter2-secret": dial tcp 127.0.0.1:9: connect: refused (hunter2-secret)`)} //nolint:err113 // a value for a test

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	outcome, err := l.runner.Once(t.Context(), record.OriginPlan)
	if err != nil || outcome.Run == nil {
		t.Fatal(err)
	}

	for _, call := range l.tester.calls {
		if !strings.Contains(call, "hunter2-secret") && strings.HasPrefix(call, "down") {
			t.Errorf("the token was not sent: %s", call)
		}
	}

	raw, err := os.ReadFile(l.path)
	noError(t, err)

	if strings.Contains(string(raw), "hunter2") {
		t.Error("the token is in the database file")
	}

	if strings.Contains(outcome.Run.Detail, "198.51.100.9") {
		t.Errorf("an address is in the detail: %q", outcome.Run.Detail)
	}
}

func TestRunsThatNeverFinishedAreClosedByTheNextCall(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	stale := record.Run{ContractID: 1, At: l.clock.Now().Add(-time.Hour), Day: "2027-03-01", Origin: record.OriginPlan, State: record.StateRunning}
	noError(t, l.store.AddRun(t.Context(), &stale))

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	runs := l.runs(t)
	if len(runs) != 1 || runs[0].State != record.StateNotMeasured || runs[0].Reason != record.ReasonInterrupted {
		t.Errorf("got %+v", runs)
	}
}

func TestTwoProgramsAtOnceMeasureOnce(t *testing.T) {
	t.Parallel()

	l := newLab(t, record.ServerOwn)

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); err != nil {
		t.Fatal(err)
	}

	l.nextDue(t)

	second, err := store.Open(t.Context(), l.path)
	noError(t, err)

	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Error(err)
		}
	})

	other := *l.runner
	other.Store = second

	var group sync.WaitGroup

	for _, runner := range []*measure.Runner{l.runner, &other} {
		group.Go(func() {
			if _, err := runner.Once(context.Background(), record.OriginPlan); err != nil {
				t.Error(err)
			}
		})
	}

	group.Wait()

	if planned := len(l.runs(t)); planned != 1 {
		t.Errorf("%d runs for one planned moment", planned)
	}
}

func TestNotSetUp(t *testing.T) {
	t.Parallel()

	l := newLab(t, "")

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); !errors.Is(err, measure.ErrNotSetUp) {
		t.Errorf("no server: got %v", err)
	}

	l.settings(t, func(s *store.Settings) { s.ServerKind = record.ServerOwn })

	if _, err := l.runner.Once(t.Context(), record.OriginPlan); !errors.Is(err, measure.ErrNotSetUp) {
		t.Errorf("no address: got %v", err)
	}

	fresh, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "x.db"))
	noError(t, err)

	t.Cleanup(func() {
		if err := fresh.Close(); err != nil {
			t.Error(err)
		}
	})

	empty := *l.runner
	empty.Store = fresh

	if _, err := empty.Once(t.Context(), record.OriginPlan); !errors.Is(err, measure.ErrNotSetUp) || !errors.Is(err, store.ErrNoContract) {
		t.Errorf("no contract: got %v", err)
	}

	if len(l.tester.calls) != 0 {
		t.Errorf("the network was used before the setup was complete: %v", l.tester.calls)
	}
}

func TestEstimate(t *testing.T) {
	t.Parallel()

	contract := &record.Contract{
		Down: record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000},
		Up:   record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000},
	}
	settings := store.Defaults()
	use := measure.Estimate(contract, &settings)

	if use.PerTest < 700_000_000 || use.PerTest > 720_000_000 {
		t.Errorf("per test %d", use.PerTest)
	}

	if use.Worst < use.PerTest || use.PerMonth != use.PerTest*4*30 || use.WorstMonth < use.PerMonth {
		t.Errorf("%+v", use)
	}

	if use.DaysInLimit < 1 || use.DaysInLimit > 30 {
		t.Errorf("a limit of 50 GB lasts %d days at 4 tests a day on a gigabit line", use.DaysInLimit)
	}

	settings.ServerKind, settings.PerDay = record.ServerMLab, 9
	if got := measure.PerDay(&settings); got != measure.MLabPerDay {
		t.Errorf("got %d", got)
	}

	slow := record.Speeds{Max: 1000, Normal: 800, Min: 500}
	if got := measure.Cap(slow, 6); got != 10_000_000 {
		t.Errorf("a small contract got a cap of %d", got)
	}
}

func TestCleanLeavesNoSecretsAddressesOrControlCharacters(t *testing.T) {
	t.Parallel()

	got := measure.Clean("Get \"wss://x.example.org/d?access_token=abc\": dial tcp 10.1.2.3:443 and [2001:db8::1]:80 \x1b[31mred\x00\nline", "abc")
	for _, bad := range []string{"abc", "10.1.2.3", "2001:db8", "x.example.org", "\x1b", "\x00", "\n"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q is still in %q", bad, got)
		}
	}

	if long := measure.Clean(strings.Repeat("é", 500)); len([]rune(long)) > 210 {
		t.Errorf("not cut: %d", len([]rune(long)))
	}

	if got := measure.Clean("fine"); got != "fine" {
		t.Errorf("got %q", got)
	}

	if (measure.SystemClock{}).Now().IsZero() {
		t.Error("no time")
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
