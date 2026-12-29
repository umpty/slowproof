//go:build !linux && !darwin

package ndt7

func readWire(int) (rx, tx int64, found bool) {
	return 0, 0, false
}
