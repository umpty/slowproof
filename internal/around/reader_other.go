//go:build !linux && !darwin

package around

import (
	"context"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

type otherReader struct{}

// New returns the reader of this computer. On this system nothing around a measurement can be read.
func New() Reader { //nolint:ireturn // each system has its own reader behind one interface
	return otherReader{}
}

func (otherReader) Link(_ context.Context, _ string) Link {
	return Link{Kind: record.LinkUnknown}
}

func (otherReader) Default(_ context.Context) string {
	return ""
}

func (otherReader) Snapshot(_ context.Context, _ string) Snapshot {
	return Snapshot{At: time.Now()}
}

func (reader otherReader) Quiet(ctx context.Context, iface string, window time.Duration) (Delta, error) {
	return quiet(ctx, reader, iface, window)
}
