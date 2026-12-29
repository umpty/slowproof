package cli_test

import (
	"strings"
	"testing"
	"time"
)

const advice = "Most tests are not counted because this computer has other traffic."

func (s *session) measureFor(hours int) string {
	s.t.Helper()

	var printed strings.Builder

	for range hours * 4 {
		s.clock.now = s.clock.now.Add(15 * time.Minute)
		printed.WriteString(s.must(cmdRun))
	}

	return printed.String()
}

func TestItIsSaidEarlyThatOtherTrafficKeepsTestsFromCounting(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.env.Machine = machine{syncing: true}
	s.must(cmdContract, flagDown, "16/14/8", flagUp, "1.2/1/0.5")
	s.must(cmdServer, flagURL, "wss://198.51.100.9:8080")

	if out := s.measureFor(6); strings.Contains(out, advice) {
		t.Errorf("said after one test or two: %s", out)
	}

	printed := s.measureFor(42)
	contains(t, "run", printed, advice)

	status := s.must(cmdStatus)
	for _, want := range []string{
		advice, "0.7 Mbit/s received and 0.1 Mbit/s sent", "1.4 Mbit/s received and 0.1 Mbit/s sent",
		"Close programs that sync, back up, update or stream",
	} {
		contains(t, "status", status, want)
	}

	if out := s.must(cmdRun, "--quiet"); out != "" {
		t.Errorf("quiet printed %q", out)
	}

	s.env.Machine = machine{}
	s.measureFor(72)

	if out := s.must(cmdStatus); strings.Contains(out, advice) {
		t.Errorf("still said after the programs were closed: %s", out)
	}
}

func TestNothingIsSaidAboutTrafficWhenTestsCount(t *testing.T) {
	t.Parallel()

	s := newSession(t)
	s.setUp()

	if out := s.measureFor(48) + s.must(cmdStatus); strings.Contains(out, advice) {
		t.Errorf("got %s", out)
	}
}
