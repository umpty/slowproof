package report_test

import (
	"strings"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/report"
)

func TestDutchAndGermanWriteNumbersAndDatesTheirOwnWay(t *testing.T) {
	t.Parallel()

	runs := results(840_300_000, 10)
	options := report.Options{Generated: time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)}

	options.Lang = "nl"
	dutch := renderWith(t, runs, contract(), judge.Outside{}, &options)
	contains(t, "Dutch", dutch, "mediaan 840,3 Mbit/s")
	contains(t, "Dutch", dutch, "Periode 01-01-2027 tot 10-01-2027")
	contains(t, "Dutch", dutch, "Gemaakt met slowproof")
	contains(t, "Dutch", dutch, "Eén verbinding")

	options.Lang = "de"
	german := renderWith(t, runs, contract(), judge.Outside{}, &options)
	contains(t, "German", german, "Median 840,3 Mbit/s")
	contains(t, "German", german, "Zeitraum 01.01.2027 bis 10.01.2027")
	contains(t, "German", german, "Niedrigster Wert 840,3")
	contains(t, "German", german, "nur das Messprogramm der Bundesnetzagentur")

	for name, page := range map[string]string{"Dutch": dutch, "German": german} {
		if strings.Contains(page, "840.3") || strings.Contains(page, "2027-01") {
			t.Errorf("%s writes a number or a date the English way", name)
		}

		if strings.ContainsRune(page, '\u2014') {
			t.Errorf("%s holds an em dash", name)
		}
	}
}
