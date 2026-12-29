package store_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

func open(t *testing.T) (opened *store.Store, path string) {
	t.Helper()

	path = filepath.Join(t.TempDir(), "data", "slowproof.db")

	opened, err := store.Open(t.Context(), path)
	noError(t, err)

	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})

	return opened, path
}

func TestDatabaseIsForItsOwnerAlone(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == goWindows {
		t.Skip("no permission bits")
	}

	_, path := open(t)

	for _, name := range []string{path, filepath.Dir(path)} {
		info, err := os.Stat(name)
		noError(t, err)

		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is open to others: %v", name, info.Mode())
		}
	}

	noError(t, os.Chmod(path, 0o644)) //nolint:gosec // the test widens the permission on purpose

	again, err := store.Open(t.Context(), path)
	noError(t, err)

	noError(t, again.Close())

	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("an open database was not closed to others again: %v %v", info, err)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	t.Parallel()

	opened, path := open(t)
	noError(t, opened.Close())

	raw, err := sql.Open("sqlite", path)
	noError(t, err)

	if _, err := raw.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}

	noError(t, raw.Close())

	if _, err := store.Open(t.Context(), path); !errors.Is(err, store.ErrNewerSchema) {
		t.Errorf("got %v", err)
	}

	noError(t, os.WriteFile(path, []byte("this is not a database, and it is long enough to be read as one by mistake"), 0o600))

	if _, err := store.Open(t.Context(), path); err == nil {
		t.Error("a file that is no database was accepted")
	}
}

const (
	goWindows = "windows"
	goLinux   = "linux"
	envHome   = "HOME"
)

func is[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestContractsAreKeptAndTheNewestWins(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()

	_, err := opened.Contract(ctx)
	is(t, "an empty database has no contract", errors.Is(err, store.ErrNoContract), true)

	contract := &record.Contract{
		SetAt: time.Unix(1_800_000_000, 0),
		Down:  record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000},
		Up:    record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000},
	}

	first, err := opened.SetContract(ctx, contract)
	noError(t, err)

	again, err := opened.SetContract(ctx, contract)
	noError(t, err)
	is(t, "the same speeds typed again are the same contract", again, first)

	contract.Down.Normal = 700_000

	second, err := opened.SetContract(ctx, contract)
	noError(t, err)

	current, err := opened.Contract(ctx)
	noError(t, err)
	is(t, "newest number", current.ID, second)
	is(t, "newest speed", current.Down.Normal, 700_000)

	all, err := opened.Contracts(ctx)
	noError(t, err)
	is(t, "contracts kept", len(all), 2)
	is(t, "older speed", all[first].Down.Normal, 800_000)
}

func TestSettingsAndSeedAreKept(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()

	settings, err := opened.Settings(ctx)
	noError(t, err)
	is(t, "default tests a day", settings.PerDay, store.DefaultPerDay)
	is(t, "default seconds", settings.Seconds, store.DefaultSeconds)

	settings.PerDay, settings.ServerKind = 7, record.ServerOwn
	noError(t, opened.SaveSettings(ctx, &settings))

	saved, err := opened.Settings(ctx)
	noError(t, err)
	is(t, "saved tests a day", saved.PerDay, 7)
	is(t, "saved server", saved.ServerKind, record.ServerOwn)

	seed, err := opened.Seed(ctx)
	noError(t, err)
	is(t, "seed length", len(seed), 16)

	again, err := opened.Seed(ctx)
	noError(t, err)
	is(t, "the seed stays", string(again), string(seed))
}

const planned = "2027-01-15"

func TestPlanSlotsAreTakenOnce(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()
	base := time.Unix(1_800_000_000, 0)
	moments := []time.Time{base, base.Add(time.Hour), base.Add(2 * time.Hour)}

	before, err := opened.DayPlanned(ctx, planned)
	noError(t, err)
	is(t, "planned before", before, false)

	for range 2 {
		noError(t, opened.PlanDay(ctx, planned, moments))
	}

	last, err := opened.LastPlannedDay(ctx)
	noError(t, err)
	is(t, "last planned day", last, planned)

	due, err := opened.PendingSlots(ctx, base.Add(90*time.Minute))
	noError(t, err)
	is(t, "slots due", len(due), 2)

	taken := 0

	for range 3 {
		changed, err := opened.MarkSlot(ctx, due[0], store.SlotTaken)
		noError(t, err)

		if changed {
			taken++
		}
	}

	is(t, "times a slot was taken", taken, 1)
}

func TestNextSlot(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()
	base := time.Unix(1_800_000_000, 0)
	noError(t, opened.PlanDay(ctx, planned, []time.Time{base, base.Add(2 * time.Hour)}))

	next, found, err := opened.NextSlot(ctx, base.Add(time.Minute))
	noError(t, err)
	is(t, "found", found, true)
	is(t, "next", next.Equal(base.Add(2*time.Hour)), true)

	_, found, err = opened.NextSlot(ctx, base.Add(5*time.Hour))
	noError(t, err)
	is(t, "found after the last", found, false)
	is(t, "no moment is made up when none is left", next.IsZero() || !found, true)

	moment, _, err := opened.NextSlot(ctx, base.Add(5*time.Hour))
	noError(t, err)
	is(t, "the moment is zero and not the year 1970", moment.IsZero(), true)
}

func fixtureRun() record.Run {
	return record.Run{
		ContractID: 1, At: time.Date(2027, time.January, 15, 21, 30, 0, 0, time.FixedZone("", 3600)), PlannedAt: time.Date(2027, time.January, 15, 21, 5, 0, 0, time.FixedZone("", 3600)), Day: planned,
		Origin: record.OriginPlan, State: record.StateRunning, ServerKind: record.ServerOwn, ServerHost: "example.test",
		Connections: 1, Seconds: 6, RTTMillis: 12.5, DataBytes: 700,
		Around: record.Surroundings{Link: record.LinkEthernet, LinkMbit: 1000, CPUBefore: 4.5, CPUDuring: record.Unknown, IdleRx: 5, IdleTx: 6, IdleAfterRx: 9, IdleAfterTx: 10, ForeignDown: 7, ForeignUp: 8, ForeignDownOpp: 11, ForeignUpOpp: 12, OwnDown: 13, OwnUp: 14, ServerPrivate: true},
	}
}

func TestRunsKeepEverything(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()
	run := fixtureRun()

	noError(t, opened.AddRun(ctx, &run))
	is(t, "number given", run.ID != 0, true)

	run.State, run.DownBps, run.UpBps, run.Detail = record.StateDone, 900_000_000, 90_000_000, "fine"
	noError(t, opened.UpdateRun(ctx, &run))

	runs, err := opened.Runs(ctx, "2027-01-01", "2027-01-31")
	noError(t, err)
	is(t, "runs found", len(runs), 1)

	got := runs[0]
	_, offset := got.At.Zone()
	is(t, "state", got.State, record.StateDone)
	is(t, "download", got.DownBps, 900_000_000)
	is(t, "unknown cpu stays unknown", got.Around.CPUDuring, float64(record.Unknown))
	is(t, "link", got.Around.Link, record.LinkEthernet)
	is(t, "zone", offset, 3600)
	is(t, "hour", got.At.Hour(), 21)
	is(t, "rtt", got.RTTMillis, 12.5)
	is(t, "planned moment", got.PlannedAt.Format("15:04"), "21:05")
	is(t, "traffic after the test", got.Around.IdleAfterRx+got.Around.IdleAfterTx, 19)
	is(t, "traffic of the other way in the download test", got.Around.ForeignDownOpp, 11)
	is(t, "traffic of the other way in the upload test", got.Around.ForeignUpOpp, 12)
	is(t, "own count of the download", got.Around.OwnDown, 13)
	is(t, "own count of the upload", got.Around.OwnUp, 14)
	is(t, "private server", got.Around.ServerPrivate, true)
}

func TestDataAndRunsAreCountedPerPeriod(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()
	run := fixtureRun()
	late := run
	late.At, late.Day, late.State, late.DataBytes = run.At.AddDate(0, 1, 0), "2027-02-15", record.StateNotMeasured, 300

	noError(t, opened.AddRun(ctx, &run))
	noError(t, opened.AddRun(ctx, &late))

	all, err := opened.Runs(ctx, "", "")
	noError(t, err)
	is(t, "all runs", len(all), 2)

	for prefix, want := range map[string]int64{"2027-01": 700, "2027-02": 300, "2026-01": 0} {
		used, usedErr := opened.DataUsed(ctx, prefix)
		noError(t, usedErr)
		is(t, "data used in "+prefix, used, want)
	}

	count, err := opened.CountDay(ctx, planned)
	noError(t, err)
	is(t, "runs on a day", count, 1)

	count, err = opened.CountDay(ctx, "2027-02-15")
	noError(t, err)
	is(t, "a run that was not measured is not a measurement", count, 0)
}

func TestRunsThatNeverFinishedFail(t *testing.T) {
	t.Parallel()

	opened, _ := open(t)
	ctx := t.Context()
	run := record.Run{At: time.Unix(1_800_000_000, 0), Day: "2027-01-15", State: record.StateRunning, Origin: record.OriginPlan}

	noError(t, opened.AddRun(ctx, &run))

	if changed, err := opened.FailStale(ctx, run.At.Add(-time.Minute)); err != nil || changed != 0 {
		t.Errorf("a run that is still going was closed: %d, %v", changed, err)
	}

	if changed, err := opened.FailStale(ctx, run.At.Add(time.Minute)); err != nil || changed != 1 {
		t.Fatalf("got %d, %v", changed, err)
	}

	runs, err := opened.Runs(ctx, "", "")
	if err != nil || runs[0].State != record.StateNotMeasured || runs[0].Reason != record.ReasonInterrupted {
		t.Errorf("got %+v, %v", runs, err)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		env  map[string]string
		goos string
		want string
		fail bool
	}{
		{"xdg", map[string]string{"XDG_DATA_HOME": "/x", envHome: "/h"}, goLinux, "/x/slowproof/slowproof.db", false},
		{goLinux, map[string]string{envHome: "/h"}, goLinux, "/h/.local/share/slowproof/slowproof.db", false},
		{"mac", map[string]string{envHome: "/h"}, "darwin", "/h/Library/Application Support/slowproof/slowproof.db", false},
		{goWindows, map[string]string{"LOCALAPPDATA": "/l"}, goWindows, "/l/slowproof/slowproof.db", false},
		{"nowhere", map[string]string{}, goLinux, "", true},
		{"windows nowhere", map[string]string{}, goWindows, "", true},
	} {
		got, err := store.DefaultPath(func(key string) string { return test.env[key] }, test.goos)
		if (err != nil) != test.fail || filepath.ToSlash(got) != test.want {
			t.Errorf("%s: got %q, %v", test.name, got, err)
		}
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

const firstVersion = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;
CREATE TABLE contract (id INTEGER PRIMARY KEY, set_at INTEGER NOT NULL, down_max INTEGER NOT NULL, down_normal INTEGER NOT NULL,
	down_min INTEGER NOT NULL, up_max INTEGER NOT NULL, up_normal INTEGER NOT NULL, up_min INTEGER NOT NULL) STRICT;
CREATE TABLE slot (day TEXT NOT NULL, idx INTEGER NOT NULL, at INTEGER NOT NULL, state TEXT NOT NULL, PRIMARY KEY (day, idx)) STRICT;
CREATE TABLE run (
	id INTEGER PRIMARY KEY, contract_id INTEGER NOT NULL, at INTEGER NOT NULL, planned_at INTEGER NOT NULL, utc_offset INTEGER NOT NULL,
	day TEXT NOT NULL, origin TEXT NOT NULL, state TEXT NOT NULL, reason TEXT NOT NULL, detail TEXT NOT NULL,
	server_kind TEXT NOT NULL, server_host TEXT NOT NULL, connections INTEGER NOT NULL, seconds INTEGER NOT NULL,
	down_bps INTEGER NOT NULL, up_bps INTEGER NOT NULL, down_bytes INTEGER NOT NULL, up_bytes INTEGER NOT NULL,
	data_bytes INTEGER NOT NULL, rtt_ms REAL NOT NULL,
	link TEXT NOT NULL, link_mbit INTEGER NOT NULL, cpu_before REAL NOT NULL, cpu_during REAL NOT NULL,
	idle_rx INTEGER NOT NULL, idle_tx INTEGER NOT NULL, idle_after_rx INTEGER NOT NULL, idle_after_tx INTEGER NOT NULL,
	foreign_down INTEGER NOT NULL, foreign_up INTEGER NOT NULL
) STRICT;
INSERT INTO run VALUES (1, 1, 1800000000, 0, 0, '2027-01-15', 'plan', 'done', '', '', 'own', 'x', 1, 10, 1, 1, 1, 1, 1, 1.0, 'ethernet', 1000, 1, 1, 1, 1, 1, 1, 1, 1);
PRAGMA user_version = 1;
`

func TestADatabaseOfTheFirstVersionGetsTheCountsOfTheSystem(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "slowproof.db")

	old, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	noError(t, err)
	_, err = old.ExecContext(t.Context(), firstVersion)
	noError(t, err)
	noError(t, old.Close())

	opened, err := store.Open(t.Context(), path)
	noError(t, err)

	t.Cleanup(func() { noError(t, opened.Close()) })

	runs, err := opened.Runs(t.Context(), "", "")
	noError(t, err)

	if len(runs) != 1 || runs[0].Around.OwnDown != record.Unknown || runs[0].Around.ServerPrivate {
		t.Errorf("got %+v", runs)
	}
}
