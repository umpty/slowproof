package ndt7

import "golang.org/x/sys/unix"

func readWire(fd int) (int64, bool) {
	info, err := unix.GetsockoptTCPConnectionInfo(fd, unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
	if err != nil {
		return 0, false
	}

	return total(info.Rxbytes+info.Txbytes, info.Rxpackets+info.Txpackets), true
}
