//go:build linux || darwin

package ndt7

// packetBytes is what the headers of one packet add on the wire: Ethernet, IP and TCP with its usual options.
const packetBytes = 66

func total(bytes, packets uint64) int64 {
	return clampInt(bytes) + clampInt(packets)*packetBytes
}

func clampInt(value uint64) int64 {
	const most = 1 << 60

	return int64(min(value, most))
}
