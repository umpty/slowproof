package report_test

import (
	"bytes"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/invent"
	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/report"
)

func contract() *record.Contract {
	return &record.Contract{
		ID: 1, Down: record.Speeds{Max: 1_000_000, Normal: 800_000, Min: 600_000},
		Up: record.Speeds{Max: 100_000, Normal: 80_000, Min: 50_000}, SharePercent: 94,
	}
}

func months() []record.Run {
	return invent.Months(contract(), time.Date(2027, time.January, 1, 0, 0, 0, 0, time.FixedZone("", 3600)), 90, 7)
}

func render(t *testing.T, runs []record.Run, options *report.Options) string {
	t.Helper()

	summary := judge.Summarize(runs, contract())

	var out bytes.Buffer
	noError(t, report.HTML(&out, &summary, runs, options))

	return out.String()
}

func TestReportStatesLimitsFirstAndNumbersThatAddUp(t *testing.T) {
	t.Parallel()

	runs := months()
	page := render(t, runs, &report.Options{Lang: "en", Version: "v0", Generated: time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)})

	if strings.Index(page, "not a certified measurement") > strings.Index(page, "Measured ") {
		t.Error("the notice does not come before the numbers")
	}

	summary := judge.Summarize(runs, contract())
	if summary.Tally.Sum() != len(runs) {
		t.Fatalf("groups add up to %d of %d", summary.Tally.Sum(), len(runs))
	}

	for _, want := range []string{
		"Download", "Upload", "<svg", "Why runs were set aside", "Wi-Fi", "Rules, fixed before measuring",
		"ndt7, 1 connection", "1,000,000 bit", "All runs", "What is in this file", "Not in it: public address",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the report lacks %q", want)
		}
	}

	if !strings.Contains(page, "<td class=\"num\">"+strconv.Itoa(len(runs))+"</td>") {
		t.Errorf("the total of %d runs is not in the table", len(runs))
	}

	if strings.Contains(page, "test.example.org") {
		t.Error("the server host is in a report that was not asked to name it")
	}
}

func TestServerHostOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	runs := months()
	runs[0].ServerHost = "<script>alert(1)</script>.example.org"

	for index := range runs {
		runs[index].ServerHost = runs[0].ServerHost
	}

	asked := render(t, runs, &report.Options{Lang: "en", IncludeServer: true})
	if strings.Contains(asked, "<script>") || !strings.Contains(asked, "&lt;script&gt;") {
		t.Error("a host name was not escaped")
	}

	if strings.Contains(asked, "Not in it either") {
		t.Error("the report says the host is left out while it names it")
	}

	plain := render(t, runs, &report.Options{Lang: "en"})
	if strings.Contains(plain, "alert") || !strings.Contains(plain, "Not in it either: the host name") {
		t.Error("the host name leaked or the report does not say it is left out")
	}
}

func TestEveryLanguageHasEveryText(t *testing.T) {
	t.Parallel()

	for _, lang := range report.Languages() {
		if empty := report.EmptyTexts(lang); len(empty) > 0 {
			t.Errorf("%s lacks %v", lang, empty)
		}

		page := render(t, months(), &report.Options{Lang: lang})
		if !strings.Contains(page, `<html lang="`+lang+`">`) {
			t.Errorf("%s: wrong language attribute", lang)
		}

		if strings.Contains(page, "%!") || strings.Contains(page, "%d") || strings.Contains(page, "%s") {
			t.Errorf("%s: a text was not filled in", lang)
		}
	}

	if !strings.Contains(render(t, months(), &report.Options{Lang: "nl"}), "geen gecertificeerde meting") {
		t.Error("Dutch notice missing")
	}

	if !strings.Contains(render(t, months(), &report.Options{Lang: "de"}), "keine zertifizierte Messung") {
		t.Error("German notice missing")
	}

	if !strings.Contains(render(t, months(), &report.Options{Lang: "xx"}), "not a certified measurement") {
		t.Error("an unknown language is not English")
	}
}

func TestNothingCountedSaysNothingAboutTheConnection(t *testing.T) {
	t.Parallel()

	runs := months()
	for index := range runs {
		runs[index].Around.Link = record.LinkWiFi
	}

	page := render(t, runs, &report.Options{Lang: "en"})
	if !strings.Contains(page, "No measurement counted in this period") {
		t.Error("the report does not say that nothing counted")
	}

	if strings.Contains(page, "At least 800") {
		t.Error("the report makes a claim from results that were all set aside")
	}

	empty := render(t, nil, &report.Options{Lang: "en"})
	if !strings.Contains(empty, "Measured 0 times") {
		t.Error("an empty period gives no report")
	}
}

func TestCSVHoldsEveryRunAndNoFormula(t *testing.T) {
	t.Parallel()

	runs := months()
	runs[3].ServerHost = "=cmd|' /C calc'!A0"
	contracts := map[int64]*record.Contract{1: contract()}

	var out bytes.Buffer
	noError(t, report.CSV(&out, runs, contracts, &report.Options{IncludeServer: true}))

	rows, err := csv.NewReader(&out).ReadAll()
	noError(t, err)

	if len(rows) != len(runs)+1 {
		t.Fatalf("%d lines for %d runs", len(rows), len(runs))
	}

	header := rows[0]
	if !slices.Equal(header, report.CSVHeader()) {
		t.Error("the header is not the documented one")
	}

	group, host := slices.Index(header, "group"), slices.Index(header, report.ColumnServerHost)
	counts := map[string]int{}

	for _, row := range rows[1:] {
		counts[row[group]]++

		if strings.HasPrefix(row[host], "=") {
			t.Errorf("a cell that starts a formula: %q", row[host])
		}
	}

	sum := 0
	for _, count := range counts {
		sum += count
	}

	if sum != len(runs) {
		t.Errorf("groups of the table add up to %d of %d", sum, len(runs))
	}

	var without bytes.Buffer
	noError(t, report.CSV(&without, runs, contracts, &report.Options{}))

	if strings.Contains(without.String(), "example.org") {
		t.Error("the host is in a table that was not asked to name it")
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
