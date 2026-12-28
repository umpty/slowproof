package timer_test

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/umpty/slowproof/internal/timer"
)

const (
	program  = "/usr/local/bin/slowproof"
	hostile  = `/opt/my "dir"/100% $HOME/it's/slowproof`
	database = "/home/me/data/slowproof.db"
)

func contains(t *testing.T, what, text, want string) {
	t.Helper()

	if !strings.Contains(text, want) {
		t.Errorf("%s lacks %q: %q", what, want, text)
	}
}

func TestSystemdServiceQuotesEverything(t *testing.T) {
	t.Parallel()

	service, err := timer.SystemdService(hostile, database)
	if err != nil {
		t.Fatal(err)
	}

	contains(t, "service", service, `ExecStart="/opt/my \"dir\"/100%% $$HOME/it's/slowproof" "run" "--quiet" "--db" "/home/me/data/slowproof.db"`)
	contains(t, "service", service, "Type=oneshot")
	contains(t, "service", service, "Nice=19")

	plain, err := timer.SystemdService(program, "")
	if err != nil || strings.Contains(plain, "--db") {
		t.Errorf("got %q, %v", plain, err)
	}
}

func TestSystemdTimerRunsAfterSleepToo(t *testing.T) {
	t.Parallel()

	text := timer.SystemdTimer()
	contains(t, "timer", text, "OnCalendar=*:0/15")
	contains(t, "timer", text, "Persistent=true")
	contains(t, "timer", text, "WantedBy=timers.target")
}

func TestLaunchdIsValidXMLWhateverThePath(t *testing.T) {
	t.Parallel()

	plist, err := timer.Launchd(`/Applications/A&B <x>/slowproof`, database)
	if err != nil {
		t.Fatal(err)
	}

	var parsed struct {
		Strings []string `xml:"dict>array>string"`
	}

	if err := xml.Unmarshal([]byte(plist), &parsed); err != nil {
		t.Fatalf("not XML: %v\n%s", err, plist)
	}

	if len(parsed.Strings) != 5 || parsed.Strings[0] != `/Applications/A&B <x>/slowproof` {
		t.Errorf("got %q", parsed.Strings)
	}

	contains(t, "plist", plist, "<integer>900</integer>")
	contains(t, "plist", plist, timer.Label)
}

func TestCronQuotesForTheShell(t *testing.T) {
	t.Parallel()

	line, err := timer.Cron(hostile, "")
	if err != nil {
		t.Fatal(err)
	}

	contains(t, "line", line, `'/opt/my "dir"/100\% $HOME/it'\''s/slowproof' 'run' '--quiet'`)

	if !strings.HasPrefix(line, "*/15 * * * * ") || strings.Count(line, "\n") != 1 {
		t.Errorf("got %q", line)
	}
}

func refused(t *testing.T, what string, err error) {
	t.Helper()

	if !errors.Is(err, timer.ErrPath) {
		t.Errorf("%s: %v", what, err)
	}
}

func TestProgramPathsWithControlCharactersAreRefused(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"", "/a\nb", "/a\x00b", "/a\x1bb", "/a\x7fb"} {
		_, err := timer.SystemdService(path, "")
		refused(t, "service "+path, err)

		_, err = timer.Launchd(path, database)
		refused(t, "launchd "+path, err)

		_, err = timer.Cron(path, database)
		refused(t, "cron "+path, err)
	}
}

func TestDatabasePathsWithControlCharactersAreRefused(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/a\nb", "/a\x00b", "/a\x1bb", "/a\x7fb"} {
		_, err := timer.SystemdService(program, path)
		refused(t, "service "+path, err)

		_, err = timer.Launchd(program, path)
		refused(t, "launchd "+path, err)

		_, err = timer.Cron(program, path)
		refused(t, "cron "+path, err)
	}
}
