package around

import (
	"context"
	"net/netip"
	"testing"
	"testing/fstest"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

const (
	pathRoute = "proc/net/route"
	pathType  = "sys/class/net/eth0/type"
	nameEth0  = "eth0"
)

const routeTable = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wlan0	00000000	0100A8C0	0003	0	0	600	00000000	0	0	0
eth0	00000000	0100A8C0	0003	0	0	100	00000000	0	0	0
eth0	0000A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
`

const devTable = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 10 0 0 0 0 0 0 1000 10 0 0 0 0 0 0
  eth0: 123456 100 0 0 0 0 0 0 654321 90 0 0 0 0 0 0
`

func files(extra map[string]string) procfs {
	system := fstest.MapFS{
		pathRoute:      {Data: []byte(routeTable)},
		"proc/net/dev": {Data: []byte(devTable)},
		"proc/stat":    {Data: []byte("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3 4 5 6 7 8 9 10\n")},
	}

	for name, content := range extra {
		system[name] = &fstest.MapFile{Data: []byte(content)}
	}

	return procfs{root: system}
}

func TestDefaultInterfacePicksTheLowestMetric(t *testing.T) {
	t.Parallel()

	if name, ok := files(nil).defaultInterface(); !ok || name != nameEth0 {
		t.Errorf("got %q %v", name, ok)
	}

	none := procfs{root: fstest.MapFS{pathRoute: {Data: []byte("Iface Destination Gateway Flags RefCnt Use Metric Mask\neth0 0000A8C0 0 0001 0 0 0 00FFFFFF\n")}}}
	if name, ok := none.defaultInterface(); ok {
		t.Errorf("a route that is no default route was taken: %q", name)
	}

	down := procfs{root: fstest.MapFS{pathRoute: {Data: []byte("Iface Destination Gateway Flags RefCnt Use Metric Mask\neth0 00000000 0 0000 0 0 0 00000000\n")}}}
	if name, ok := down.defaultInterface(); ok {
		t.Errorf("a route that is not up was taken: %q", name)
	}
}

func TestDefaultInterfaceFallsBackToIPv6(t *testing.T) {
	t.Parallel()

	table := "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 enp3s0\n" +
		"20010db8000000000000000000000000 20 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth9\n"

	reader := procfs{root: fstest.MapFS{"proc/net/ipv6_route": {Data: []byte(table)}}}
	if name, ok := reader.defaultInterface(); !ok || name != "enp3s0" {
		t.Errorf("got %q %v", name, ok)
	}

	if _, ok := (procfs{root: fstest.MapFS{}}).defaultInterface(); ok {
		t.Error("an empty system has a default interface")
	}
}

func TestLinkKinds(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		extra map[string]string
		iface string
		kind  record.Link
		mbit  int
	}{
		{"cable", map[string]string{pathType: "1", "sys/class/net/eth0/speed": "1000"}, nameEth0, record.LinkEthernet, 1000},
		{"cable without speed", map[string]string{pathType: "1", "sys/class/net/eth0/speed": "-1"}, nameEth0, record.LinkEthernet, 0},
		{"cable that does not say", map[string]string{pathType: "1"}, nameEth0, record.LinkEthernet, 0},
		{"wifi", map[string]string{"sys/class/net/wlan0/type": "1", "sys/class/net/wlan0/wireless/status": "0"}, "wlan0", record.LinkWiFi, 0},
		{"wifi by phy", map[string]string{"sys/class/net/wlp2s0/type": "1", "sys/class/net/wlp2s0/phy80211/name": "phy0"}, "wlp2s0", record.LinkWiFi, 0},
		{"openvpn", map[string]string{"sys/class/net/tun0/type": "65534", "sys/class/net/tun0/tun_flags": "0x1002"}, "tun0", record.LinkVPN, 0},
		{"wireguard", map[string]string{"sys/class/net/corp/type": "65534"}, "corp", record.LinkVPN, 0},
		{"named like a vpn", map[string]string{"sys/class/net/wg0/type": "1"}, "wg0", record.LinkVPN, 0},
		{"ppp", map[string]string{"sys/class/net/ppp0/type": "512"}, "ppp0", record.LinkOther, 0},
		{"no such interface", nil, "eth7", record.LinkUnknown, 0},
		{"no type", map[string]string{"sys/class/net/eth1/x": "1"}, "eth1", record.LinkUnknown, 0},
		{"type that is no number", map[string]string{"sys/class/net/eth1/type": "ether"}, "eth1", record.LinkUnknown, 0},
		{"path instead of name", map[string]string{pathType: "1"}, "../../../etc", record.LinkUnknown, 0},
		{"empty name", nil, "", record.LinkUnknown, 0},
	} {
		got := files(test.extra).link(test.iface)
		if got.Kind != test.kind || got.Mbit != test.mbit {
			t.Errorf("%s: got %+v", test.name, got)
		}
	}
}

func TestCounters(t *testing.T) {
	t.Parallel()

	if got := files(nil).counters(nameEth0); !got.OK || got.Rx != 123456 || got.Tx != 654321 {
		t.Errorf("got %+v", got)
	}

	if got := files(nil).counters("eth1"); got.OK {
		t.Errorf("got %+v for an interface that is not there", got)
	}

	if got := (procfs{root: fstest.MapFS{}}).counters(nameEth0); got.OK {
		t.Errorf("got %+v without a file", got)
	}

	for _, broken := range []string{"eth0: 1 2 3\n", "eth0: x 1 1 1 1 1 1 1 y 1 1 1 1 1 1 1\n"} {
		if got := netDev(broken, nameEth0); got.OK {
			t.Errorf("got %+v for %q", got, broken)
		}
	}
}

func TestTicks(t *testing.T) {
	t.Parallel()

	got := files(nil).ticks()
	if !got.OK || got.Total != 1000 || got.Busy != 150 {
		t.Errorf("got %+v", got)
	}

	for _, broken := range []string{"", "cpu 1 2\n", "cpu a b c d e f g h\n", "intr 1 2 3 4 5 6 7 8 9\n"} {
		if got := procStat(broken); got.OK {
			t.Errorf("got %+v for %q", got, broken)
		}
	}

	if got := (procfs{root: fstest.MapFS{}}).ticks(); got.OK {
		t.Errorf("got %+v without a file", got)
	}
}

func TestBetween(t *testing.T) {
	t.Parallel()

	start := time.Unix(1_800_000_000, 0)
	first := Snapshot{At: start, Counters: Counters{Rx: 100, Tx: 200, OK: true}, CPU: Ticks{Busy: 10, Total: 100, OK: true}}
	second := Snapshot{At: start.Add(2 * time.Second), Counters: Counters{Rx: 1100, Tx: 1200, OK: true}, CPU: Ticks{Busy: 60, Total: 200, OK: true}}

	got := Between(first, second)
	if got.Seconds != 2 || got.RxBytes != 1000 || got.TxBytes != 1000 || got.CPU != 50 {
		t.Errorf("got %+v", got)
	}

	reset := second
	reset.Counters.Rx = 5

	if got := Between(first, reset); got.RxBytes != record.Unknown || got.TxBytes != record.Unknown {
		t.Errorf("a counter that went down gave %+v", got)
	}

	if got := Between(Snapshot{At: start}, second); got.RxBytes != record.Unknown || got.CPU != record.Unknown {
		t.Errorf("an unread snapshot gave %+v", got)
	}

	still := second
	still.CPU.Total = first.CPU.Total

	if got := Between(first, still); got.CPU != record.Unknown {
		t.Errorf("no time passed but got %+v", got)
	}
}

func TestWaitStopsWithTheContext(t *testing.T) {
	t.Parallel()

	noError(t, Wait(t.Context(), time.Millisecond))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := Wait(ctx, time.Hour); err == nil {
		t.Error("waited the whole hour")
	}
}

func TestMacRoute(t *testing.T) {
	t.Parallel()

	output := "   route to: default\ndestination: default\n       mask: default\n    gateway: 192.168.1.1\n  interface: en0\n      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>\n"
	if name, ok := routeInterface(output); !ok || name != "en0" {
		t.Errorf("got %q %v", name, ok)
	}

	for _, bad := range []string{"", "interface: ../../x\n", "route: not in table\n"} {
		if name, ok := routeInterface(bad); ok {
			t.Errorf("got %q for %q", name, bad)
		}
	}
}

func TestMacLinkKinds(t *testing.T) {
	t.Parallel()

	ports := "Hardware Port: Ethernet Adapter (en4)\nDevice: en4\nEthernet Address: aa\n\nHardware Port: Wi-Fi\nDevice: en0\nEthernet Address: bb\n\nHardware Port: Thunderbolt Bridge\nDevice: bridge0\n\nHardware Port: USB 10/100/1000 LAN\nDevice: en5\n"

	for _, test := range []struct {
		device string
		kind   record.Link
	}{
		{"en0", record.LinkWiFi},
		{"en4", record.LinkEthernet},
		{"en5", record.LinkEthernet},
		{"bridge0", record.LinkOther},
		{"utun3", record.LinkVPN},
		{"en9", record.LinkUnknown},
	} {
		port := hardwarePort(ports, test.device)
		if got := macLinkKind(test.device, port); got != test.kind {
			t.Errorf("%s: got %s", test.device, got)
		}
	}
}

func TestMacMedia(t *testing.T) {
	t.Parallel()

	for output, want := range map[string]int{
		"en4: flags=8863\n\tmedia: autoselect (1000baseT <full-duplex>)\n": 1000,
		"\tmedia: autoselect (100baseTX <full-duplex,flow-control>)\n":     100,
		"\tmedia: autoselect (10Gbase-T <full-duplex>)\n":                  10000,
		"\tmedia: autoselect (2500Base-T <full-duplex>)\n":                 2500,
		"\tmedia: autoselect\n":                                            0,
		"\tmedia: autoselect (none)\n":                                     0,
		"":                                                                 0,
	} {
		if got := mediaMbit(output); got != want {
			t.Errorf("%q: got %d, want %d", output, got, want)
		}
	}
}

func TestMacNetstat(t *testing.T) {
	t.Parallel()

	output := `Name       Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll
lo0        16384 <Link#1>                          1000     0     200000     1000     0     200000     0
en0        1500  <Link#14>   aa:bb:cc:dd:ee:ff   50000     0  123456789    40000     0   98765432     0
en0        1500  192.168.1     192.168.1.5        50000     -  123456789    40000     -   98765432     -
`

	if got := netstatCounters(output, "en0"); !got.OK || got.Rx != 123456789 || got.Tx != 98765432 {
		t.Errorf("got %+v", got)
	}

	if got := netstatCounters(output, "en1"); got.OK {
		t.Errorf("got %+v for a device that is not there", got)
	}

	if got := netstatCounters("en0 1500 <Link#1> a 1 2 3\n", "en0"); got.OK {
		t.Errorf("got %+v without a header", got)
	}

	if got := netstatCounters("Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes\nen0 1500 <Link#1> a 1 2 x 4 5 6\n", "en0"); got.OK {
		t.Errorf("got %+v for text where a number should be", got)
	}
}

func TestMacTop(t *testing.T) {
	t.Parallel()

	output := "Processes: 400 total\nCPU usage: 30.00% user, 40.00% sys, 30.00% idle\nCPU usage: 3.77% user, 7.54% sys, 88.67% idle\n"
	if got, ok := topBusy(output); !ok || got < 11.32 || got > 11.34 {
		t.Errorf("got %v %v", got, ok)
	}

	for _, bad := range []string{"", "CPU usage: nothing\n", "CPU usage: 1% user, 140.00% idle\n"} {
		if got, ok := topBusy(bad); ok {
			t.Errorf("got %v for %q", got, bad)
		}
	}
}

func TestRealReaderReadsThisComputer(t *testing.T) {
	t.Parallel()

	reader := New()
	iface := reader.Default(t.Context())

	if link := reader.Link(t.Context(), iface); link.Kind == "" {
		t.Error("no kind of link, not even unknown")
	}

	if link := reader.Link(t.Context(), ""); link.Kind != record.LinkUnknown {
		t.Errorf("an interface that is not named gave %+v", link)
	}

	first := reader.Snapshot(t.Context(), iface)

	delta, err := reader.Quiet(t.Context(), iface, 1200*time.Millisecond)
	noError(t, err)

	if delta.Seconds < 1.1 {
		t.Errorf("watched for %v seconds", delta.Seconds)
	}

	if first.At.IsZero() {
		t.Error("no time in the snapshot")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := reader.Quiet(ctx, iface, time.Hour); err == nil {
		t.Error("watched through a canceled context")
	}
}

func TestRouteFindsTheInterfaceThatCarriesTheTest(t *testing.T) {
	t.Parallel()

	path := Route(t.Context(), "127.0.0.1:9")
	if path.Iface == "" || !path.Loopback || !path.Private {
		t.Errorf("a server on this computer gave %+v", path)
	}

	if path := Route(t.Context(), "localhost:9"); !path.Loopback || !path.Private {
		t.Errorf("a name that leads to this computer gave %+v", path)
	}

	for _, remote := range []string{"", "no port", "127.0.0.1"} {
		if path := Route(t.Context(), remote); path.Iface != "" {
			t.Errorf("%q gave the interface %q", remote, path.Iface)
		}
	}

	if name, _ := interfaceOf(netip.MustParseAddr("192.0.2.123")); name != "" {
		t.Errorf("an address that no interface has gave %q", name)
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
