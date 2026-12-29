package around

import (
	"bytes"
	"context"
	"os/exec"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

const (
	commandTimeout = 10 * time.Second
	outputLimit    = 1 << 20
)

type macReader struct{}

// New returns the reader of this computer.
func New() Reader { //nolint:ireturn // each system has its own reader behind one interface
	return macReader{}
}

func run(ctx context.Context, program string, arguments ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	command := exec.CommandContext(ctx, program, arguments...) //nolint:gosec // the programs are fixed paths of the system
	command.Env = []string{"LC_ALL=C"}

	var output bytes.Buffer

	command.Stdout = &limited{buffer: &output}

	if err := command.Run(); err != nil {
		return "", false
	}

	return output.String(), true
}

type limited struct {
	buffer *bytes.Buffer
}

func (writer *limited) Write(data []byte) (int, error) {
	if writer.buffer.Len()+len(data) <= outputLimit {
		writer.buffer.Write(data)
	}

	return len(data), nil
}

func (macReader) Default(ctx context.Context) string {
	output, ok := run(ctx, "/sbin/route", "-n", "get", "default")
	if !ok {
		return ""
	}

	name, _ := routeInterface(output)

	return name
}

func (macReader) Link(ctx context.Context, device string) Link {
	if !validName(device) {
		return Link{Kind: record.LinkUnknown}
	}

	ports, _ := run(ctx, "/usr/sbin/networksetup", "-listallhardwareports")
	port := hardwarePort(ports, device)
	link := Link{Kind: macLinkKind(device, port)}

	if link.Kind == record.LinkEthernet {
		if output, ok := run(ctx, "/sbin/ifconfig", device); ok {
			link.Mbit = mediaMbit(output)
		}
	}

	return link
}

func (macReader) Snapshot(ctx context.Context, device string) Snapshot {
	var snapshot Snapshot

	if validName(device) {
		if output, ok := run(ctx, "/usr/sbin/netstat", "-ib"); ok {
			snapshot.Counters = netstatCounters(output, device)
		}
	}

	snapshot.At = time.Now()

	return snapshot
}

func (reader macReader) Quiet(ctx context.Context, device string, window time.Duration) (Delta, error) {
	type busy struct {
		percent float64
		ok      bool
	}

	result := make(chan busy, 1)

	go func() {
		output, ok := run(ctx, "/usr/bin/top", "-l", "2", "-s", "1", "-n", "0")
		share, found := topBusy(output)
		result <- busy{share, ok && found}
	}()

	delta, err := quiet(ctx, reader, device, window)
	if err != nil {
		return delta, err
	}

	if reading := <-result; reading.ok {
		delta.CPU = reading.percent
	}

	return delta, nil
}
