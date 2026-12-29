//go:build lab

package lab_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/around"
	"github.com/umpty/slowproof/internal/cli"
	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/store"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

// machine is the real computer with the surroundings of a scenario laid over it where a container cannot make them.
// The processor is always laid over: a container reads /proc/stat of the machine that holds it, which is busy with
// other work, so the load that the program reads there says nothing about the container.
type machine struct {
	around.Reader
	scenario string
	ticks    *atomic.Uint64
}

func (m machine) Link(ctx context.Context, iface string) around.Link {
	if m.scenario == "wifi" {
		return around.Link{Kind: record.LinkWiFi}
	}

	return m.Reader.Link(ctx, iface)
}

func (m machine) Snapshot(ctx context.Context, iface string) around.Snapshot {
	snapshot := m.Reader.Snapshot(ctx, iface)
	steps := m.ticks.Add(1)
	snapshot.CPU = around.Ticks{Busy: steps * 5, Total: steps * 100, OK: true}

	return snapshot
}

func (m machine) Quiet(ctx context.Context, iface string, window time.Duration) (around.Delta, error) {
	delta, err := m.Reader.Quiet(ctx, iface, window)

	delta.CPU = 5
	if m.scenario == "cpu" {
		delta.CPU = 90
	}

	return delta, err
}

func environment(now time.Time, scenario string) (*cli.Environment, *strings.Builder) {
	var out strings.Builder

	env := cli.Real("lab")
	env.Clock = &clock{now: now}
	env.Machine = machine{Reader: env.Machine, scenario: scenario, ticks: &atomic.Uint64{}}
	env.Stdout, env.Stderr = &out, &out
	env.Getenv = func(key string) string {
		if key == "SLOWPROOF_DB" {
			return os.Getenv("LAB_DB")
		}

		return os.Getenv(key)
	}

	return env, &out
}

func run(t *testing.T, now time.Time, scenario string, arguments ...string) string {
	t.Helper()

	env, out := environment(now, scenario)
	if code := cli.Main(t.Context(), arguments, env); code != 0 {
		t.Fatalf("slowproof %v: exit %d: %s", arguments, code, out)
	}

	return out.String()
}

func TestLab(t *testing.T) {
	now, err := time.Parse(time.RFC3339, os.Getenv("LAB_NOW"))

	switch os.Getenv("LAB_CMD") {
	case "":
		t.Skip("run by lab/run.sh")
	case "setup":
		run(t, now, "", "contract", "--down", "100/80/60", "--up", "20/16/10")
		run(t, now, "", "server", "--url", os.Getenv("LAB_SERVER"), "--token-file", os.Getenv("LAB_TOKEN"))
		run(t, now, "", "limits", "--per-day", "3", "--seconds", "2", "--month", "50GB")
	case "next":
		next(t, now)
	case "step":
		if err != nil {
			t.Fatal(err)
		}

		step(t, now, os.Getenv("LAB_SCENARIO"))
	case "report":
		run(t, now, "", "report", "-o", filepath.Join(filepath.Dir(os.Getenv("LAB_DB")), "report.html"), "--csv", filepath.Join(filepath.Dir(os.Getenv("LAB_DB")), "all.csv"), "--overwrite")
	case "verify":
		verify(t)
	case "route":
		route(t)
	case "margin":
		margin(t)
	case "slow":
		slow(t, now, os.Getenv("LAB_KIND"))
	default:
		t.Fatalf("unknown LAB_CMD %q", os.Getenv("LAB_CMD"))
	}
}

// next makes sure the day is planned and prints the next planned moment, or none.
func next(t *testing.T, now time.Time) {
	t.Helper()

	run(t, now, "", "run", "--quiet")

	opened, err := store.Open(t.Context(), os.Getenv("LAB_DB"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	}()

	moment, found, err := opened.NextSlot(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}

	if !found || moment.UTC().Format(time.DateOnly) != now.UTC().Format(time.DateOnly) {
		fmt.Println("none")

		return
	}

	fmt.Println(moment.UTC().Format(time.RFC3339))
}

func step(t *testing.T, now time.Time, scenario string) {
	t.Helper()

	truth, err := os.OpenFile(filepath.Join(filepath.Dir(os.Getenv("LAB_DB")), "truth.csv"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := truth.Close(); err != nil {
			t.Error(err)
		}
	}()

	fmt.Fprintf(truth, "%s,%s,%s,%s\n", os.Getenv("LAB_SLOT"), scenario, os.Getenv("LAB_DOWN"), os.Getenv("LAB_UP"))

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	if scenario == "traffic" {
		go func() {
			token, _ := os.ReadFile(os.Getenv("LAB_TOKEN"))                                       //nolint:errcheck // a missing token shows as a refused test
			target, _ := ndt7.WithPath(os.Getenv("LAB_SERVER"), strings.TrimSpace(string(token))) //nolint:errcheck // the same address is used by the program
			//nolint:errcheck // the point is the traffic, not the result
			ndt7.NewMeter().Download(ctx, target.Download, ndt7.Options{Seconds: 8, MaxBytes: 1 << 40, Connections: 1})
		}()
	}

	fmt.Println(strings.TrimSpace(run(t, now, scenario, "run")))
}

func verify(t *testing.T) {
	t.Helper()

	dir := filepath.Dir(os.Getenv("LAB_DB"))
	truth := readCSV(t, filepath.Join(dir, "truth.csv"), false)
	rows := readCSV(t, filepath.Join(dir, "all.csv"), true)

	byTime := map[string][]string{}
	for _, line := range truth {
		byTime[line[0]] = line
	}

	column := map[string]int{}
	for index, name := range rows[0] {
		column[name] = index
	}

	counts := map[string]int{}

	for _, row := range rows[1:] {
		counts[row[column["group"]]]++

		line, known := byTime[row[column["planned_time"]]]
		if !known {
			if row[column["state"]] != "not_measured" || row[column["cause"]] != "missed" {
				t.Errorf("a run nobody asked for: %v", row)
			}

			continue
		}

		check(t, row, column, line)
	}

	fmt.Printf("groups: %v\n", counts)

	if counts["counted"] < 15 || counts["set_aside"] < 4 || counts["other_traffic"] < 2 || counts["failed"] < 2 || counts["not_measured"] < 3 {
		t.Errorf("the lab did not produce what it was built to: %v", counts)
	}
}

func readCSV(t *testing.T, path string, header bool) [][]string {
	t.Helper()

	file, err := os.Open(path) //nolint:gosec // the lab names its own files
	if err != nil {
		t.Fatal(err)
	}

	defer file.Close() //nolint:errcheck // read only

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1

	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	_ = header

	return rows
}

func check(t *testing.T, row []string, column map[string]int, line []string) {
	t.Helper()

	group, reasons, cause := row[column["group"]], row[column["set_aside_reasons"]], row[column["cause"]]
	scenario := line[1]

	var wantGroup, wantReason string

	switch scenario {
	case "normal", "evening":
		wantGroup = "counted"
	case "wifi":
		wantGroup, wantReason = "set_aside", "wifi"
	case "cpu":
		wantGroup, wantReason = "set_aside", "cpu_busy"
	case "traffic":
		wantGroup, wantReason = "other_traffic", "traffic"
	case "down":
		wantGroup = "failed"
	case "killed":
		wantGroup = "not_measured"
	}

	if group != wantGroup || (wantReason != "" && !strings.Contains(reasons, wantReason)) {
		t.Errorf("%s: scenario %s gave group %s reasons %q cause %q, want %s %s", row[column["time"]], scenario, group, reasons, cause, wantGroup, wantReason)
	}

	for kind, want := range map[string]string{"down": "timeout", "killed": "interrupted"} {
		if scenario == kind && cause != want {
			t.Errorf("%s: scenario %s gave the cause %q, want %q", row[column["time"]], kind, cause, want)
		}
	}

	if group != "counted" && group != "set_aside" || row[column["state"]] != "done" {
		return
	}

	shapedDown, _ := strconv.ParseFloat(line[2], 64)
	shapedUp, _ := strconv.ParseFloat(line[3], 64)
	down, _ := strconv.ParseFloat(row[column["download_mbit"]], 64)
	up, _ := strconv.ParseFloat(row[column["upload_mbit"]], 64)

	if scenario == "traffic" {
		return
	}

	if down < shapedDown*0.5 || down > shapedDown*1.05 || up < shapedUp*0.5 || up > shapedUp*1.05 {
		t.Errorf("%s: measured %.1f down %.1f up on a link shaped to %.0f and %.0f", row[column["time"]], down, up, shapedDown, shapedUp)
	}
}

// route prints the interface that carries the connection to the test server and what kind of link it is.
func route(t *testing.T) {
	t.Helper()

	target, err := ndt7.WithPath(os.Getenv("LAB_SERVER"), "")
	if err != nil {
		t.Fatal(err)
	}

	path := around.Route(t.Context(), target.HostPort())
	reader := around.New()
	fmt.Printf("%s %s %v\n", path.Iface, reader.Link(t.Context(), path.Iface).Kind, path.Loopback)
}

// margin tests with the link as it is and prints how many bytes the interface counted for each byte of payload.
func margin(t *testing.T) {
	t.Helper()

	token, _ := os.ReadFile(os.Getenv("LAB_TOKEN")) //nolint:errcheck // a missing token shows as a refused test

	target, err := ndt7.WithPath(os.Getenv("LAB_SERVER"), strings.TrimSpace(string(token)))
	if err != nil {
		t.Fatal(err)
	}

	reader := around.New()
	name := around.Route(t.Context(), target.HostPort()).Iface
	options := ndt7.Options{Seconds: 4, MaxBytes: 1 << 40, Connections: 1}
	meter := ndt7.NewMeter()

	first := reader.Snapshot(t.Context(), name)
	down, downErr := meter.Download(t.Context(), target.Download, options)
	second := reader.Snapshot(t.Context(), name)
	up, upErr := meter.Upload(t.Context(), target.Upload, options)
	third := reader.Snapshot(t.Context(), name)

	if downErr != nil || upErr != nil {
		t.Fatalf("%v %v", downErr, upErr)
	}

	downDelta, upDelta := around.Between(first, second), around.Between(second, third)
	fmt.Printf("down %.3f up %.3f own down %.3f up %.3f\n",
		float64(downDelta.RxBytes+downDelta.TxBytes)/float64(down.Moved), float64(upDelta.RxBytes+upDelta.TxBytes)/float64(up.Moved),
		float64(downDelta.RxBytes+downDelta.TxBytes)/float64(down.Wire()), float64(upDelta.RxBytes+upDelta.TxBytes)/float64(up.Wire()))
}

// slow makes one planned run on a line with little upload, with other upload during the download test, and prints
// what the program made of it.
func slow(t *testing.T, now time.Time, kind string) {
	t.Helper()

	run(t, now, "", "contract", "--down", "16/14/8", "--up", "1.2/1/0.5")
	run(t, now, "", "server", "--url", os.Getenv("LAB_SERVER"), "--token-file", os.Getenv("LAB_TOKEN"))
	run(t, now, "", "limits", "--per-day", "3", "--seconds", "3", "--month", "50GB")
	next(t, now)

	opened, err := store.Open(t.Context(), os.Getenv("LAB_DB"))
	if err != nil {
		t.Fatal(err)
	}

	moment, found, err := opened.NextSlot(t.Context(), now)
	if closeErr := opened.Close(); err != nil || closeErr != nil || !found {
		t.Fatalf("no planned moment: %v %v", err, closeErr)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	if kind != "quiet" {
		go func() {
			token, _ := os.ReadFile(os.Getenv("LAB_TOKEN"))                                       //nolint:errcheck // a missing token shows as a refused test
			target, _ := ndt7.WithPath(os.Getenv("LAB_SERVER"), strings.TrimSpace(string(token))) //nolint:errcheck // the same address is used by the program
			time.Sleep(2500 * time.Millisecond)

			for ctx.Err() == nil {
				seconds := 6
				if kind == "bursts" {
					seconds = 1
				}

				//nolint:errcheck // the point is the traffic, not the result
				ndt7.NewMeter().Upload(ctx, target.Upload, ndt7.Options{Seconds: seconds, MaxBytes: 1 << 40, Connections: 1})

				if kind == "bursts" {
					time.Sleep(time.Second)
				}
			}
		}()
	}

	fmt.Println(strings.TrimSpace(run(t, moment.Add(2*time.Minute), "", "run")))
	stop()

	dir := filepath.Dir(os.Getenv("LAB_DB"))
	run(t, moment.Add(10*time.Minute), "", "report", "-o", filepath.Join(dir, "slow.html"), "--csv", filepath.Join(dir, "slow.csv"), "--overwrite")

	rows := readCSV(t, filepath.Join(dir, "slow.csv"), true)
	column := map[string]int{}

	for index, name := range rows[0] {
		column[name] = index
	}

	for _, row := range rows[1:] {
		fmt.Printf("%s: group %s %s down %s up %s beyond %s %s own %s %s\n", kind, row[column["group"]], row[column["set_aside_reasons"]],
			row[column["download_mbit"]], row[column["upload_mbit"]], row[column["foreign_down_mbit"]], row[column["foreign_up_mbit"]],
			row[column["own_down_bytes"]], row[column["own_up_bytes"]])
	}
}
