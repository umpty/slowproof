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
	percent     = 100
	rounding    = 0.5
	nameColumn  = 10
	bitsPerMbit = 1_000_000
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
	Intro      []string
	Headline   []string
	Period     string
	Directions []direction
	Groups     []row
	Reasons    []row
	Traffic    []row
	Causes     []row
	Rules      []string
	Method     []string
	Contents   []string
	Footer     string
	Failed     string
	Style      template.CSS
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

	made := &view{Words: text, Lang: text.Lang, Style: template.CSS(styleSource)}
	made.Period = fmt.Sprintf(text.Period, text.Date(summary.FirstDay), text.Date(summary.LastDay))
	made.Intro = []string{text.Notice, text.Proof}

	if text.Regional != "" {
		made.Intro = append(made.Intro, text.Regional)
	}

	made.Headline = append(made.Headline, fmt.Sprintf(text.Headline, summary.Attempts, summary.Days, tally.Group[judge.GroupFailed],
		tally.Group[judge.GroupSetAside]+tally.Group[judge.GroupOtherTraffic], tally.Group[judge.GroupOtherTraffic], tally.Group[judge.GroupNotMeasured]))

	if manual := tally.Group[judge.GroupManual]; manual > 0 {
		made.Headline = append(made.Headline, fmt.Sprintf(text.Manual, manual))
	}

	if outside := &summary.Outside; outside.Runs > 0 {
		made.Headline = append(made.Headline, fmt.Sprintf(text.Outside, outside.Runs, text.Date(outside.FirstDay), text.Date(outside.LastDay),
			outside.Counted, outside.ReachedDown, outside.ReachedUp))
	}

	if tally.Group[judge.GroupFailed] > 0 {
		made.Failed = fmt.Sprintf(text.FailedQuiet, tally.Quiet, tally.Disturbed)
	}

	facts := gather(summary, runs)

	made.Directions = []direction{
		describe(text, text.Download, down, summary, runs, facts),
		describe(text, text.Upload, up, summary, runs, facts),
	}

	made.Groups = groupRows(text, tally)
	made.Reasons = reasonRows(text, tally, judge.GroupSetAside)
	made.Traffic = reasonRows(text, tally, judge.GroupOtherTraffic)
	made.Causes = causeRows(text, tally)
	made.Rules = ruleLines(text, facts)
	made.Method = methodLines(text, summary, facts, options)
	made.Contents = describeContents(text, options)
	made.Footer = fmt.Sprintf(text.Generated, options.Version, text.Date(options.Generated.Format(time.DateOnly)))

	return made
}

func describe(text *Words, name string, which way, summary *judge.Summary, runs []record.Run, found *facts) direction {
	contract := summary.Contract
	counted, aside, promised := &summary.CountedDown, &summary.AsideDown, contract.Down

	if which == up {
		counted, aside, promised = &summary.CountedUp, &summary.AsideUp, contract.Up
	}

	made := direction{Name: name}
	levels := []struct {
		name string
		kbit int64
		hits int
	}{{text.Maximum, promised.Max, counted.AtLeastMax}, {text.Normal, promised.Normal, counted.AtLeastNormal}, {text.Minimum, promised.Min, counted.AtLeastMin}}

	for _, level := range levels {
		reached := share3(level.hits, counted.N)
		if counted.PortKbit > 0 && counted.PortKbit < level.kbit {
			reached = text.PortLimit
		}

		made.Table = append(made.Table, row{level.name, []string{text.Kbit(level.kbit), reached}})
	}

	other := contract.Up
	if which == up {
		other = contract.Down
	}

	made.Lines, made.NoneYet = countedLines(text, counted, &promised, &other, found, which)

	if aside.N > 0 {
		made.Aside = fmt.Sprintf(text.AsideSpeed, text.Mbit(aside.Lowest), text.Mbit(aside.Median), text.Mbit(aside.Highest), aside.N)
	}

	made.Chart = speedChart(text, runs, contract, which)
	made.Hours = hourChart(text, counted, &promised)

	return made
}

func countedLines(text *Words, counted *judge.Series, promised, other *record.Speeds, found *facts, which way) (lines []string, none string) {
	if counted.N == 0 {
		return nil, text.Nocounted
	}

	low, high := judge.Wilson(counted.AtLeastNormal, counted.N)
	lines = []string{
		fmt.Sprintf(text.Atleast, text.Kbit(promised.Normal), counted.AtLeastNormal, counted.N,
			strconv.Itoa(roundPercent(float64(counted.AtLeastNormal)/float64(counted.N))), strconv.Itoa(roundPercent(low)), strconv.Itoa(roundPercent(high)),
			text.Mbit(counted.Lowest), text.Mbit(counted.Median)),
		fmt.Sprintf(text.Below, text.Kbit(promised.Min), counted.BelowMinDays, counted.Days),
	}

	if counted.Window != nil {
		lines = append(lines, fmt.Sprintf(text.Window, counted.Window.Count, counted.Window.Of, counted.Window.From, counted.Window.To))
	}

	same, opposite := found.unseenPercent()
	unseen := text.UnseenDown

	if which == up {
		unseen = text.UnseenUp
	}

	lines = append(lines, fmt.Sprintf(unseen, text.Kbit(promised.Normal*int64(same)/percent), same, text.Kbit(other.Normal*int64(opposite)/percent), opposite))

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
		judge.GroupCounted: text.Counted, judge.GroupOtherTraffic: text.OtherTraffic, judge.GroupSetAside: text.Setaside,
		judge.GroupFailed: text.Failed, judge.GroupNotMeasured: text.Notmeasured, judge.GroupManual: text.Manualgroup,
	}

	rows := make([]row, 0, len(names)+1)
	for _, group := range judge.Groups() {
		rows = append(rows, row{names[group], []string{strconv.Itoa(tally.Group[group])}})
	}

	return append(rows, row{text.Total, []string{strconv.Itoa(tally.Sum())}})
}

func reasonRows(text *Words, tally *judge.Tally, group judge.Group) []row {
	var rows []row

	for _, reason := range judge.Reasons() {
		if count := tally.Reason[group][reason]; count > 0 {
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

// facts is what the counted runs say about how they were made.
type facts struct {
	settings    map[[2]int]int
	kinds       map[string]int
	hosts       map[string]bool
	rtts        []float64
	single      bool
	duringRead  bool
	wired       bool
	countedRuns int
}

func gather(summary *judge.Summary, runs []record.Run) *facts {
	found := &facts{settings: map[[2]int]int{}, kinds: map[string]int{}, hosts: map[string]bool{}, duringRead: true, wired: true}

	for index := range runs {
		run := &runs[index]
		if judge.Judge(run, summary.Contract).Group != judge.GroupCounted {
			continue
		}

		found.countedRuns++
		found.settings[[2]int{run.Connections, run.Seconds}]++
		found.kinds[run.ServerKind]++
		found.hosts[run.ServerHost] = true
		found.single = found.single || run.Connections <= 1
		found.duringRead = found.duringRead && run.Around.CPUDuring >= 0
		found.wired = found.wired && run.Around.OwnDown > 0 && run.Around.OwnUp > 0

		if run.RTTMillis >= 0 {
			found.rtts = append(found.rtts, run.RTTMillis)
		}
	}

	return found
}

// unseenPercent is how much of the normal speed other traffic of this computer can have during a test without being
// seen, in the direction of the test and in the other one. With the count of the system both ways are held against
// their own count. Without it the other direction is not seen at all.
func (found *facts) unseenPercent() (same, opposite int) {
	if found.wired {
		return judge.WireAllowancePercent + judge.TrafficDuringPercent, judge.TrafficDuringPercent
	}

	return judge.AllowancePercent + judge.TrafficDuringPercent, percent
}

func (found *facts) medianRTT(text *Words) string {
	if len(found.rtts) == 0 {
		return "-"
	}

	slices.Sort(found.rtts)

	return text.Num(found.rtts[len(found.rtts)/2], 0)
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

func ruleLines(text *Words, found *facts) []string {
	lines := []string{text.RuleLink, text.RuleServer}

	if found.countedRuns == 0 {
		return append(lines, text.RuleSpeed)
	}

	if found.duringRead {
		lines = append(lines, fmt.Sprintf(text.RuleCPU, int(judge.CPUBeforeLimit), int(judge.CPUDuringLimit)))
	} else {
		lines = append(lines, fmt.Sprintf(text.RuleCPUBefore, int(judge.CPUBeforeLimit)))
	}

	during := fmt.Sprintf(text.RuleDuring, judge.AllowancePercent, judge.TrafficDuringPercent)
	if found.wired {
		during = fmt.Sprintf(text.RuleWire, judge.WireAllowancePercent, judge.TrafficDuringPercent)
	}

	return append(lines, fmt.Sprintf(text.RuleTraffic, judge.TrafficPercent, judge.TrafficFloorBps/bitsPerMbit), during, text.RuleSpeed)
}

func methodLines(text *Words, summary *judge.Summary, found *facts, options *Options) []string {
	lines := []string{text.MethodBasis}

	keys := make([][2]int, 0, len(found.settings))
	for key := range found.settings {
		keys = append(keys, key)
	}

	slices.SortFunc(keys, func(first, second [2]int) int { return found.settings[second] - found.settings[first] })

	for _, key := range keys {
		lines = append(lines, fmt.Sprintf(text.MethodRuns, found.settings[key], text.Connections(key[0]), key[1]))
	}

	if len(found.rtts) > 0 {
		lines = append(lines, fmt.Sprintf(text.MethodRTT, found.medianRTT(text)))
	}

	if found.single {
		lines = append(lines, text.SingleConn)
	}

	if count := found.kinds[record.ServerMLab]; count > 0 {
		lines = append(lines, fmt.Sprintf(text.ServerMlab, count))
	}

	if count := found.kinds[record.ServerOwn]; count > 0 {
		lines = append(lines, fmt.Sprintf(text.ServerOwn, count))
	}

	if len(found.hosts) > 0 {
		lines = append(lines, fmt.Sprintf(text.ServerHosts, len(found.hosts)))
	}

	if names := found.hostNames(); options.IncludeServer && names != "" {
		lines = append(lines, fmt.Sprintf(text.ServersMany, names))
	}

	return append(lines, text.Times, fmt.Sprintf(text.Data, strings.Replace(record.FormatSize(summary.DataBytes), ".", text.Decimal, 1)))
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
	made := build(summary, runs, &Options{Lang: langEn, Version: options.Version, Generated: options.Generated})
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
	return describeContents(words(langEn), options)
}

// Texts returns every text of a language by its name: the fixed texts, the reasons and the causes.
func Texts(lang string) map[string]string {
	chosen := words(lang)
	text := reflect.ValueOf(*chosen)
	found := map[string]string{}

	for index := range text.NumField() {
		if field := text.Field(index); field.Kind() == reflect.String {
			found[text.Type().Field(index).Name] = field.String()
		}
	}

	for reason, label := range chosen.Reasons {
		found["reason "+string(reason)] = label
	}

	for cause, label := range chosen.Causes {
		found["cause "+cause] = label
	}

	return found
}

// EmptyTexts names the texts of a language that are empty. A language is finished when this is empty.
func EmptyTexts(lang string) []string {
	chosen := words(lang)
	text := reflect.ValueOf(*chosen)

	var empty []string

	for index := range text.NumField() {
		field := text.Field(index)

		if field.Kind() == reflect.String && field.String() == "" && text.Type().Field(index).Name != "Regional" {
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
		record.ReasonUnreachable, record.ReasonServerLocal,
	} {
		if chosen.Causes[cause] == "" {
			empty = append(empty, "cause "+cause)
		}
	}

	return empty
}
