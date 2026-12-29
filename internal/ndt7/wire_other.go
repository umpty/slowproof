//go:build !linux && !darwin

package ndt7

func readWire(int) (int64, bool) {
	return 0, false
}
