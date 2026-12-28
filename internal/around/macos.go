package around

import (
	"bufio"
	"regexp"
	"strconv"
	"strings"

	"github.com/umpty/slowproof/internal/record"
)

const gigabit = 1000

// routeInterface reads the interface out of the answer to "route -n get default".
func routeInterface(output string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if name, found := strings.CutPrefix(strings.TrimSpace(line), "interface:"); found {
			name = strings.TrimSpace(name)

			return name, validName(name)
		}
	}

	return "", false
}

// hardwarePort finds the name of the port that belongs to a device in the answer to "networksetup -listallhardwareports".
func hardwarePort(output, device string) string {
	port := ""

	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)

		if name, found := strings.CutPrefix(line, "Hardware Port:"); found {
			port = strings.TrimSpace(name)

			continue
		}

		if name, found := strings.CutPrefix(line, "Device:"); found && strings.TrimSpace(name) == device && port != "" {
			return port
		}
	}

	return ""
}

// macLinkKind tells the kind of link from the name of the interface and of its hardware port.
func macLinkKind(device, port string) record.Link {
	for _, prefix := range []string{"utun", "ipsec", "tun", "tap", "wg", "gif"} {
		if strings.HasPrefix(device, prefix) {
			return record.LinkVPN
		}
	}

	if port == "" {
		return record.LinkUnknown
	}

	lower := strings.ToLower(port)

	switch {
	case strings.Contains(lower, "wi-fi") || strings.Contains(lower, "airport"):
		return record.LinkWiFi
	case strings.Contains(lower, "ethernet") || strings.Contains(lower, " lan"):
		return record.LinkEthernet
	default:
		return record.LinkOther
	}
}

// mediaMbit reads the speed out of the media line of "ifconfig <device>", such as "1000baseT <full-duplex>".
func mediaMbit(output string) int {
	pattern := regexp.MustCompile(`(?i)media:.*\((\d+)(g?)base`)

	for line := range strings.SplitSeq(output, "\n") {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		value, err := strconv.Atoi(match[1])
		if err != nil || value <= 0 {
			return 0
		}

		if match[2] != "" {
			value *= gigabit
		}

		return value
	}

	return 0
}

// netstatCounters reads the bytes of one device out of "netstat -ib".
func netstatCounters(output, device string) Counters {
	scanner := bufio.NewScanner(strings.NewReader(output))
	fromEnd := map[string]int{}

	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}

		if fields[0] == "Name" {
			for index, name := range fields {
				fromEnd[name] = len(fields) - index
			}

			continue
		}

		if fields[0] != device || len(fields) < 3 || !strings.HasPrefix(fields[2], "<Link#") {
			continue
		}

		received, okRx := fieldFromEnd(fields, fromEnd["Ibytes"])
		sent, okTx := fieldFromEnd(fields, fromEnd["Obytes"])

		if !okRx || !okTx {
			return Counters{}
		}

		return Counters{Rx: received, Tx: sent, OK: true}
	}

	return Counters{}
}

func fieldFromEnd(fields []string, fromEnd int) (uint64, bool) {
	if fromEnd == 0 || fromEnd > len(fields) {
		return 0, false
	}

	value, err := strconv.ParseUint(fields[len(fields)-fromEnd], decimalBase, bitSize64)

	return value, err == nil
}

// topBusy reads the busy share out of the last "CPU usage" line of "top -l 2".
func topBusy(output string) (float64, bool) {
	pattern := regexp.MustCompile(`CPU usage:.*?([0-9.]+)% idle`)
	busy, found := 0.0, false

	for line := range strings.SplitSeq(output, "\n") {
		match := pattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}

		idle, err := strconv.ParseFloat(match[1], bitSize64)
		if err != nil || idle < 0 || idle > percent {
			continue
		}

		busy, found = percent-idle, true
	}

	return busy, found
}
