package report_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
	"github.com/umpty/slowproof/internal/report"
)

func counted(runs []record.Run) []record.Run {
	for index := range runs {
		runs[index].Around.OwnDown, runs[index].Around.OwnUp = 900_000_000, 90_000_000
	}

	return runs
}

func TestHowMuchOtherTrafficCanStayUnseenIsStatedBesideTheCountedResults(t *testing.T) {
	t.Parallel()

	without := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "download", without, "During a download test, other traffic of this computer can stay unseen, on average over the test, up to about 400 Mbit/s received (50 % of the normal download speed) and up to about 80 Mbit/s sent (100 % of the normal upload speed)")
	contains(t, "upload", without, "During an upload test, other traffic of this computer can stay unseen, on average over the test, up to about 40 Mbit/s sent (50 % of the normal upload speed) and up to about 800 Mbit/s received (100 % of the normal download speed)")
	contains(t, "rule", without, "plus 40 % (headers")

	with := renderWith(t, counted(results(800_000_000, 6)), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "download", with, "up to about 120 Mbit/s received (15 % of the normal download speed) and up to about 8 Mbit/s sent (10 % of the normal upload speed)")
	contains(t, "upload", with, "up to about 12 Mbit/s sent (15 % of the normal upload speed) and up to about 80 Mbit/s received (10 % of the normal download speed)")
	contains(t, "rule", with, "what the system counted for the connections of the test itself")
	contains(t, "rule", with, "in each direction apart")
	contains(t, "rule", with, "plus 5 %, plus 10 % of the normal speed of that direction")

	mixed := counted(results(800_000_000, 6))
	mixed[0].Around.OwnDown = record.Unknown
	contains(t, "one run without the count", renderWith(t, mixed, contract(), judge.Outside{}, &report.Options{Lang: "en"}), "(50 % of the normal download speed)")
}

func TestTheSameIsSaidInEveryLanguage(t *testing.T) {
	t.Parallel()

	for lang, want := range map[string]string{
		"nl": "gemiddeld over de test, tot ongeveer 120 Mbit/s ontvangen (15 % van de normale downloadsnelheid) en tot ongeveer 8 Mbit/s verstuurd (10 % van de normale uploadsnelheid)",
		"de": "im Durchschnitt über den Test, bis etwa 120 Mbit/s empfangen (15 % der normalen Download-Geschwindigkeit) und bis etwa 8 Mbit/s gesendet (10 % der normalen Upload-Geschwindigkeit) unbemerkt bleiben",
	} {
		contains(t, lang, renderWith(t, counted(results(800_000_000, 6)), contract(), judge.Outside{}, &report.Options{Lang: lang}), want)
	}
}

func TestNothingCountedLeavesOutWhatWasNeverRead(t *testing.T) {
	t.Parallel()

	runs := months()
	for index := range runs {
		runs[index].Around.Link = record.LinkWiFi
	}

	for _, lang := range report.Languages() {
		page := render(t, runs, &report.Options{Lang: lang})

		for _, absent := range []string{"both were read", "Median response time", "Test servers used by the counted", "stay unseen", "beide zijn gemeten", "Beide wurden", "Beide zijn gemeten", "Beides wurde"} {
			if strings.Contains(page, absent) {
				t.Errorf("%s: %q is there while nothing counted", lang, absent)
			}
		}
	}
}

func TestTheDataUsedHasTheDecimalsOfTheLanguage(t *testing.T) {
	t.Parallel()

	runs := results(800_000_000, 6)
	for index := range runs {
		runs[index].DataBytes = 0
	}

	runs[0].DataBytes = 207_200_000_000

	for lang, want := range map[string]string{"en": "207.2 GB", "nl": "207,2 GB", "de": "207,2 GB"} {
		contains(t, lang, renderWith(t, runs, contract(), judge.Outside{}, &report.Options{Lang: lang}), want)
	}
}

func TestGermanNamesNoLineOfTheProviderWhereItMeansThePort(t *testing.T) {
	t.Parallel()

	for name, text := range report.Texts("de") {
		for _, wrong := range []string{"Anschluss", "Anschlusses", "obwohl"} {
			if strings.Contains(text, wrong) {
				t.Errorf("%s says %q: %s", name, wrong, text)
			}
		}
	}

	for name, text := range report.Texts("nl") {
		if strings.Contains(text, "zonder ander verkeer op deze computer") {
			t.Errorf("%s forgets that traffic can only be seen: %s", name, text)
		}
	}
}

var (
	verbs     = regexp.MustCompile(`%0?\d*(?:\[\d+\])?[sdv]`)
	number    = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
	thousands = regexp.MustCompile(`\d{1,3}(?:[.,]\d{3})+`)
	tags      = regexp.MustCompile(`<[^>]*>`)
	styles    = regexp.MustCompile(`(?s)<style.*?</style>`)
	isoDate   = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2})`)
	nlDate    = regexp.MustCompile(`(\d{2})-(\d{2})-(\d{4})`)
	deDate    = regexp.MustCompile(`(\d{2})\.(\d{2})\.(\d{4})`)
)

func numbersIn(text string) []string {
	text = isoDate.ReplaceAllString(text, "D$1$2$3")
	text = nlDate.ReplaceAllString(text, "D$3$2$1")
	text = deDate.ReplaceAllString(text, "D$3$2$1")
	text = thousands.ReplaceAllStringFunc(text, func(found string) string { return strings.NewReplacer(".", "", ",", "").Replace(found) })

	found := number.FindAllString(text, -1)
	for index := range found {
		found[index] = strings.Replace(found[index], ",", ".", 1)
	}

	slices.Sort(found)

	return found
}

func TestEveryTextExistsInEveryLanguageWithTheSameNumbersAndSlots(t *testing.T) {
	t.Parallel()

	english := report.Texts("en")

	for _, lang := range []string{"nl", "de"} {
		other := report.Texts(lang)

		if len(other) != len(english) {
			t.Errorf("%s has %d texts, English %d", lang, len(other), len(english))
		}

		for name, text := range english {
			if name == "Regional" || name == "Lang" || name == "Decimal" || name == "Dates" {
				continue
			}

			if problem := differ(text, other[name]); problem != "" {
				t.Errorf("%s %s: %s", lang, name, problem)
			}
		}
	}
}

func differ(english, translated string) string {
	switch {
	case translated == "":
		return "missing"
	case !sameSlots(verbs.FindAllString(translated, -1), verbs.FindAllString(english, -1)):
		return "other slots"
	case !slices.Equal(numbersIn(verbs.ReplaceAllString(translated, "")), numbersIn(verbs.ReplaceAllString(english, ""))):
		return "other numbers"
	default:
		return ""
	}
}

func sameSlots(first, second []string) bool {
	clean := func(list []string) []string {
		found := make([]string, 0, len(list))
		for _, slot := range list {
			found = append(found, string(slot[len(slot)-1]))
		}

		slices.Sort(found)

		return found
	}

	return slices.Equal(clean(first), clean(second))
}

func pageNumbers(t *testing.T, lang string, runs []record.Run, outside judge.Outside) []string {
	t.Helper()

	page := renderWith(t, runs, contract(), outside, &report.Options{Lang: lang, Version: "v0", Generated: time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC), IncludeServer: true})
	page = styles.ReplaceAllString(page, "")
	page = tags.ReplaceAllString(page, " ")

	if regional := report.Texts(lang)["Regional"]; regional != "" {
		page = strings.Replace(page, regional, "", 1)
	}

	return numbersIn(page)
}

func TestTheReportHasTheSameNumbersInEveryLanguage(t *testing.T) {
	t.Parallel()

	outside := judge.Outside{Runs: 12, FirstDay: "2026-12-01", LastDay: "2026-12-20", Counted: 9, ReachedDown: 7, ReachedUp: 8}

	for name, runs := range map[string][]record.Run{
		"invented months": months(),
		"counted":         counted(results(800_000_000, 6)),
		"counted, mixed":  results(700_000_000, 6),
	} {
		english := pageNumbers(t, "en", runs, outside)

		for _, lang := range []string{"nl", "de"} {
			if got := pageNumbers(t, lang, runs, outside); !slices.Equal(got, english) {
				t.Errorf("%s, %s: the numbers differ\n%v\n%v", name, lang, got, english)
			}
		}
	}
}

func TestEveryLanguageNamesTheDevicesAtHomeThatCannotBeSeen(t *testing.T) {
	t.Parallel()

	for lang, want := range map[string]string{
		"en": "Other devices in the home cannot be seen by this program",
		"nl": "Andere apparaten in huis kan dit programma niet zien",
		"de": "Andere Geräte im Haus kann dieses Programm nicht sehen",
	} {
		contains(t, lang, renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: lang}), want)
	}
}

func TestTheRulesGiveTheirNumbersInTheRightPlace(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	contains(t, "before and after", page, "moved at most 5 % of the normal speed, or 0.1 Mbit/s when that is more")
	contains(t, "processor", page, "under 50 % before the test and under 70 % during it")
	contains(t, "during", page, "payload of the test plus 40 % (headers")
	contains(t, "during", page, "plus 10 % of the normal speed, or 0.1 Mbit/s when that is more")
}

func TestTheNamesOfThePromisedSpeedsAreDrawnOverTheResults(t *testing.T) {
	t.Parallel()

	page := renderWith(t, results(800_000_000, 6), contract(), judge.Outside{}, &report.Options{Lang: "en"})
	_, chart, _ := strings.Cut(page, `<svg class="chart"`)
	chart, _, _ = strings.Cut(chart, "</svg>")

	name := strings.Index(chart, `class="tick end name"`)
	lastDot := strings.LastIndex(chart, `<circle class="dot`)

	if name < 0 || name < lastDot {
		t.Errorf("the name is at %d, the last result at %d", name, lastDot)
	}

	contains(t, "the style", page, "paint-order: stroke")
}
