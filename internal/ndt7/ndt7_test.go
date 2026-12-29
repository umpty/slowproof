package ndt7_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/umpty/slowproof/internal/ndt7"
	"github.com/umpty/slowproof/internal/record"
)

func startServer(t *testing.T, config ndt7.ServerConfig) (*httptest.Server, ndt7.Target) {
	t.Helper()

	server, err := ndt7.NewServer(config)
	noError(t, err)

	running := httptest.NewServer(server.Handler())
	t.Cleanup(running.Close)

	target, err := ndt7.WithPath("ws://"+running.Listener.Addr().String(), config.Token)
	noError(t, err)

	return running, target
}

func is[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestDownloadCountsPayload(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{})
	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1}

	down, err := ndt7.NewMeter().Download(t.Context(), target.Download, options)
	noError(t, err)
	is(t, "something arrived", down.Bytes > 0, true)
	is(t, "a speed", down.Bps > 0, true)
	is(t, "it lasted its time", down.Elapsed >= time.Second, true)
	is(t, "moved is received", down.Moved, down.Bytes)
}

func TestUploadCountsWhatTheServerSaw(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{})
	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1}

	up, err := ndt7.NewMeter().Upload(t.Context(), target.Upload, options)
	noError(t, err)
	is(t, "something arrived", up.Bytes > 0, true)
	is(t, "sent at least what arrived", up.Moved >= up.Bytes, true)

	want := float64(up.Bytes) * 8 / up.Elapsed.Seconds()
	is(t, "the speed follows from bytes and time", math.Abs(float64(up.Bps)-want) < want*0.01, true)
}

func TestSeveralConnectionsAddUp(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{MaxTests: 4})
	meter := ndt7.NewMeter()

	one, err := meter.Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1})
	noError(t, err)

	four, err := meter.Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 4})
	noError(t, err)

	if four.Bytes <= one.Bytes/2 || four.Bps <= 0 {
		t.Errorf("one connection %+v, four %+v", one, four)
	}

	up, err := meter.Upload(t.Context(), target.Upload, ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 3})
	if err != nil || up.Bps <= 0 {
		t.Errorf("got %+v, %v", up, err)
	}
}

func TestByteCapStopsATestEarly(t *testing.T) {
	t.Parallel()

	_, target := startServer(t, ndt7.ServerConfig{})
	meter := ndt7.NewMeter()
	options := ndt7.Options{Seconds: 10, MaxBytes: 5 << 20, Connections: 1}

	started := time.Now()

	down, err := meter.Download(t.Context(), target.Download, options)
	noError(t, err)

	if down.Bytes < 5<<20 || down.Bytes > 5<<20+4<<20 || time.Since(started) > 5*time.Second {
		t.Errorf("download of %d bytes took %v", down.Bytes, time.Since(started))
	}

	up, err := meter.Upload(t.Context(), target.Upload, options)
	noError(t, err)

	if up.Moved < 5<<20 || up.Moved > 5<<20+4<<20 {
		t.Errorf("upload moved %d bytes for a cap of 5 MiB", up.Moved)
	}
}

func TestServerRefusesWithoutTokenAndWhenBusy(t *testing.T) {
	t.Parallel()

	running, target := startServer(t, ndt7.ServerConfig{Token: "s3cret-token", MaxTests: 1})
	meter := ndt7.NewMeter()
	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1}

	wrong := strings.Replace(target.Download, "s3cret-token", "guess", 1)

	_, err := meter.Download(t.Context(), wrong, options)
	if !errors.Is(err, ndt7.ErrRefused) || ndt7.Reason(err) != record.ReasonRefused {
		t.Errorf("a wrong token gave %v", err)
	}

	none := "ws://" + running.Listener.Addr().String() + ndt7.DownloadPath
	if _, err = meter.Download(t.Context(), none, options); !errors.Is(err, ndt7.ErrRefused) {
		t.Errorf("no token gave %v", err)
	}

	//nolint:bodyclose // the library closes the body of the answer itself
	holder, _, err := websocket.Dial(t.Context(), target.Download, &websocket.DialOptions{Subprotocols: []string{ndt7.Subprotocol}})
	noError(t, err)

	_, _, err = holder.Read(t.Context())
	noError(t, err)

	_, busy := meter.Download(t.Context(), target.Download, options)
	if !errors.Is(busy, ndt7.ErrRefused) {
		t.Errorf("a second test at the same time gave %v", busy)
	}

	noError(t, holder.CloseNow())

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = meter.Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 20, Connections: 1}); err == nil {
			break
		}

		time.Sleep(20 * time.Millisecond)
	}

	if err != nil {
		t.Errorf("the slot was not given back: %v", err)
	}
}

func TestServerRefusesPagesOfOtherSites(t *testing.T) {
	t.Parallel()

	running, _ := startServer(t, ndt7.ServerConfig{})

	//nolint:bodyclose // the library closes the body of the answer itself
	_, response, err := websocket.Dial(t.Context(), "ws://"+running.Listener.Addr().String()+ndt7.DownloadPath, &websocket.DialOptions{
		Subprotocols: []string{ndt7.Subprotocol},
		HTTPHeader:   http.Header{"Origin": []string{"https://evil.example"}},
	})
	if err == nil {
		t.Fatal("a page of another site could start a test")
	}

	if response == nil || response.StatusCode != http.StatusForbidden {
		t.Errorf("got %v", response)
	}
}

func TestServerKnowsOnlyTwoPathsAndOneProtocol(t *testing.T) {
	t.Parallel()

	running, _ := startServer(t, ndt7.ServerConfig{})
	base := "http://" + running.Listener.Addr().String()

	for _, path := range []string{"/", "/ndt/v7/other", "/ndt/v7/download/x"} {
		response, err := http.Get(base + path) //nolint:noctx // a request to a test server
		noError(t, err)

		noError(t, response.Body.Close())

		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s gave %d", path, response.StatusCode)
		}
	}

	//nolint:bodyclose // the library closes the body of the answer itself
	conn, _, err := websocket.Dial(t.Context(), "ws://"+running.Listener.Addr().String()+ndt7.UploadPath, nil)
	noError(t, err)

	if _, _, err := conn.Read(t.Context()); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Errorf("a client without the subprotocol got %v", err)
	}
}

func hostile(t *testing.T, handler func(*websocket.Conn)) string {
	t.Helper()

	running := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{Subprotocols: []string{ndt7.Subprotocol}})
		if err != nil {
			return
		}

		handler(conn)
	}))
	t.Cleanup(running.Close)

	return "ws://" + running.Listener.Addr().String() + ndt7.DownloadPath
}

func TestClientSurvivesServersThatMisbehave(t *testing.T) {
	t.Parallel()

	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1}
	meter := ndt7.NewMeter()

	for name, handler := range map[string]func(*websocket.Conn){
		"closes at once": func(conn *websocket.Conn) {
			conn.Close(websocket.StatusInternalError, "no") //nolint:errcheck,gosec // a test server
		},
		"message larger than the limit": func(conn *websocket.Conn) {
			//nolint:errcheck,gosec // a test server
			conn.Write(context.Background(), websocket.MessageBinary, make([]byte, 32<<20))
			conn.CloseNow() //nolint:errcheck,gosec // a test server
		},
		"drops the connection": func(conn *websocket.Conn) {
			conn.CloseNow() //nolint:errcheck,gosec // a test server
		},
		"goes quiet": func(conn *websocket.Conn) {
			for range 50 {
				if conn.Write(context.Background(), websocket.MessageText, []byte(`{"AppInfo":`)) != nil {
					return
				}
			}

			time.Sleep(1500 * time.Millisecond)
			conn.CloseNow() //nolint:errcheck,gosec // a test server
		},
	} {
		address := hostile(t, handler)

		down, err := meter.Download(t.Context(), address, options)
		if err == nil || ndt7.Reason(err) == "" {
			t.Errorf("%s: got %+v, %v, and nothing said it failed", name, down, err)
		}
	}
}

func TestUploadWithoutReportsIsAFailure(t *testing.T) {
	t.Parallel()

	address := hostile(t, func(conn *websocket.Conn) {
		conn.SetReadLimit(-1)

		for {
			if _, _, err := conn.Read(context.Background()); err != nil {
				return
			}
		}
	})

	_, err := ndt7.NewMeter().Upload(t.Context(), strings.Replace(address, ndt7.DownloadPath, ndt7.UploadPath, 1),
		ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1})
	if !errors.Is(err, ndt7.ErrProtocol) {
		t.Errorf("got %v", err)
	}
}

func TestWrongSubprotocolAndPlainHTTP(t *testing.T) {
	t.Parallel()

	plain := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "hello", http.StatusOK)
	}))
	t.Cleanup(plain.Close)

	options := ndt7.Options{Seconds: 1, MaxBytes: 1 << 20, Connections: 1}
	if _, err := ndt7.NewMeter().Download(t.Context(), "ws://"+plain.Listener.Addr().String()+"/x", options); !errors.Is(err, ndt7.ErrProtocol) {
		t.Errorf("a web page gave %v", err)
	}

	other := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := websocket.Accept(writer, request, nil)
		if err == nil {
			conn.CloseNow() //nolint:errcheck,gosec // a test server
		}
	}))
	t.Cleanup(other.Close)

	if _, err := ndt7.NewMeter().Download(t.Context(), "ws://"+other.Listener.Addr().String()+"/x", options); !errors.Is(err, ndt7.ErrProtocol) {
		t.Errorf("a server of another protocol gave %v", err)
	}
}

func TestCheckAddress(t *testing.T) {
	t.Parallel()

	for address, ok := range map[string]bool{
		"wss://ndt.example.org/ndt/v7/download?access_token=x": true,
		"ws://127.0.0.1:8080":         true,
		"ws://[::1]:8080":             true,
		"ws://localhost:8080":         true,
		"ws://192.168.1.5":            true,
		"ws://10.0.0.7":               true,
		"ws://example.org":            false,
		"ws://8.8.8.8":                false,
		"ws://[2001:db8::1]":          false,
		"https://example.org":         false,
		"ftp://example.org":           false,
		"wss://user:pass@example.org": false,
		"wss://":                      false,
		"":                            false,
		"wss://exa mple.org":          false,
		"%zz":                         false,
	} {
		_, err := ndt7.CheckAddress(address)
		if (err == nil) != ok {
			t.Errorf("%q: got %v", address, err)
		}

		if err != nil && !errors.Is(err, ndt7.ErrAddress) {
			t.Errorf("%q: %v is not an address error", address, err)
		}
	}
}

func TestTargetNeverShowsItsToken(t *testing.T) {
	t.Parallel()

	target, err := ndt7.WithPath("wss://test.example.org:8443/base/", "top-secret")
	noError(t, err)

	if target.Host() != "test.example.org" {
		t.Errorf("host %q", target.Host())
	}

	if !strings.Contains(target.Download, "/base/ndt/v7/download?access_token=top-secret") {
		t.Errorf("address %q", target.Download)
	}

	if _, err = ndt7.WithPath("http://nope", ""); err == nil {
		t.Error("a bad base was accepted")
	}

	if (ndt7.Target{Download: "%zz"}).Host() != "" {
		t.Error("host of a broken address")
	}

	bare, err := ndt7.WithPath("wss://example.org", "")
	if err != nil || strings.Contains(bare.Upload, "?") {
		t.Errorf("got %v, %v", bare, err)
	}
}

func TestRTT(t *testing.T) {
	t.Parallel()

	running, _ := startServer(t, ndt7.ServerConfig{})

	rtt, err := ndt7.NewMeter().RTT(t.Context(), "ws://"+running.Listener.Addr().String())
	if err != nil || rtt <= 0 || rtt > 2*time.Second {
		t.Errorf("got %v, %v", rtt, err)
	}

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)

	address := listener.Addr().String()
	noError(t, listener.Close())

	if _, err := ndt7.NewMeter().RTT(t.Context(), "ws://"+address); err == nil || ndt7.Reason(err) != record.ReasonConnect {
		t.Errorf("got %v", err)
	}

	if _, err := ndt7.NewMeter().RTT(t.Context(), "http://x"); err == nil {
		t.Error("a bad address was accepted")
	}
}

const (
	keyMachine = "machine"
	keyURLs    = "urls"
)

func answer(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path != "/v2/nearest/ndt/ndt7" || request.Header.Get("User-Agent") != "slowproof/test" {
		http.Error(writer, "no", http.StatusBadRequest)

		return
	}

	json.NewEncoder(writer).Encode(map[string]any{"results": []map[string]any{ //nolint:errcheck,errchkjson,gosec // a test server
		{keyMachine: "a", keyURLs: map[string]string{"wss:///ndt/v7/download": "ws://8.8.8.8/d"}},
		{keyMachine: "b", keyURLs: map[string]string{
			"wss:///ndt/v7/download": "wss://b.example.org/ndt/v7/download?access_token=SECRET",
			"wss:///ndt/v7/upload":   "wss://b.example.org/ndt/v7/upload?access_token=SECRET",
		}},
		{keyMachine: "c", keyURLs: map[string]string{"ws:///ndt/v7/download": "ws://127.0.0.1:1/d", "ws:///ndt/v7/upload": "ws://127.0.0.1:1/u"}},
	}})
}

func TestLocateKeepsOnlyAddressesATestMayUse(t *testing.T) {
	t.Parallel()

	service := httptest.NewServer(http.HandlerFunc(answer))
	t.Cleanup(service.Close)

	targets, err := ndt7.Locate(t.Context(), service.Client(), service.URL, "slowproof/test")
	noError(t, err)
	is(t, "servers kept", len(targets), 2)
	is(t, "first", targets[0].Host(), "b.example.org")
	is(t, "second", targets[1].Host(), "127.0.0.1")
}

func TestLocateTellsRefusalFromNonsense(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]error{
		http.StatusTooManyRequests:     ndt7.ErrRefused,
		http.StatusServiceUnavailable:  ndt7.ErrRefused,
		http.StatusInternalServerError: ndt7.ErrProtocol,
	} {
		failing := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(status) }))

		_, err := ndt7.Locate(t.Context(), failing.Client(), failing.URL, "x")
		is(t, "kind of error for "+strconv.Itoa(status), errors.Is(err, want), true)

		failing.Close()
	}

	for name, body := range map[string]string{"not json": "<html>", "no servers": `{"results":[]}`, "empty": ""} {
		odd := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.Write([]byte(body)) })) //nolint:errcheck,gosec // a test server

		_, err := ndt7.Locate(t.Context(), odd.Client(), odd.URL, "x")
		is(t, name, errors.Is(err, ndt7.ErrProtocol), true)

		odd.Close()
	}
}

func TestLocateFailsOnAnUnreachableOrBrokenAddress(t *testing.T) {
	t.Parallel()

	_, err := ndt7.Locate(t.Context(), http.DefaultClient, "http://127.0.0.1:1", "x")
	is(t, "an unreachable service", err != nil, true)

	_, err = ndt7.Locate(t.Context(), http.DefaultClient, "%zz", "x")
	is(t, "a broken address", err != nil, true)
}

func TestReasonNamesTheKindOfFailure(t *testing.T) {
	t.Parallel()

	dnsErr := &net.DNSError{Err: "no such host", Name: "x.example.org"}

	for name, test := range map[string]struct {
		err  error
		want string
	}{
		"nothing":  {nil, ""},
		"refused":  {ndt7.ErrRefused, record.ReasonRefused},
		"protocol": {ndt7.ErrProtocol, record.ReasonProtocol},
		"address":  {ndt7.ErrAddress, record.ReasonProtocol},
		"cert":     {&tls.CertificateVerificationError{Err: errors.New("unknown authority")}, record.ReasonProtocol}, //nolint:err113 // a value for a test
		"dns":      {dnsErr, record.ReasonDNS},
		"timeout":  {context.DeadlineExceeded, record.ReasonTimeout},
		"canceled": {context.Canceled, record.ReasonInterrupted},
		"closed":   {websocket.CloseError{Code: websocket.StatusGoingAway}, record.ReasonAborted},
		"dial":     {&net.OpError{Op: "dial", Err: errors.New("refused")}, record.ReasonConnect}, //nolint:err113 // a value for a test
		"reset":    {&net.OpError{Op: "read", Err: errors.New("reset")}, record.ReasonAborted},   //nolint:err113 // a value for a test
	} {
		if got := ndt7.Reason(test.err); got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
}

func TestServeStopsWithItsContext(t *testing.T) {
	t.Parallel()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)

	server, err := ndt7.NewServer(ndt7.ServerConfig{})
	noError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- ndt7.Serve(ctx, listener, server.Handler(), nil) }()

	target, err := ndt7.WithPath("ws://"+listener.Addr().String(), "")
	noError(t, err)

	_, err = ndt7.NewMeter().Download(t.Context(), target.Download, ndt7.Options{Seconds: 1, MaxBytes: 1 << 20, Connections: 1})
	noError(t, err)

	cancel()

	if err = <-done; err != nil {
		t.Errorf("got %v", err)
	}

	broken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)

	noError(t, broken.Close())

	if err := ndt7.Serve(t.Context(), broken, server.Handler(), nil); err == nil {
		t.Error("a closed listener served")
	}
}

func noError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func TestCombineDividesAllBytesByTheWholeTime(t *testing.T) {
	t.Parallel()

	second := time.Second
	results := []ndt7.Result{
		{Bytes: 100_000_000, Moved: 100_000_000, Elapsed: 10 * second},
		{Bytes: 100_000_000, Moved: 100_000_000, Elapsed: 10 * second},
		{Bytes: 100_000_000, Moved: 100_000_000, Elapsed: 2 * second},
		{Bytes: 100_000_000, Moved: 100_000_000, Elapsed: 2 * second},
	}

	got := ndt7.Combine(results)
	is(t, "bytes", got.Bytes, 400_000_000)
	is(t, "time", got.Elapsed, 10*second)
	is(t, "speed in bit/s, not the sum of the speeds of the parts", got.Bps, 320_000_000)
	is(t, "nothing measured", ndt7.Combine(nil).Bps, 0)
}

// reporting serves an upload and reports what it chooses, in the form of the server of M-Lab.
func reporting(t *testing.T, share float64) string {
	t.Helper()

	running := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{Subprotocols: []string{ndt7.Subprotocol}})
		if err != nil {
			return
		}

		conn.SetReadLimit(-1)

		var received int64

		started := time.Now()
		last := started

		for {
			_, data, err := conn.Read(request.Context())
			if err != nil {
				return
			}

			received += int64(len(data))

			if time.Since(last) > 50*time.Millisecond {
				last = time.Now()
				message := fmt.Sprintf(`{"TCPInfo":{"BytesReceived":%d,"ElapsedTime":%d}}`, int64(float64(received)*share), time.Since(started).Microseconds())
				conn.Write(request.Context(), websocket.MessageText, []byte(message)) //nolint:errcheck,gosec // a test server
			}
		}
	}))
	t.Cleanup(running.Close)

	return "ws://" + running.Listener.Addr().String() + ndt7.UploadPath
}

func TestUploadTakesWhatTheServerSaidItReceivedInTheFormOfMLab(t *testing.T) {
	t.Parallel()

	address := reporting(t, 0.5)

	up, err := ndt7.NewMeter().Upload(t.Context(), address, ndt7.Options{Seconds: 1, MaxBytes: 1 << 40, Connections: 1})
	noError(t, err)
	is(t, "the server reported something", up.Bytes > 0, true)
	is(t, "the speed follows the report, not what was sent", float64(up.Bytes) < float64(up.Moved)*0.75, true)
}

func TestTheRealMessageOfNdtServerIsRead(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("testdata/ndt-server-upload-message.json")
	noError(t, err)

	var measurement ndt7.Measurement

	noError(t, json.Unmarshal(data, &measurement))

	info, ok := measurement.Counted()
	is(t, "found", ok, true)
	is(t, "bytes", info.NumBytes, 973221197)
	is(t, "microseconds", info.ElapsedTime, 1522964)

	var own ndt7.Measurement

	noError(t, json.Unmarshal([]byte(`{"AppInfo":{"ElapsedTime":5,"NumBytes":7},"TCPInfo":{"BytesReceived":9,"ElapsedTime":11}}`), &own))

	info, _ = own.Counted()
	is(t, "AppInfo comes first", info.NumBytes, 7)

	_, ok = (&ndt7.Measurement{}).Counted()
	is(t, "an empty message", ok, false)
}
