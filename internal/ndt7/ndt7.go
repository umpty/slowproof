// Package ndt7 speaks the ndt7 test protocol: a client that measures one direction at a time and a small server for
// the user's own use. The protocol is the one of M-Lab, so the client also works against their servers.
package ndt7

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// What the protocol fixes.
const (
	Subprotocol  = "net.measurementlab.ndt.v7"
	DownloadPath = "/ndt/v7/download"
	UploadPath   = "/ndt/v7/upload"
	TokenParam   = "access_token"
	maxMessage   = 1 << 24
	firstMessage = 1 << 13
	lastMessage  = 1 << 20
	scaleAfter   = 16
	sendEvery    = 100 * time.Millisecond
)

// Errors a caller tells apart.
var (
	ErrRefused  = errors.New("the server refused the test")
	ErrProtocol = errors.New("the server did not speak ndt7")
	ErrAddress  = errors.New("the address is not one a test may use")
)

// Measurement is the part of a measurement message that the program reads. The server sends more.
type Measurement struct {
	AppInfo *AppInfo `json:"AppInfo,omitempty"`
	TCPInfo *TCPInfo `json:"TCPInfo,omitempty"`
}

// TCPInfo is what the kernel of the sender saw. The server of M-Lab sends this and no AppInfo.
type TCPInfo struct {
	BytesReceived int64 `json:"BytesReceived"`
	ElapsedTime   int64 `json:"ElapsedTime"`
}

// Counted is what the sender of a measurement says it received and in how many microseconds. AppInfo comes first
// because it counts the payload; the server of M-Lab sends only TCPInfo.
func (measurement *Measurement) Counted() (info AppInfo, ok bool) {
	switch {
	case measurement.AppInfo != nil && measurement.AppInfo.ElapsedTime > 0:
		return *measurement.AppInfo, true
	case measurement.TCPInfo != nil && measurement.TCPInfo.ElapsedTime > 0:
		return AppInfo{ElapsedTime: measurement.TCPInfo.ElapsedTime, NumBytes: measurement.TCPInfo.BytesReceived}, true
	default:
		return AppInfo{}, false
	}
}

// AppInfo is what the application layer of the sender saw: microseconds since the start, and bytes.
type AppInfo struct {
	ElapsedTime int64 `json:"ElapsedTime"`
	NumBytes    int64 `json:"NumBytes"`
}

// CheckAddress accepts the address of a test server. A connection that is not encrypted is only for the computer itself
// and for private networks, because it would carry the access token in the clear.
func CheckAddress(raw string) (*url.URL, error) {
	address, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAddress, err) //nolint:errorlint // the parse error would show the address
	}

	switch {
	case address.User != nil:
		return nil, fmt.Errorf("%w: it holds a user name", ErrAddress)
	case address.Hostname() == "":
		return nil, fmt.Errorf("%w: it has no host", ErrAddress)
	case address.Scheme == "wss":
		return address, nil
	case address.Scheme == "ws" && localHost(address.Hostname()):
		return address, nil
	case address.Scheme == "ws":
		return nil, fmt.Errorf("%w: ws:// is only for this computer and private networks, use wss://", ErrAddress)
	default:
		return nil, fmt.Errorf("%w: the scheme must be wss:// (or ws:// on this computer)", ErrAddress)
	}
}

// Loopback says whether a host name or address is this computer.
func Loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	address, err := netip.ParseAddr(host)

	return err == nil && address.IsLoopback()
}

// Private says whether a host written as an address is in a private network.
func Private(host string) bool {
	address, err := netip.ParseAddr(host)

	return err == nil && (address.IsPrivate() || address.IsLinkLocalUnicast())
}

func localHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	address, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}

	return address.IsLoopback() || address.IsPrivate()
}

// Target is where one test runs. The addresses can hold a token, so they are never printed.
type Target struct {
	Download string
	Upload   string
}

// Host is the name of the server, without anything that could be secret.
func (target Target) Host() string {
	address, err := url.Parse(target.Download)
	if err != nil {
		return ""
	}

	return address.Hostname()
}

// HostPort is the host and port of the server, with the port of the scheme when the address names none.
func (target Target) HostPort() string {
	address, err := url.Parse(target.Download)
	if err != nil {
		return ""
	}

	return hostPort(address)
}

// WithPath builds the two addresses of a server from its base address and an optional token.
func WithPath(base, token string) (Target, error) {
	address, err := CheckAddress(base)
	if err != nil {
		return Target{}, err
	}

	build := func(path string) string {
		copied := *address
		copied.Path = strings.TrimSuffix(address.Path, "/") + path

		if token != "" {
			query := copied.Query()
			query.Set(TokenParam, token)
			copied.RawQuery = query.Encode()
		}

		return copied.String()
	}

	return Target{Download: build(DownloadPath), Upload: build(UploadPath)}, nil
}

func hostPort(address *url.URL) string {
	port := address.Port()
	if port == "" {
		port = "443"
		if address.Scheme == "ws" {
			port = "80"
		}
	}

	return net.JoinHostPort(address.Hostname(), port)
}
