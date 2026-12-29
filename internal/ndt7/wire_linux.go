package ndt7

import "golang.org/x/sys/unix"

func readWire(fd int) (rx, tx int64, found bool) {
	info, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
	if err != nil {
		return 0, 0, false
	}

	if info.Data_segs_out > 0 && info.Bytes_sent == 0 || info.Data_segs_in > 0 && info.Bytes_received == 0 {
		return 0, 0, false
	}

	return total(info.Bytes_received, uint64(info.Segs_in)), total(info.Bytes_sent, uint64(info.Segs_out)), true
}
