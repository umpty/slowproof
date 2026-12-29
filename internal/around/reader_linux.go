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

func (reader linuxReader) Link(_ context.Context, iface string) Link {
	if iface == "" {
		return Link{Kind: record.LinkUnknown}
	}

	return reader.files.link(iface)
}

func (reader linuxReader) Default(_ context.Context) string {
	name, _ := reader.files.defaultInterface()

	return name
}

func (reader linuxReader) Snapshot(_ context.Context, iface string) Snapshot {
	snapshot := Snapshot{At: time.Now(), CPU: reader.files.ticks()}

	if validName(iface) {
		snapshot.Counters = reader.files.counters(iface)
	}

	return snapshot
}

func (reader linuxReader) Quiet(ctx context.Context, iface string, window time.Duration) (Delta, error) {
	return quiet(ctx, reader, iface, window)
}
