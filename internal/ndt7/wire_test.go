package ndt7_test

import (
	"runtime"
	"testing"

	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
)

func TestWireIsTheCountOfTheSystem(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{})
	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 2}
	meter := ndt7.NewMeter()

	for name, run := range map[string]func() (ndt7.Result, error){
		"download": func() (ndt7.Result, error) { return meter.Download(t.Context(), target.Download, options) },
		"upload":   func() (ndt7.Result, error) { return meter.Upload(t.Context(), target.Upload, options) },
	} {
		result, err := run()
		noError(t, err)

		if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
			is(t, name+" without a count", result.Wire(), int64(record.Unknown))

			continue
		}

		// The system also counts what arrived and was still in its buffers, unread, when the test stopped.
		unread := int64(options.Connections) * 8 << 20
		if result.Wire() < result.Moved || result.Wire() > result.Moved*12/10+unread {
			t.Errorf("%s: the system counted %d for %d of payload", name, result.Wire(), result.Moved)
		}
	}
}

func TestWireIsUnknownWhenOneConnectionNeverCame(t *testing.T) {
	t.Parallel()

	known := ndt7.Result{Bytes: 1, WireRx: 90, WireTx: 10}
	unknown := ndt7.Result{Bytes: 1, WireRx: record.Unknown, WireTx: record.Unknown}

	is(t, "both known", ndt7.Combine([]ndt7.Result{known, known}).Wire(), int64(200))
	is(t, "one unknown", ndt7.Combine([]ndt7.Result{known, unknown}).Wire(), int64(record.Unknown))
}

func TestTheAddressOfTheConnectionThatWasMadeIsSaid(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{})

	result, err := ndt7.NewMeter().Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1})
	noError(t, err)
	is(t, "a server on this computer is private", result.Private, true)
}

func TestReceivedAndSentAreNotExchanged(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no count on this system")
	}

	_, target := startServer(t, ndt7.ServerConfig{})
	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1}
	meter := ndt7.NewMeter()

	down, err := meter.Download(t.Context(), target.Download, options)
	noError(t, err)

	if down.WireRx < 10*down.WireTx {
		t.Errorf("a download received %d and sent %d", down.WireRx, down.WireTx)
	}

	upload, err := meter.Upload(t.Context(), target.Upload, options)
	noError(t, err)

	if upload.WireTx < 10*upload.WireRx {
		t.Errorf("an upload sent %d and received %d", upload.WireTx, upload.WireRx)
	}
}
