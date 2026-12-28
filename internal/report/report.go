// Package report writes what was measured as one page that prints well, and as a table with every measurement.
package report

import (
	"fmt"
	"html/template"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

// Options say what the report holds beyond the numbers.
type Options struct {
	Lang string
	// IncludeServer names the host of the test server. It is left out unless the user asks.
	IncludeServer bool
	Version       string
	Generated     time.Time
}

const (
	percent      = 100
	bitsPerMbit  = 1_000_000
	rounding     = 0.5
	nameColumn   = 10
	reportOffset = 0
)

type way int

const (
	down way = iota
	up
)

type row struct {
	Name  string
	Cells []string
}

type direction struct {
	Name    string
	Lines   []string
	Table   []row
	Chart   template.HTML
	Hours   template.HTML
	Aside   string
	NoneYet string
}

type view struct {
	Words      *Words
	Lang       string
	Headline   []string
	Period     string
	Directions []direction
	Groups     []row
	Reasons    []row
	Causes     []row
	Rules      []string
	Method     []string
	Contents   []string
	Footer     string
	Failed     string
}

// HTML writes the report.
func HTML(out io.Writer, summary *judge.Summary, runs []record.Run, options *Options) error {
	if err := page().Execute(out, build(summary, runs, options)); err != nil {
		return fmt.Errorf("writing the report: %w", err)
	}

	return nil
}

func build(summary *judge.Summary, runs []record.Run, options *Options) *view {
	text := words(options.Lang)
	tally := &summary.Tally

	made := &view{Words: text, Lang: text.Lang}
	made.Period = fmt.Sprintf(text.Period, summary.FirstDay, summary.LastDay)
	made.Headline = append(made.Headline, fmt.Sprintf(text.Headline, summary.Attempts, summary.Days,
		tally.Group[judge.GroupFailed], tally.Group[judge.GroupSetAside], tally.Group[judge.GroupNotMeasured]))

	if manual := tally.Group[judge.GroupManual]; manual > 0 {
		made.Headline = append(made.Headline, fmt.Sprintf(text.Manual, manual))
	}

	if tally.Group[judge.GroupFailed] > 0 {
		made.Failed = fmt.Sprintf(text.Failedquiet, tally.Quiet, tally.Disturbed)
	}

	made.Directions = []direction{
		describe(text, text.Download, down, summary, runs),
		describe(text, text.Upload, up, summary, runs),
	}

	made.Groups = groupRows(text, tally)
	made.Reasons = reasonRows(text, tally)
	made.Causes = causeRows(text, tally)
	made.Rules = ruleLines(text)
	made.Method = methodLines(text, summary, runs, options)
	made.Contents = describeContents(text, options)
	made.Footer = fmt.Sprintf(text.Generated, options.Version, options.Generated.Format(time.DateOnly))

	return made
}

func mbit(bps int64) string {
	value := judge.Mbit(bps)
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}

	return strconv.FormatFloat(value, 'f', 1, 64)
}

func describe(text *Words, name string, which way, summary *judge.Summary, runs []record.Run) direction {
	contract := summary.Contract
	counted, aside, promised := &summary.CountedDown, &summary.AsideDown, contract.Down

	if which == up {
		counted, aside, promised = &summary.CountedUp, &summary.AsideUp, contract.Up
	}

	share := contract.SharePercent
	made := direction{Name: name}

	made.Table = []row{
		{text.Promised, []string{record.FormatMbit(promised.Max), record.FormatMbit(promised.Normal), record.FormatMbit(promised.Min)}},
		{text.Asseen, []string{mbit(judge.PayloadBps(promised.Max, share)), mbit(judge.PayloadBps(promised.Normal, share)), mbit(judge.PayloadBps(promised.Min, share))}},
		{text.Reached, []string{share3(counted.AtLeastMax, counted.N), share3(counted.AtLeastNormal, counted.N), share3(counted.AtLeastMin, counted.N)}},
	}

	made.Lines, made.NoneYet = countedLines(text, counted, &promised)

	if aside.N > 0 {
		made.Aside = fmt.Sprintf(text.Setasidespeed, mbit(aside.Lowest), mbit(aside.Median), mbit(aside.Highest), aside.N)
	}

	made.Chart = speedChart(text, runs, contract, which)
	made.Hours = hourChart(text, counted, &promised, share)

	return made
}

func countedLines(text *Words, counted *judge.Series, promised *record.Speeds) (lines []string, none string) {
	if counted.N == 0 {
		return nil, text.Nocounted
	}

	low, high := judge.Wilson(counted.AtLeastNormal, counted.N)
	lines = []string{
		fmt.Sprintf(text.Atleast, record.FormatMbit(promised.Normal), counted.AtLeastNormal, counted.N,
			roundPercent(float64(counted.AtLeastNormal)/float64(counted.N)), roundPercent(low), roundPercent(high),
			mbit(counted.Lowest), mbit(counted.Median)),
		fmt.Sprintf(text.Below, record.FormatMbit(promised.Min), counted.BelowMinDays, counted.Days),
	}

	if counted.Window != nil {
		lines = append(lines, fmt.Sprintf(text.Window, counted.Window.Count, counted.Window.Of, counted.Window.From, counted.Window.To))
	}

	return lines, ""
}

func share3(hits, total int) string {
	if total == 0 {
		return "-"
	}

	return fmt.Sprintf("%d / %d (%d %%)", hits, total, roundPercent(float64(hits)/float64(total)))
}

func roundPercent(fraction float64) int {
	return int(fraction*percent + rounding)
}

func groupRows(text *Words, tally *judge.Tally) []row {
	names := map[judge.Group]string{
		judge.GroupCounted: text.Counted, judge.GroupSetAside: text.Setaside, judge.GroupFailed: text.Failed,
		judge.GroupNotMeasured: text.Notmeasured, judge.GroupManual: text.Manualgroup,
	}

	rows := make([]row, 0, len(names)+1)
	for _, group := range judge.Groups() {
		rows = append(rows, row{names[group], []string{strconv.Itoa(tally.Group[group])}})
	}

	return append(rows, row{text.Total, []string{strconv.Itoa(tally.Sum())}})
}

func reasonRows(text *Words, tally *judge.Tally) []row {
	var rows []row

	for _, reason := range judge.Reasons() {
		if count := tally.Reason[judge.GroupSetAside][reason]; count > 0 {
			rows = append(rows, row{text.Reasons[reason], []string{strconv.Itoa(count)}})
		}
	}

	return rows
}

func causeRows(text *Words, tally *judge.Tally) []row {
	var rows []row

	for _, group := range []judge.Group{judge.GroupFailed, judge.GroupNotMeasured} {
		for _, cause := range judge.Sorted(tally.Cause[group]) {
			label, known := text.Causes[cause]
			if !known {
				label = cause
			}

			rows = append(rows, row{label, []string{strconv.Itoa(tally.Cause[group][cause])}})
		}
	}

	return rows
}

func ruleLines(text *Words) []string {
	return []string{
		text.RuleLink,
		fmt.Sprintf(text.RuleCPU, int(judge.CPUBeforeLimit), int(judge.CPUDuringLimit)),
		fmt.Sprintf(text.RuleTraffic, judge.TrafficPercent, judge.TrafficFloorBps/bitsPerMbit),
		text.RuleSpeed,
	}
}

// facts is what the finished runs say about how they were made.
type facts struct {
	connections int
	seconds     int
	kinds       map[string]bool
	hosts       map[string]bool
	rtts        []float64
}

func gather(runs []record.Run) *facts {
	found := &facts{connections: 1, kinds: map[string]bool{}, hosts: map[string]bool{}}

	for index := range runs {
		run := &runs[index]
		if run.State != record.StateDone {
			continue
		}

		found.connections, found.seconds = run.Connections, run.Seconds
		found.kinds[run.ServerKind] = true
		found.hosts[run.ServerHost] = true

		if run.RTTMillis >= 0 {
			found.rtts = append(found.rtts, run.RTTMillis)
		}
	}

	return found
}

func (found *facts) medianRTT() string {
	if len(found.rtts) == 0 {
		return "-"
	}

	slices.Sort(found.rtts)

	return strconv.FormatFloat(found.rtts[len(found.rtts)/2], 'f', 0, 64)
}

func (found *facts) hostNames() string {
	names := make([]string, 0, len(found.hosts))

	for host := range found.hosts {
		if host != "" {
			names = append(names, strings.ToValidUTF8(host, "?"))
		}
	}

	slices.Sort(names)

	return strings.Join(names, ", ")
}

func methodLines(text *Words, summary *judge.Summary, runs []record.Run, options *Options) []string {
	found := gather(runs)
	lines := []string{fmt.Sprintf(text.Methodtext, found.connections, found.seconds, summary.Contract.SharePercent, found.medianRTT())}

	if found.connections <= 1 {
		lines = append(lines, text.Singleconn)
	}

	if found.kinds[record.ServerMLab] {
		lines = append(lines, text.ServerMlab)
	}

	if found.kinds[record.ServerOwn] {
		lines = append(lines, text.ServerOwn)
	}

	if names := found.hostNames(); options.IncludeServer && names != "" {
		lines = append(lines, fmt.Sprintf(text.ServerHost, names))
	}

	return append(lines, text.Times, fmt.Sprintf(text.Data, record.FormatSize(summary.DataBytes)))
}

func describeContents(text *Words, options *Options) []string {
	lines := []string{text.Included, text.Notincluded}
	if !options.IncludeServer {
		lines = append(lines, text.Hostnot)
	}

	return lines
}

// Lines is the short text for a terminal: the headline and, for each direction, what the counted results show.
func Lines(summary *judge.Summary, runs []record.Run, options *Options) []string {
	made := build(summary, runs, &Options{Lang: "en", Version: options.Version, Generated: options.Generated})
	lines := slices.Clone(made.Headline)

	for index := range made.Directions {
		chosen := &made.Directions[index]
		if chosen.NoneYet != "" {
			lines = append(lines, chosen.Name+": "+chosen.NoneYet)

			continue
		}

		for number, line := range chosen.Lines {
			prefix := strings.Repeat(" ", nameColumn)
			if number == 0 {
				prefix = chosen.Name + strings.Repeat(" ", max(nameColumn-len(chosen.Name), 1))
			}

			lines = append(lines, prefix+line)
		}
	}

	return lines
}

// ContentLines says what the report holds, in English, for the terminal.
func ContentLines(options *Options) []string {
	return describeContents(words("en"), options)
}

// EmptyTexts names the texts of a language that are empty. A language is finished when this is empty.
func EmptyTexts(lang string) []string {
	chosen := words(lang)
	text := reflect.ValueOf(*chosen)

	var empty []string

	for index := range text.NumField() {
		field := text.Field(index)

		if field.Kind() == reflect.String && field.String() == "" {
			empty = append(empty, text.Type().Field(index).Name)
		}
	}

	for _, reason := range judge.Reasons() {
		if chosen.Reasons[reason] == "" {
			empty = append(empty, "reason "+string(reason))
		}
	}

	for _, cause := range []string{
		record.ReasonMissed, record.ReasonSlept, record.ReasonDataLimit, record.ReasonRefused, record.ReasonServerUnknown,
		record.ReasonInterrupted, record.ReasonDNS, record.ReasonConnect, record.ReasonTimeout, record.ReasonAborted, record.ReasonProtocol,
	} {
		if chosen.Causes[cause] == "" {
			empty = append(empty, "cause "+cause)
		}
	}

	return empty
}
