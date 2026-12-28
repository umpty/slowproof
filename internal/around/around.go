// Package around reads what is around a measurement: the kind and speed of the link, the load of the processor
// and the traffic of other programs. A part that cannot be read is said to be unknown, never guessed.
package around

import (
	"context"
	"math"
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

// Reader reads the computer it runs on.
type Reader interface {
	// Link says what kind of link the default route runs over, and how fast.
	Link(ctx context.Context) Link
	// Snapshot reads the counters and the processor now.
	Snapshot(ctx context.Context) Snapshot
	// Quiet watches the computer for the window and says what happened in it.
	Quiet(ctx context.Context, window time.Duration) (Delta, error)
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

func quiet(ctx context.Context, reader Reader, window time.Duration) (Delta, error) {
	first := reader.Snapshot(ctx)

	if err := Wait(ctx, window); err != nil {
		return Delta{}, err
	}

	return Between(first, reader.Snapshot(ctx)), nil
}
