package report

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

const (
	labelMbit     = "Mbit/s"
	labelDownload = "Download"
	labelUpload   = "Upload"
	langEn        = "en"
	langNl        = "nl"
	langDe        = "de"
)

// Languages the report is written in.
func Languages() []string {
	return []string{langEn, langNl, langDe}
}

// Words is the text of the report in one language, with the way that language writes numbers and dates.
type Words struct {
	Lang string
	// Decimal is the sign between the whole and the decimal part of a number.
	Decimal string
	// Dates is the layout of a date in Go's notation.
	Dates string

	Title         string
	Notice        string
	Regional      string
	Proof         string
	Period        string
	Headline      string
	Manual        string
	Outside       string
	Download      string
	Upload        string
	Atleast       string
	Below         string
	Window        string
	Nocounted     string
	Promised      string
	Reached       string
	Level         string
	Maximum       string
	Normal        string
	Minimum       string
	PortLimit     string
	Counted       string
	OtherTraffic  string
	Setaside      string
	Failed        string
	Notmeasured   string
	Manualgroup   string
	Total         string
	GroupsTitle   string
	GroupsNote    string
	ReasonsTitle  string
	TrafficTitle  string
	CausesTitle   string
	Certain       string
	CertainText   string
	UncertainText string
	TrafficText   string
	AsideSpeed    string
	Rules         string
	RuleLink      string
	RuleServer    string
	RuleCPU       string
	RuleCPUBefore string
	RuleTraffic   string
	RuleDuring    string
	RuleWire      string
	UnseenDown    string
	UnseenUp      string
	ConnOne       string
	ConnMany      string
	RuleSpeed     string
	Method        string
	MethodBasis   string
	MethodRuns    string
	MethodRTT     string
	SingleConn    string
	ServerMlab    string
	ServerOwn     string
	ServerHosts   string
	ServersMany   string
	Times         string
	Data          string
	Contents      string
	Included      string
	Notincluded   string
	Hostnot       string
	ChartSpeed    string
	ChartHour     string
	LegendCounted string
	LegendAside   string
	AxisNormal    string
	AxisMin       string
	AxisHour      string
	Generated     string
	FailedQuiet   string
	Reasons       map[judge.Reason]string
	Causes        map[string]string
}

// words returns the text of the report in one language. A language that is not known gives English.
func words(lang string) *Words {
	switch lang {
	case langNl:
		return dutch()
	case langDe:
		return german()
	default:
		return english()
	}
}

// Num writes a number with the decimals of the language.
func (w *Words) Num(value float64, decimals int) string {
	text := strconv.FormatFloat(value, 'f', decimals, 64)

	return strings.Replace(text, ".", w.Decimal, 1)
}

// Mbit writes a speed in bit/s as Mbit/s with at most one decimal.
func (w *Words) Mbit(bps int64) string {
	value := judge.Mbit(bps)
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}

	return w.Num(value, 1)
}

// Kbit writes a promised speed in kbit/s as Mbit/s.
func (w *Words) Kbit(kbit int64) string {
	return strings.Replace(record.FormatMbit(kbit), ".", w.Decimal, 1)
}

// BpsUp writes a speed in bit/s as Mbit/s with one decimal at most, rounded up: it names what can go unseen.
func (w *Words) BpsUp(bps int64) string {
	const tenth = 100_000

	return w.Mbit((bps + tenth - 1) / tenth * tenth)
}

// Connections writes how many connections a run used.
func (w *Words) Connections(count int) string {
	if count == 1 {
		return fmt.Sprintf(w.ConnOne, count)
	}

	return fmt.Sprintf(w.ConnMany, count)
}

// Date writes a day such as 2027-02-10 the way the language does.
func (w *Words) Date(day string) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}

	return parsed.Format(w.Dates)
}

func english() *Words {
	return &Words{
		Lang: langEn, Decimal: ".", Dates: "2006-01-02",
		Title:  "Internet connection report",
		Notice: "This report is not a certified measurement and not legal advice. It shows what one program measured on one computer, and what could have disturbed that measurement.",
		Proof:  "The strongest proof: one computer on a cable, every other device switched off, and nothing else running on the computer.",
		Period: "Period %s to %s",
		Headline: "Measured %d times on %d days: %d failed, %d not counted (%d of them because of other traffic), " +
			"%d planned times not measured.",
		Manual:    "%d runs outside the plan are in the table but not counted.",
		Outside:   "The record holds %d more runs, from %s to %s, that are not in this report. Of the %d of them that counted, %d reached the normal download speed and %d the normal upload speed.",
		Download:  labelDownload,
		Upload:    labelUpload,
		Atleast:   "At least %s Mbit/s in %d of %d results (%s %%, 95 %% interval %s to %s %%). Lowest value %s, median %s Mbit/s.",
		Below:     "Below %s Mbit/s on %d of %d days.",
		Window:    "%d of the %d results below it fall between %02d:00 and %02d:00.",
		Nocounted: "No measurement counted in this period, so nothing is said about the connection itself.",
		Promised:  "Promised", Reached: "Reached by counted results", Level: "Speed in Mbit/s",
		Maximum: "Maximum", Normal: "Normal", Minimum: "Minimum",
		PortLimit: "cannot be shown with this port",
		Counted:   "Counted", OtherTraffic: "Other traffic on this computer", Setaside: "Not counted (cannot be told apart)",
		Failed: "Failed", Notmeasured: "Not measured", Manualgroup: "Asked for, outside the plan", Total: "All runs",
		GroupsTitle:  "Where every run went",
		GroupsNote:   "Every run is in exactly one of these groups.",
		ReasonsTitle: "Why runs were not counted",
		TrafficTitle: "Other traffic that was seen",
		CausesTitle:  "Why runs failed or were not measured",
		Certain:      "What the counted results say",
		CertainText: "A counted result was measured over a cable of known speed, with a quiet processor and no other traffic seen on this computer. " +
			"Other devices in the home cannot be seen by this program: a television or a second computer on the same line is the first thing a provider will name. " +
			"What can still be the cause of a low result: other devices in the home, the test server, the cable, router or modem at home, and the provider.",
		UncertainText: "A result that was not counted can show the same speeds, but it cannot tell the connection from the cause named.",
		TrafficText:   "These runs carried other traffic that this computer itself counted. They are shown, and not held against the provider.",
		AsideSpeed:    "Not counted: lowest value %s, median %s, highest value %s Mbit/s in %d results.",
		Rules:         "Rules, fixed before measuring",
		RuleLink:      "A result counts only over a cable of known speed (not Wi-Fi, a VPN or another link) whose port can show the normal speed; a port shows at most 94 % of its speed as payload.",
		RuleServer:    "The test server is not this computer and not on a private network.",
		RuleCPU:       "The load of the processor, averaged over all processors, was under %d %% before the test and under %d %% during it, and both were read.",
		RuleCPUBefore: "The load of the processor, averaged over all processors, was under %d %% before the test. The load during the test was not read on this system.",
		RuleTraffic:   "Other programs on this computer moved at most %d %% of the normal speed, or %s Mbit/s when that is more, in the seconds before and after the test, and this was read.",
		RuleDuring:    "During the test the interface counted at most the payload of the test plus %d %% (headers, answers, data in the buffers and packets sent again; in the lab, lines that lost up to 5 %% of the packets stayed under it) plus %d %% of the normal speed, or %s Mbit/s when that is more.",
		RuleWire:      "During the test the interface counted, in each direction apart, at most what the system counted for the connections of the test itself, resent packets and headers included, plus %d %%, plus %d %% of the normal speed of that direction, or %s Mbit/s when that is more.",
		UnseenDown:    "During a download test, other traffic of this computer can stay unseen, on average over the test, up to about %s Mbit/s received (%d %% of the normal download speed) and up to about %s Mbit/s sent (%d %% of the normal upload speed).",
		UnseenUp:      "During an upload test, other traffic of this computer can stay unseen, on average over the test, up to about %s Mbit/s sent (%d %% of the normal upload speed) and up to about %s Mbit/s received (%d %% of the normal download speed).",
		RuleSpeed:     "The speed that was measured is never used to leave a result out.",
		Method:        "Method",
		MethodBasis:   "Speeds are those of the payload, 1 Mbit = 1,000,000 bit, and are compared with the promised speeds as they are. The guidance of BEREC (BoR (22) 81) asks for speeds in a contract, and for measuring them, at the level of the payload.",
		MethodRuns:    "%d runs: %s, %d seconds per direction.",
		ConnOne:       "%d connection",
		ConnMany:      "%d connections",
		MethodRTT:     "Median response time of the server: %s ms.",
		SingleConn:    "A single connection can measure less than the line gives, above some hundred Mbit/s and with delay.",
		ServerMlab:    "%d runs with M-Lab, which publishes every test with the public address of the computer.",
		ServerOwn:     "%d runs with a server that the user runs.",
		ServerHosts:   "Test servers used by the counted results: %d.",
		ServersMany:   "Server host names: %s.",
		Times:         "Times are the local time of the computer, at the start of the test.",
		Data:          "Data used in this period: about %s.",
		Contents:      "What is in this file",
		Included:      "In it: the promised speeds as typed, the time and speed of every measurement, the kind and speed of the link, the load of the processor, the traffic that this computer counted, and the kind of server.",
		Notincluded:   "Not in it: public address, Wi-Fi name, computer name, user name, place, account.",
		Hostnot:       "Not in it either: the host name of the server.",
		ChartSpeed:    "Speed of every result",
		ChartHour:     "Median of the counted results by hour of the day",
		LegendCounted: "counted", LegendAside: "not counted", AxisNormal: "normal", AxisMin: "minimum", AxisHour: "hour",
		Generated:   "Made by slowproof %s on %s.",
		FailedQuiet: "Failed with a quiet cable: %d. Failed while something else could be the cause: %d. A failure shows that the test did not finish, not why.",
		Reasons: map[judge.Reason]string{
			judge.ReasonWiFi:             "Wi-Fi: the Wi-Fi can be the cause",
			judge.ReasonVPN:              "The route to the test server runs through a VPN or another virtual link",
			judge.ReasonLinkOther:        "Another kind of link: unknown, can be the cause",
			judge.ReasonLinkUnknown:      "Link not known: nothing says it was a cable",
			judge.ReasonLinkSpeedUnknown: "Speed of the cable port not known",
			judge.ReasonLinkSlow:         "The port of the computer is too slow to show the normal speed",
			judge.ReasonServerLocal:      "The test server is on this computer or in a private network",
			judge.ReasonCPUBusy:          "Busy processor: the computer can be the cause",
			judge.ReasonCPUUnknown:       "Load of the processor could not be read",
			judge.ReasonTrafficUnknown:   "Other traffic could not be read",
			judge.ReasonTraffic:          "Other traffic on this computer in the seconds before or after the test",
			judge.ReasonTrafficDuring:    "More traffic during the test than the test itself carried",
		},
		Causes: map[string]string{
			record.ReasonMissed:        "slowproof was not running at the planned time (computer off, asleep or user logged out)",
			record.ReasonSlept:         "The computer fell asleep during the test",
			record.ReasonDataLimit:     "The data limit of the month was reached; the rest of that month was left out on purpose",
			record.ReasonRefused:       "The server refused the test (the other side)",
			record.ReasonServerUnknown: "No server could be used",
			record.ReasonInterrupted:   "The program was stopped during the test (shutdown or kill)",
			record.ReasonDNS:           "The name of the server could not be found",
			record.ReasonConnect:       "No connection to the server",
			record.ReasonTimeout:       "The test took too long",
			record.ReasonAborted:       "The connection broke during the test",
			record.ReasonProtocol:      "The server did not answer as a test server",
			record.ReasonUnreachable:   "The test server was not reachable",
			record.ReasonServerLocal:   "The test server is on this computer",
		},
	}
}
