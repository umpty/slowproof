package ndt7

import (
	"net"
	"testing"
	"time"
)

func TestANearServerOnACoarseClockIsStillReached(t *testing.T) {
	t.Parallel()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	rtt, err := (&Meter{}).connectTime(t.Context(), "ws://"+listener.Addr().String(), func(time.Time) time.Duration { return 0 })
	if err != nil || rtt != 0 {
		t.Errorf("got %v, %v", rtt, err)
	}
}
