package ndt7

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"syscall"

	"github.com/umpty/slowproof/internal/record"
)

type wireKey struct{}

// wire adds up what the system says the connections of one test received and sent, resent packets included, and
// whether any of them went to a private address.
type wire struct {
	mutex sync.Mutex
	seen  wireCount
}

type wireCount struct {
	rx, tx  int64
	read    bool
	private bool
}

func (counter *wire) add(rx, tx int64) {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	counter.seen.rx += rx
	counter.seen.tx += tx
	counter.seen.read = true
}

func (counter *wire) markPrivate() {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	counter.seen.private = true
}

func (counter *wire) get() wireCount {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	return counter.seen
}

func withWire(ctx context.Context) (context.Context, *wire) {
	counter := &wire{}

	return context.WithValue(ctx, wireKey{}, counter), counter
}

// counted reads the count of the system for its connection just before it is closed.
type counted struct {
	net.Conn

	counter *wire
	once    sync.Once
}

func (conn *counted) Close() error {
	conn.once.Do(func() {
		if rx, tx, ok := wireOf(conn.Conn); ok {
			conn.counter.add(rx, tx)
		}
	})

	if err := conn.Conn.Close(); err != nil {
		return fmt.Errorf("closing: %w", err)
	}

	return nil
}

func dialCounted(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, network, address)
	if err != nil {
		return nil, fmt.Errorf("dialing: %w", err)
	}

	counter, ok := ctx.Value(wireKey{}).(*wire)
	if !ok {
		return conn, nil
	}

	if remote, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil && local(remote.Addr()) {
		counter.markPrivate()
	}

	return &counted{Conn: conn, counter: counter}, nil
}

// local says whether an address is this computer or in a private network.
func local(address netip.Addr) bool {
	return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast()
}

func wireOf(conn net.Conn) (rx, tx int64, found bool) {
	holder, ok := conn.(syscall.Conn)
	if !ok {
		return 0, 0, false
	}

	raw, err := holder.SyscallConn()
	if err != nil {
		return 0, 0, false
	}

	if err := raw.Control(func(fd uintptr) { rx, tx, found = readWire(int(fd)) }); err != nil {
		return 0, 0, false
	}

	return rx, tx, found
}

// fill writes what the connections counted into a result. Counts that the system did not give are record.Unknown.
func (counter *wire) fill(result *Result) {
	seen := counter.get()

	result.WireRx, result.WireTx, result.Private = record.Unknown, record.Unknown, seen.private
	if seen.read {
		result.WireRx, result.WireTx = seen.rx, seen.tx
	}
}
