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
