// Package around reads what is around a measurement: the kind and speed of the link, the load of the processor
// and the traffic of other programs. A part that cannot be read is said to be unknown, never guessed.
package around

import (
	"context"
	"math"
	"net"
	"net/netip"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

// Link is the kind and the speed of the link that carries the default route.
type Link struct {
	Kind record.Link
	Mbit int
}

// Counters are the bytes that went through the interface of the default route since it came up.
type Counters struct {
	Rx uint64
	Tx uint64
	OK bool
}

// Ticks are the time the processors were busy and the time that passed, in the unit of the system.
type Ticks struct {
	Busy  uint64
	Total uint64
	OK    bool
}

// Snapshot is one reading of the counters and the processor.
type Snapshot struct {
	At       time.Time
	Counters Counters
	CPU      Ticks
}

// Delta is what happened between two snapshots. Numbers that could not be read are record.Unknown.
type Delta struct {
	Seconds float64
	RxBytes int64
	TxBytes int64
	CPU     float64
}

// Reader reads the computer it runs on. The interface is the one that carries the connection to the test server,
// which Route finds, not the one of the default route: a VPN leaves the default route alone and still carries the test.
type Reader interface {
	// Link says what kind of link an interface is, and how fast.
	Link(ctx context.Context, iface string) Link
	// Default names the interface of the default route, for when no test server is known.
	Default(ctx context.Context) string
	// Snapshot reads the counters of an interface and the processor now.
	Snapshot(ctx context.Context, iface string) Snapshot
	// Quiet watches the computer for the window and says what happened in it.
	Quiet(ctx context.Context, iface string, window time.Duration) (Delta, error)
}

const percent = 100.0

// Between says what happened from one snapshot to a later one.
func Between(first, second Snapshot) Delta {
	delta := Delta{
		Seconds: second.At.Sub(first.At).Seconds(),
		RxBytes: record.Unknown,
		TxBytes: record.Unknown,
		CPU:     record.Unknown,
	}

	if first.Counters.OK && second.Counters.OK && second.Counters.Rx >= first.Counters.Rx && second.Counters.Tx >= first.Counters.Tx {
		delta.RxBytes = clamp(second.Counters.Rx - first.Counters.Rx)
		delta.TxBytes = clamp(second.Counters.Tx - first.Counters.Tx)
	}

	if first.CPU.OK && second.CPU.OK && second.CPU.Total > first.CPU.Total && second.CPU.Busy >= first.CPU.Busy {
		delta.CPU = percent * float64(second.CPU.Busy-first.CPU.Busy) / float64(second.CPU.Total-first.CPU.Total)
	}

	return delta
}

func clamp(value uint64) int64 {
	return int64(min(value, math.MaxInt64))
}

// Wait waits for the duration or until the context ends.
func Wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller reports why it stopped
	case <-timer.C:
		return nil
	}
}

func quiet(ctx context.Context, reader Reader, iface string, window time.Duration) (Delta, error) {
	first := reader.Snapshot(ctx, iface)

	if err := Wait(ctx, window); err != nil {
		return Delta{}, err
	}

	return Between(first, reader.Snapshot(ctx, iface)), nil
}

// Path is the way to a test server: the interface that carries it, and whether the address the name of the server
// leads to is this computer or a private network, which would measure the home network and not the line.
type Path struct {
	Iface    string
	Loopback bool
	Private  bool
}

// Route finds the way to host:port. It asks the system which way it would send, by connecting a socket without
// sending anything, so a route of a VPN with its own table or with half routes is seen. The address is the one the
// name leads to, found at every call; when any of them is private the path is. The interface is empty when the way is not known.
func Route(ctx context.Context, remote string) Path {
	host, port, err := net.SplitHostPort(remote)
	if err != nil {
		return Path{}
	}

	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return Path{}
	}

	var path Path

	for _, address := range addresses {
		path.Private = path.Private || Local(address)
	}

	for _, address := range addresses {
		conn, err := (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(address.String(), port))
		if err != nil {
			continue
		}

		local, parseErr := netip.ParseAddrPort(conn.LocalAddr().String())
		closeErr := conn.Close()

		if parseErr != nil || closeErr != nil {
			continue
		}

		if found, isLoopback := interfaceOf(local.Addr()); found != "" {
			path.Iface, path.Loopback = found, isLoopback

			return path
		}
	}

	return path
}

// Local says whether an address is this computer or in a private network.
func Local(address netip.Addr) bool {
	return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast()
}

func interfaceOf(local netip.Addr) (name string, loopback bool) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "", false
	}

	for index := range interfaces {
		addresses, err := interfaces[index].Addrs()
		if err != nil {
			continue
		}

		for _, candidate := range addresses {
			prefix, err := netip.ParsePrefix(candidate.String())
			if err == nil && prefix.Addr().WithZone("") == local.WithZone("") {
				return interfaces[index].Name, interfaces[index].Flags&net.FlagLoopback != 0
			}
		}
	}

	return "", false
}
