package around

import (
	"context"
	"os"
	"time"

	"github.com/umpty/slowproof/internal/record"
)

type linuxReader struct {
	files procfs
}

// New returns the reader of this computer.
func New() Reader { //nolint:ireturn // each system has its own reader behind one interface
	return linuxReader{files: procfs{root: os.DirFS("/")}}
}

func (reader linuxReader) Link(_ context.Context) Link {
	name, found := reader.files.defaultInterface()
	if !found {
		return Link{Kind: record.LinkUnknown}
	}

	return reader.files.link(name)
}

func (reader linuxReader) Snapshot(_ context.Context) Snapshot {
	snapshot := Snapshot{At: time.Now(), CPU: reader.files.ticks()}

	if name, found := reader.files.defaultInterface(); found && validName(name) {
		snapshot.Counters = reader.files.counters(name)
	}

	return snapshot
}

func (reader linuxReader) Quiet(ctx context.Context, window time.Duration) (Delta, error) {
	return quiet(ctx, reader, window)
}
