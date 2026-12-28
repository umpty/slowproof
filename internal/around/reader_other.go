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

func (otherReader) Link(_ context.Context) Link {
	return Link{Kind: record.LinkUnknown}
}

func (otherReader) Snapshot(_ context.Context) Snapshot {
	return Snapshot{At: time.Now()}
}

func (reader otherReader) Quiet(ctx context.Context, window time.Duration) (Delta, error) {
	return quiet(ctx, reader, window)
}
