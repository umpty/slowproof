package report

import (
	"github.com/umpty/slowproof/internal/judge"
	"github.com/umpty/slowproof/internal/record"
)

const (
	labelDownload = "Download"
	labelUpload   = "Upload"
	labelMbit     = "Mbit/s"
)

// Languages the report is written in.
func Languages() []string {
	return []string{"en", "nl", "de"}
}

// Words is the text of the report in one language.
type Words struct {
	Lang          string
	Title         string
	Notice        string
	Period        string
	Headline      string
	Manual        string
	Download      string
	Upload        string
	Atleast       string
	Below         string
	Window        string
	Nocounted     string
	Promised      string
	Maximum       string
	Normal        string
	Minimum       string
	Asseen        string
	Reached       string
	Counted       string
	Setaside      string
	Failed        string
	Notmeasured   string
	Manualgroup   string
	Total         string
	Groups        string
	Groupsnote    string
	ReasonsTitle  string
	CausesTitle   string
	Canbe         string
	Certain       string
	Certaintext   string
	Uncertaintext string
	Setasidespeed string
	Rules         string
	RuleLink      string
	RuleCPU       string
	RuleTraffic   string
	RuleSpeed     string
	Method        string
	Methodtext    string
	Singleconn    string
	ServerOwn     string
	ServerMlab    string
	ServerHost    string
	Times         string
	Data          string
	Contents      string
	Included      string
	Notincluded   string
	Hostnot       string
	Chartspeed    string
	Charthour     string
	Legendcounted string
	Legendaside   string
	Axisnormal    string
	Axismin       string
	Generated     string
	Failedquiet   string
	Unitmbit      string
	Day           string
	Reasons       map[judge.Reason]string
	Causes        map[string]string
}

// words returns the text of the report in one language. A language that is not known gives English.
func words(lang string) *Words {
	switch lang {
	case "nl":
		return dutch()
	case "de":
		return german()
	default:
		return english()
	}
}

func english() *Words {
	return &Words{
		Lang:          "en",
		Title:         "Internet connection report",
		Notice:        "This is not a certified measurement and not legal advice. It shows what one program measured on one computer, and what could have disturbed it.",
		Period:        "Period %s to %s",
		Headline:      "Measured %d times on %d days, %d failed, %d set aside, %d planned times not measured.",
		Manual:        "%d runs outside the plan are listed in the data but not counted.",
		Download:      labelDownload,
		Upload:        labelUpload,
		Atleast:       "At least %s Mbit/s in %d of %d (%d %%, 95 %% range %d to %d %%). Lowest %s, median %s Mbit/s.",
		Below:         "Below %s Mbit/s on %d of %d days.",
		Window:        "%d of %d results below it fall between %02d:00 and %02d:00.",
		Nocounted:     "No measurement counted in this period, so nothing is said about the connection itself.",
		Promised:      "Promised",
		Maximum:       "Maximum",
		Normal:        "Normal",
		Minimum:       "Minimum",
		Asseen:        "As payload",
		Reached:       "Reached by counted results",
		Counted:       "Counted",
		Setaside:      "Set aside",
		Failed:        "Failed",
		Notmeasured:   "Not measured",
		Manualgroup:   "Outside the plan",
		Total:         "All runs",
		Groups:        "Where every run went",
		Groupsnote:    "Every run is in exactly one of these groups.",
		ReasonsTitle:  "Why runs were set aside",
		CausesTitle:   "Why runs failed or were not measured",
		Canbe:         "What the result can then be",
		Certain:       "What the counted results speak for",
		Certaintext:   "A counted result was measured over a cable of known speed, with the processor quiet and no other traffic. What can still be the cause of a low result: the test server, the cable, router or modem at home, and the provider. One test server was used.",
		Uncertaintext: "A result that was set aside can show the same speeds, but it cannot tell the connection from the cause named.",
		Setasidespeed: "Set aside: lowest %s, median %s, highest %s Mbit/s in %d results.",
		Rules:         "Rules, fixed before measuring",
		RuleLink:      "A result counts only over a cable (not Wi-Fi, VPN or another link) of known speed, and a port fast enough to show the normal speed.",
		RuleCPU:       "The processor was under %d %% before the test and under %d %% during it, and both were read.",
		RuleTraffic:   "Other programs moved at most %d %% of the normal speed, or %d Mbit/s when that is more, in the seconds before and after the test, and this was read.",
		RuleSpeed:     "The speed that was measured is never used to set a result aside.",
		Method:        "Method",
		Methodtext:    "ndt7, %d connection(s), %d seconds per direction, speed of the payload, 1 Mbit = 1,000,000 bit. A promised speed is counted as %d %% of it, because headers take the rest. Median round trip to the server %s ms.",
		Singleconn:    "One connection can measure lower than the line gives, above some hundred Mbit/s and with delay.",
		ServerOwn:     "Server: an own server.",
		ServerMlab:    "Server: the servers of M-Lab, which publish every test with the public address of the computer.",
		ServerHost:    "Server host: %s.",
		Times:         "Times are the local time of the computer.",
		Data:          "Data used in this period: about %s.",
		Contents:      "What is in this file",
		Included:      "In it: the promised speeds as typed, the time and speed of every measurement, the kind and speed of the link, the load of the processor, the traffic of other programs, and the kind of server.",
		Notincluded:   "Not in it: public address, Wi-Fi name, computer name, user name, place, account.",
		Hostnot:       "Not in it either: the host name of the server.",
		Chartspeed:    "Speed of every result over time",
		Charthour:     "Median of the counted results by hour of the day",
		Legendcounted: "counted",
		Legendaside:   "set aside",
		Axisnormal:    "normal",
		Axismin:       "minimum",
		Generated:     "Made by slowproof %s on %s.",
		Failedquiet:   "Failed with a quiet cable: %d. Failed with something disturbing: %d. A failure shows that the test did not finish, not why.",
		Unitmbit:      labelMbit,
		Day:           "day",
		Reasons: map[judge.Reason]string{
			judge.ReasonWiFi:             "Wi-Fi: the Wi-Fi can be the cause",
			judge.ReasonVPN:              "VPN: the VPN or its server can be the cause",
			judge.ReasonLinkOther:        "Another kind of link: unknown, can be the cause",
			judge.ReasonLinkUnknown:      "Link not known: nothing says it was a cable",
			judge.ReasonLinkSpeedUnknown: "Speed of the cable port not known",
			judge.ReasonLinkSlow:         "The port of the computer is too slow to show the normal speed",
			judge.ReasonCPUBusy:          "Busy processor: the computer can be the cause",
			judge.ReasonCPUUnknown:       "Load of the processor could not be read",
			judge.ReasonTraffic:          "Other traffic on the connection: other programs or devices can be the cause",
			judge.ReasonTrafficUnknown:   "Other traffic could not be read",
		},
		Causes: map[string]string{
			record.ReasonMissed:        "Computer off or asleep at the planned time",
			record.ReasonSlept:         "Computer fell asleep during the test",
			record.ReasonDataLimit:     "Limit of data of the month reached",
			record.ReasonRefused:       "The server refused the test (the other side)",
			record.ReasonServerUnknown: "No server could be used",
			record.ReasonInterrupted:   "The program was stopped during the test",
			record.ReasonDNS:           "The name of the server could not be found",
			record.ReasonConnect:       "No connection to the server",
			record.ReasonTimeout:       "The test took too long",
			record.ReasonAborted:       "The connection broke during the test",
			record.ReasonProtocol:      "The server did not answer as a test server",
		},
	}
}
