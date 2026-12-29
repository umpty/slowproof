package ndt7

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sync/errgroup"

	"github.com/umpty/slowproof/internal/record"
)

const (
	dialTimeout    = 10 * time.Second
	closeGrace     = 4 * time.Second
	rttTries       = 3
	rttTimeout     = 5 * time.Second
	microsPerSec   = 1_000_000
	bitsPerByte    = 8
	maxConnections = 8
	pollEvery      = 20 * time.Millisecond
)

// Options bound one direction of one test.
type Options struct {
	Seconds     int
	MaxBytes    int64
	Connections int
}

// Result is what one direction of a test saw.
type Result struct {
	// Bytes is the payload that the receiving side counted.
	Bytes int64
	// Bps is the sum of the speeds of the connections.
	Bps int64
	// Moved is what was sent or received at this side, which is what the data limit counts.
	Moved int64
	// WireRx and WireTx are what the system counted that the connections of the test received and sent, resent packets
	// and headers included. They are record.Unknown when the system does not say.
	WireRx, WireTx int64
	// Private says that a connection of the test went to this computer or to a private network.
	Private bool
	Elapsed time.Duration
}

// Meter runs the tests of the client.
type Meter struct {
	client *http.Client
}

// NewMeter returns a meter that does not use a proxy of the environment: the test has to measure the line itself.
func NewMeter() *Meter {
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         dialCounted,
		TLSHandshakeTimeout: dialTimeout,
		MaxIdleConns:        1,
		DisableKeepAlives:   true,
	}

	return &Meter{client: &http.Client{Transport: transport}}
}

// RTT is the shortest time of a few TCP connections to the server. Nothing is sent over them.
func (meter *Meter) RTT(ctx context.Context, raw string) (time.Duration, error) {
	return meter.connectTime(ctx, raw, time.Since)
}

func (*Meter) connectTime(ctx context.Context, raw string, since func(time.Time) time.Duration) (time.Duration, error) {
	address, err := CheckAddress(raw)
	if err != nil {
		return 0, err
	}

	var (
		shortest time.Duration
		reached  bool
		last     error
	)

	for range rttTries {
		started := time.Now()
		dialer := net.Dialer{Timeout: rttTimeout}

		conn, err := dialer.DialContext(ctx, "tcp", hostPort(address))
		if err != nil {
			last = err

			continue
		}

		took := since(started)

		if err := conn.Close(); err != nil {
			last = err

			continue
		}

		if !reached || took < shortest {
			shortest, reached = took, true
		}
	}

	if !reached {
		return 0, fmt.Errorf("connecting to %s: %w", address.Hostname(), last)
	}

	return shortest, nil
}

type phase func(ctx context.Context, address string, options Options) (Result, error)

// Download measures the speed from the server to this computer.
func (meter *Meter) Download(ctx context.Context, address string, options Options) (Result, error) {
	return parallel(ctx, address, options, meter.downloadOne)
}

// Upload measures the speed from this computer to the server.
func (meter *Meter) Upload(ctx context.Context, address string, options Options) (Result, error) {
	return parallel(ctx, address, options, meter.uploadOne)
}

func parallel(ctx context.Context, address string, options Options, one phase) (Result, error) {
	if _, err := CheckAddress(address); err != nil {
		return Result{}, err
	}

	count := min(max(options.Connections, 1), maxConnections)
	results := make([]Result, count)

	group, groupCtx := errgroup.WithContext(ctx)
	for index := range count {
		group.Go(func() error {
			result, err := one(groupCtx, address, options)
			results[index] = result

			return err
		})
	}

	err := group.Wait()
	if err != nil {
		err = fmt.Errorf("testing: %w", err)
	}

	return Combine(results), err
}

// Combine makes one result of the connections of one direction. The speed is all the bytes divided by the one time
// from the first start to the last end: connections that stop early must not leave their share of the line to the
// others and be counted again.
func Combine(results []Result) Result {
	total := Result{}

	for _, result := range results {
		total.WireRx = addWire(total.WireRx, result.WireRx)
		total.WireTx = addWire(total.WireTx, result.WireTx)
		total.Private = total.Private || result.Private
		total.Bytes += result.Bytes
		total.Moved += result.Moved
		total.Elapsed = max(total.Elapsed, result.Elapsed)
	}

	if total.Elapsed > 0 {
		total.Bps = int64(float64(total.Bytes) * bitsPerByte * float64(time.Second) / float64(total.Elapsed))
	}

	return total
}

// Wire is what the system counted for the connections, both ways, or record.Unknown.
func (result Result) Wire() int64 {
	if result.WireRx <= 0 || result.WireTx <= 0 {
		return record.Unknown
	}

	return result.WireRx + result.WireTx
}

func addWire(sum, wire int64) int64 {
	if sum < 0 || wire < 0 {
		return record.Unknown
	}

	return sum + wire
}

func (meter *Meter) dial(ctx context.Context, address string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	//nolint:bodyclose // the library closes the body of the answer itself
	conn, response, err := websocket.Dial(ctx, address, &websocket.DialOptions{
		HTTPClient:      meter.client,
		Subprotocols:    []string{Subprotocol},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return nil, classifyDial(err, response)
	}

	if conn.Subprotocol() != Subprotocol {
		closeNow(conn)

		return nil, fmt.Errorf("%w: no ndt7 subprotocol", ErrProtocol)
	}

	conn.SetReadLimit(maxMessage)

	return conn, nil
}

func classifyDial(err error, response *http.Response) error {
	if response != nil {
		switch response.StatusCode {
		case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusForbidden, http.StatusUnauthorized:
			return fmt.Errorf("%w: status %d", ErrRefused, response.StatusCode)
		default:
			return fmt.Errorf("%w: status %d", ErrProtocol, response.StatusCode)
		}
	}

	return fmt.Errorf("connecting: %w", err)
}

func (meter *Meter) downloadOne(ctx context.Context, address string, options Options) (Result, error) {
	ctx, counter := withWire(ctx)

	conn, err := meter.dial(ctx, address)
	if err != nil {
		return Result{WireRx: record.Unknown, WireTx: record.Unknown}, err
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(options.Seconds)*time.Second+closeGrace)
	defer cancel()

	started := time.Now()
	received, err := receive(ctx, conn, time.Duration(options.Seconds)*time.Second, options.MaxBytes, started)
	elapsed := time.Since(started)

	if err != nil {
		closeNow(conn)

		return finish(received, elapsed, received, counter), err
	}

	closeQuietly(conn)

	return finish(received, elapsed, received, counter), nil
}

// receive reads until the time or the byte limit is reached. A server that ends the test with a normal close after
// it sent something has ended it early, which is not a failure.
func receive(ctx context.Context, conn *websocket.Conn, limit time.Duration, maxBytes int64, started time.Time) (int64, error) {
	var received int64

	for time.Since(started) < limit && received < maxBytes {
		kind, reader, err := conn.Reader(ctx)
		if err == nil {
			var size int64

			size, err = io.Copy(io.Discard, reader)
			if kind == websocket.MessageBinary {
				received += size
			}
		}

		if err != nil {
			if websocket.CloseStatus(err) == websocket.StatusNormalClosure && received > 0 {
				return received, nil
			}

			return received, fmt.Errorf("receiving: %w", err)
		}
	}

	return received, nil
}

// closeQuietly ends the connection after the measurement is complete.
func closeQuietly(conn *websocket.Conn) {
	//nolint:errcheck,gosec // the numbers are final, how the other side takes the close does not change them
	conn.Close(websocket.StatusNormalClosure, "")
}

func closeNow(conn *websocket.Conn) {
	//nolint:errcheck,gosec // the connection is already broken, there is nothing more to learn from closing it
	conn.CloseNow()
}

func finish(bytes int64, elapsed time.Duration, moved int64, counter *wire) Result {
	result := Result{Bytes: bytes, Elapsed: elapsed, Moved: moved}
	counter.fill(&result)

	if elapsed > 0 {
		result.Bps = int64(float64(bytes) * bitsPerByte * float64(time.Second) / float64(elapsed))
	}

	return result
}

// lastReport is the latest measurement that the server sent during an upload.
type lastReport struct {
	mutex sync.Mutex
	info  AppInfo
	seen  bool
}

func (report *lastReport) set(info AppInfo) {
	report.mutex.Lock()
	defer report.mutex.Unlock()

	report.info, report.seen = info, true
}

func (report *lastReport) get() (AppInfo, bool) {
	report.mutex.Lock()
	defer report.mutex.Unlock()

	return report.info, report.seen
}

// waitFor waits until the server has counted what was sent, so that a short test is not cut off before its first report.
func (report *lastReport) waitFor(ctx context.Context, bytes int64) {
	deadline := time.Now().Add(closeGrace)

	for time.Now().Before(deadline) {
		if info, seen := report.get(); seen && info.NumBytes >= bytes {
			return
		}

		if Wait(ctx, pollEvery) != nil {
			return
		}
	}
}

func (meter *Meter) uploadOne(ctx context.Context, address string, options Options) (Result, error) {
	ctx, counter := withWire(ctx)

	conn, err := meter.dial(ctx, address)
	if err != nil {
		return Result{WireRx: record.Unknown, WireTx: record.Unknown}, err
	}

	ctx, cancel := context.WithTimeout(ctx, time.Duration(options.Seconds)*time.Second+2*closeGrace)
	defer cancel()

	var report lastReport

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		return listen(groupCtx, conn, &report)
	})

	started := time.Now()
	written, sendErr := send(groupCtx, conn, time.Duration(options.Seconds)*time.Second, options.MaxBytes, started)

	if sendErr == nil {
		report.waitFor(groupCtx, written)
	}

	closeQuietly(conn)
	//nolint:errcheck,gosec // the listener always ends with an error, because the connection is closed under it
	group.Wait()

	info, seen := report.get()

	switch {
	case !seen && sendErr != nil:
		return finish(0, time.Since(started), written, counter), fmt.Errorf("sending: %w", sendErr)
	case !seen:
		return finish(0, time.Since(started), written, counter), fmt.Errorf("%w: it reported nothing during the upload", ErrProtocol)
	default:
		return finish(info.NumBytes, time.Duration(info.ElapsedTime)*time.Second/microsPerSec, written, counter), nil
	}
}

// send writes until the time or the byte limit is reached and says how much was written.
func send(ctx context.Context, conn *websocket.Conn, limit time.Duration, maxBytes int64, started time.Time) (int64, error) {
	buffer := make([]byte, lastMessage)
	if _, err := rand.Read(buffer); err != nil {
		return 0, fmt.Errorf("making the data to send: %w", err)
	}

	var written int64

	size := firstMessage

	for time.Since(started) < limit && written < maxBytes {
		if err := conn.Write(ctx, websocket.MessageBinary, buffer[:size]); err != nil {
			return written, fmt.Errorf("writing: %w", err)
		}

		written += int64(size)

		if written >= int64(size)*scaleAfter && size < lastMessage {
			size *= 2
		}
	}

	return written, nil
}

func listen(ctx context.Context, conn *websocket.Conn, report *lastReport) error {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("listening: %w", err)
		}

		if kind != websocket.MessageText {
			continue
		}

		var measurement Measurement
		if json.Unmarshal(data, &measurement) != nil {
			continue
		}

		if info, ok := measurement.Counted(); ok {
			report.set(info)
		}
	}
}

// Reason names why a test failed, in the words of the database.
func Reason(err error) string {
	if err == nil {
		return ""
	}

	if reason, found := protocolReason(err); found {
		return reason
	}

	return networkReason(err)
}

func networkReason(err error) string {
	var (
		certError *tls.CertificateVerificationError
		dnsError  *net.DNSError
		netError  net.Error
		opError   *net.OpError
	)

	switch {
	case errors.As(err, &certError):
		return record.ReasonProtocol
	case errors.As(err, &dnsError):
		return record.ReasonDNS
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return record.ReasonTimeout
	case errors.As(err, &netError) && netError.Timeout():
		return record.ReasonTimeout
	case errors.Is(err, context.Canceled):
		return record.ReasonInterrupted
	case errors.As(err, &opError) && opError.Op == "dial":
		return record.ReasonConnect
	default:
		return record.ReasonAborted
	}
}

func protocolReason(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrRefused):
		return record.ReasonRefused, true
	case errors.Is(err, ErrProtocol), errors.Is(err, ErrAddress):
		return record.ReasonProtocol, true
	default:
		return "", false
	}
}

// Wait waits for the duration or until the context ends.
func Wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("waiting: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
