package ndt7

import (
	"context"
	"fmt"
	"net"
	"sync"
	"syscall"

	"github.com/umpty/slowproof/internal/record"
)

type wireKey struct{}

// wire adds up what the system says the connections of one direction sent and received, resent packets included.
type wire struct {
	mutex sync.Mutex
	bytes int64
	read  bool
}

func (counter *wire) add(bytes int64) {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	counter.bytes += bytes
	counter.read = true
}

func (counter *wire) get() (bytes int64, read bool) {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()

	return counter.bytes, counter.read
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
		if bytes, ok := wireOf(conn.Conn); ok {
			conn.counter.add(bytes)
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

	return &counted{Conn: conn, counter: counter}, nil
}

func wireOf(conn net.Conn) (int64, bool) {
	holder, ok := conn.(syscall.Conn)
	if !ok {
		return 0, false
	}

	raw, err := holder.SyscallConn()
	if err != nil {
		return 0, false
	}

	var (
		bytes int64
		found bool
	)

	if err := raw.Control(func(fd uintptr) { bytes, found = readWire(int(fd)) }); err != nil {
		return 0, false
	}

	return bytes, found
}

func unknownWire(counter *wire) int64 {
	if bytes, read := counter.get(); read {
		return bytes
	}

	return record.Unknown
}
