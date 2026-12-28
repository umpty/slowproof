package around

import (
	"bufio"
	"io/fs"
	"strconv"
	"strings"

	"github.com/umpty/slowproof/internal/record"
)

const (
	routeFlagGateway = 0x2
	routeFlagUp      = 0x1
	hexBase          = 16
	decimalBase      = 10
	bitSize64        = 64
	typeEthernet     = 1
	typeNone         = 65534
	rxBytesField     = 0
	txBytesField     = 8
	netDevFields     = 16
	cpuFields        = 8
	routeFields      = 8
	routeV6Fields    = 10
	ipv6Zero         = "00000000000000000000000000000000"
)

// procfs reads the files that Linux keeps for this.
type procfs struct {
	root fs.FS
}

func (reader procfs) read(name string) (string, bool) {
	data, err := fs.ReadFile(reader.root, name)
	if err != nil {
		return "", false
	}

	return strings.TrimSpace(string(data)), true
}

// defaultInterface finds the interface of the default route with the lowest metric.
func (reader procfs) defaultInterface() (string, bool) {
	if data, ok := reader.read("proc/net/route"); ok {
		if name, found := routeV4(data); found {
			return name, true
		}
	}

	if data, ok := reader.read("proc/net/ipv6_route"); ok {
		return routeV6(data)
	}

	return "", false
}

func routeV4(table string) (string, bool) {
	best, bestMetric, found := "", uint64(0), false

	for line := range strings.SplitSeq(table, "\n") {
		name, metric, ok := defaultRouteV4(strings.Fields(line))
		if ok && (!found || metric < bestMetric) {
			best, bestMetric, found = name, metric, true
		}
	}

	return best, found
}

// defaultRouteV4 reads one line of the table when it is a default route that is up and has a gateway.
func defaultRouteV4(fields []string) (name string, metric uint64, ok bool) {
	if len(fields) < routeFields || fields[1] != "00000000" || fields[7] != "00000000" {
		return "", 0, false
	}

	flags, err := strconv.ParseUint(fields[3], hexBase, bitSize64)
	if err != nil || flags&routeFlagUp == 0 || flags&routeFlagGateway == 0 {
		return "", 0, false
	}

	metric, err = strconv.ParseUint(fields[6], decimalBase, bitSize64)

	return fields[0], metric, err == nil
}

func routeV6(table string) (string, bool) {
	best, bestMetric, found := "", uint64(0), false

	for line := range strings.SplitSeq(table, "\n") {
		fields := strings.Fields(line)
		if len(fields) < routeV6Fields || fields[0] != ipv6Zero || fields[1] != "00" {
			continue
		}

		flags, err := strconv.ParseUint(fields[8], hexBase, bitSize64)
		if err != nil || flags&routeFlagUp == 0 {
			continue
		}

		metric, err := strconv.ParseUint(fields[5], hexBase, bitSize64)
		if err != nil {
			continue
		}

		if !found || metric < bestMetric {
			best, bestMetric, found = fields[9], metric, true
		}
	}

	return best, found
}

func (reader procfs) exists(name string) bool {
	_, err := fs.Stat(reader.root, name)

	return err == nil
}

// link says what the interface is. A name that could be a path never reaches the file system.
func (reader procfs) link(name string) Link {
	if !validName(name) {
		return Link{Kind: record.LinkUnknown}
	}

	base := "sys/class/net/" + name
	kind := reader.kind(name, base)

	link := Link{Kind: kind}

	if kind == record.LinkEthernet {
		if text, ok := reader.read(base + "/speed"); ok {
			if speed, err := strconv.Atoi(text); err == nil && speed > 0 {
				link.Mbit = speed
			}
		}
	}

	return link
}

func (reader procfs) kind(name, base string) record.Link {
	switch {
	case !reader.exists(base):
		return record.LinkUnknown
	case reader.exists(base+"/wireless") || reader.exists(base+"/phy80211"):
		return record.LinkWiFi
	case vpnName(name) || reader.exists(base+"/tun_flags"):
		return record.LinkVPN
	default:
		return reader.kindByType(base)
	}
}

func (reader procfs) kindByType(base string) record.Link {
	text, ok := reader.read(base + "/type")
	number, err := strconv.Atoi(text)

	switch {
	case !ok || err != nil:
		return record.LinkUnknown
	case number == typeNone:
		return record.LinkVPN
	case number != typeEthernet:
		return record.LinkOther
	default:
		return record.LinkEthernet
	}
}

func validName(name string) bool {
	return name != "" && len(name) <= 15 && !strings.ContainsAny(name, "/\x00 \n\t") && name != "." && name != ".."
}

func vpnName(name string) bool {
	for _, prefix := range []string{"tun", "tap", "wg", "utun", "ipsec", "zt", "tailscale", "vpn"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return false
}

func (reader procfs) counters(name string) Counters {
	table, ok := reader.read("proc/net/dev")
	if !ok {
		return Counters{}
	}

	return netDev(table, name)
}

func netDev(table, name string) Counters {
	scanner := bufio.NewScanner(strings.NewReader(table))
	for scanner.Scan() {
		label, rest, found := strings.Cut(scanner.Text(), ":")
		if !found || strings.TrimSpace(label) != name {
			continue
		}

		fields := strings.Fields(rest)
		if len(fields) < netDevFields {
			return Counters{}
		}

		received, errRx := strconv.ParseUint(fields[rxBytesField], decimalBase, bitSize64)
		sent, errTx := strconv.ParseUint(fields[txBytesField], decimalBase, bitSize64)

		if errRx != nil || errTx != nil {
			return Counters{}
		}

		return Counters{Rx: received, Tx: sent, OK: true}
	}

	return Counters{}
}

func (reader procfs) ticks() Ticks {
	data, ok := reader.read("proc/stat")
	if !ok {
		return Ticks{}
	}

	return procStat(data)
}

// procStat reads the first line, which adds up every processor: user nice system idle iowait irq softirq steal.
func procStat(data string) Ticks {
	line, _, _ := strings.Cut(data, "\n")

	fields := strings.Fields(line)
	if len(fields) < cpuFields+1 || fields[0] != "cpu" {
		return Ticks{}
	}

	var values [cpuFields]uint64

	for index := range values {
		value, err := strconv.ParseUint(fields[index+1], decimalBase, bitSize64)
		if err != nil {
			return Ticks{}
		}

		values[index] = value
	}

	var total uint64
	for _, value := range values {
		total += value
	}

	idle := values[3] + values[4]
	if idle > total {
		return Ticks{}
	}

	return Ticks{Busy: total - idle, Total: total, OK: true}
}
