//go:build linux || darwin

package ndt7

import "testing"

func TestEveryPacketAddsItsHeaders(t *testing.T) {
	t.Parallel()

	if got := total(1000, 10); got != 1000+10*66 {
		t.Errorf("got %d", got)
	}
}
