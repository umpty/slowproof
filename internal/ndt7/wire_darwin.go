package ndt7

import "golang.org/x/sys/unix"

func readWire(fd int) (rx, tx int64, found bool) {
	info, err := unix.GetsockoptTCPConnectionInfo(fd, unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
	if err != nil {
		return 0, 0, false
	}

	return total(info.Rxbytes, info.Rxpackets), total(info.Txbytes, info.Txpackets), true
}
