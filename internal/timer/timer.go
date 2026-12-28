// Package timer writes the files that make the system run slowproof every quarter of an hour. The program itself
// decides at each call whether a measurement is due, so a call that finds nothing to do costs next to nothing.
package timer

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
)

// ErrPath says that a path cannot be written into a file of the system without changing its meaning.
var ErrPath = errors.New("the path holds a character that cannot be written safely")

// Label names the job of launchd.
const Label = "org.umpty.slowproof"

// Interval is the time between two calls, in minutes.
const Interval = 15

const argumentCount = 5

func check(values ...string) error {
	for _, value := range values {
		if value == "" || strings.ContainsFunc(value, func(character rune) bool { return character < ' ' || character == 0x7f }) {
			return fmt.Errorf("%w: %q", ErrPath, value)
		}
	}

	return nil
}

func arguments(executable, database string) []string {
	list := []string{executable, "run", "--quiet"}
	if database != "" {
		list = append(list, "--db", database)
	}

	return list
}

func systemdQuote(text string) string {
	text = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(text)

	return `"` + text + `"`
}

// SystemdService is the unit that runs one call.
func SystemdService(executable, database string) (string, error) {
	if err := check(executable); err != nil {
		return "", err
	}

	if database != "" {
		if err := check(database); err != nil {
			return "", err
		}
	}

	quoted := make([]string, 0, argumentCount)
	for _, argument := range arguments(executable, database) {
		quoted = append(quoted, systemdQuote(argument))
	}

	return "[Unit]\nDescription=slowproof measurement\n\n[Service]\nType=oneshot\nNice=19\nIOSchedulingClass=idle\nExecStart=" + strings.Join(quoted, " ") + "\n", nil
}

// SystemdTimer is the unit that calls the service. A call that was missed while the computer slept runs on wake.
func SystemdTimer() string {
	return fmt.Sprintf("[Unit]\nDescription=slowproof measurement every %d minutes\n\n[Timer]\nOnCalendar=*:0/%d\nPersistent=true\nRandomizedDelaySec=60\nUnit=slowproof.service\n\n[Install]\nWantedBy=timers.target\n", Interval, Interval)
}

// Launchd is the property list of a launch agent.
func Launchd(executable, database string) (string, error) {
	if err := check(executable); err != nil {
		return "", err
	}

	if database != "" {
		if err := check(database); err != nil {
			return "", err
		}
	}

	var out bytes.Buffer

	out.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\">\n<dict>\n")
	out.WriteString("\t<key>Label</key>\n\t<string>" + Label + "</string>\n\t<key>ProgramArguments</key>\n\t<array>\n")

	for _, argument := range arguments(executable, database) {
		var escaped bytes.Buffer
		if err := xml.EscapeText(&escaped, []byte(argument)); err != nil {
			return "", fmt.Errorf("writing the property list: %w", err)
		}

		out.WriteString("\t\t<string>" + escaped.String() + "</string>\n")
	}

	fmt.Fprintf(&out, "\t</array>\n\t<key>StartInterval</key>\n\t<integer>%d</integer>\n\t<key>ProcessType</key>\n\t<string>Background</string>\n\t<key>LowPriorityIO</key>\n\t<true/>\n\t<key>Nice</key>\n\t<integer>19</integer>\n</dict>\n</plist>\n", Interval*60) //nolint:mnd // minutes to seconds

	return out.String(), nil
}

func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(text, "'", `'\''`), "%", `\%`) + "'"
}

// Cron is one line for a crontab.
func Cron(executable, database string) (string, error) {
	if err := check(executable); err != nil {
		return "", err
	}

	if database != "" {
		if err := check(database); err != nil {
			return "", err
		}
	}

	parts := make([]string, 0, argumentCount)
	for _, argument := range arguments(executable, database) {
		parts = append(parts, shellQuote(argument))
	}

	return fmt.Sprintf("*/%d * * * * %s\n", Interval, strings.Join(parts, " ")), nil
}
