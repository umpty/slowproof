package ndt7

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sync/errgroup"
)

// ServerConfig limits what a stranger can take from the server.
type ServerConfig struct {
	// Token is the secret that a client sends. Empty means everybody may test.
	Token string
	// MaxTests is the number of tests at the same time.
	MaxTests int
	// MaxSeconds is the longest a test may last.
	MaxSeconds int
}

// The limits a server starts with.
const (
	DefaultMaxTests   = 4
	DefaultMaxSeconds = 15
	headerTimeout     = 5 * time.Second
	shutdownGrace     = 5 * time.Second
	maxHeaderBytes    = 8 << 10
	retryAfter        = "30"
)

// Server answers ndt7 tests.
type Server struct {
	config  ServerConfig
	slots   chan struct{}
	payload []byte
}

// NewServer makes a server that answers tests within the limits.
func NewServer(config ServerConfig) (*Server, error) {
	if config.MaxTests < 1 {
		config.MaxTests = DefaultMaxTests
	}

	if config.MaxSeconds < 1 {
		config.MaxSeconds = DefaultMaxSeconds
	}

	payload := make([]byte, lastMessage)
	if _, err := rand.Read(payload); err != nil {
		return nil, fmt.Errorf("making the data to send: %w", err)
	}

	return &Server{config: config, slots: make(chan struct{}, config.MaxTests), payload: payload}, nil
}

// Handler routes the two test paths. Everything else is not found.
func (server *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+DownloadPath, server.serve(server.download))
	mux.HandleFunc("GET "+UploadPath, server.serve(server.upload))

	return mux
}

func (server *Server) serve(test func(context.Context, *websocket.Conn)) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if !server.allowed(request) {
			http.Error(writer, "forbidden", http.StatusForbidden)

			return
		}

		select {
		case server.slots <- struct{}{}:
			defer func() { <-server.slots }()
		default:
			writer.Header().Set("Retry-After", retryAfter)
			http.Error(writer, "busy", http.StatusServiceUnavailable)

			return
		}

		conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{
			Subprotocols:    []string{Subprotocol},
			CompressionMode: websocket.CompressionDisabled,
		})
		if err != nil {
			return
		}

		if conn.Subprotocol() != Subprotocol {
			//nolint:errcheck,gosec // the client is already wrong, nothing more to tell it
			conn.Close(websocket.StatusPolicyViolation, "ndt7 only")

			return
		}

		conn.SetReadLimit(maxMessage)

		ctx, cancel := context.WithTimeout(request.Context(), time.Duration(server.config.MaxSeconds)*time.Second)
		defer cancel()

		test(ctx, conn)
	}
}

func (server *Server) allowed(request *http.Request) bool {
	if server.config.Token == "" {
		return true
	}

	given := request.URL.Query().Get(TokenParam)

	return subtle.ConstantTimeCompare([]byte(given), []byte(server.config.Token)) == 1
}

func (server *Server) download(ctx context.Context, conn *websocket.Conn) {
	ctx = conn.CloseRead(ctx)
	started := time.Now()
	size := firstMessage

	var sent int64

	lastReport := started

	for ctx.Err() == nil {
		if err := conn.Write(ctx, websocket.MessageBinary, server.payload[:size]); err != nil {
			break
		}

		sent += int64(size)

		if sent >= int64(size)*scaleAfter && size < lastMessage {
			size *= 2
		}

		if time.Since(lastReport) >= sendEvery {
			lastReport = time.Now()

			if err := sendMeasurement(ctx, conn, started, sent); err != nil {
				break
			}
		}
	}

	//nolint:errcheck,gosec // the test is over either way
	conn.Close(websocket.StatusNormalClosure, "")
}

func (*Server) upload(ctx context.Context, conn *websocket.Conn) {
	started := time.Now()

	var received atomic.Int64

	group, groupCtx := errgroup.WithContext(ctx)
	groupCtx, stop := context.WithCancel(groupCtx)

	group.Go(func() error {
		defer stop()

		for {
			kind, reader, err := conn.Reader(groupCtx)
			if err != nil {
				return nil
			}

			size, err := io.Copy(io.Discard, reader)
			if kind == websocket.MessageBinary {
				received.Add(size)
			}

			if err != nil {
				return nil
			}
		}
	})

	group.Go(func() error {
		ticker := time.NewTicker(sendEvery)
		defer ticker.Stop()

		for {
			select {
			case <-groupCtx.Done():
				return nil
			case <-ticker.C:
				if err := sendMeasurement(groupCtx, conn, started, received.Load()); err != nil {
					return nil
				}
			}
		}
	})

	//nolint:errcheck,gosec // both goroutines end without an error
	group.Wait()
	//nolint:errcheck,gosec // the test is over either way
	conn.Close(websocket.StatusNormalClosure, "")
}

func sendMeasurement(ctx context.Context, conn *websocket.Conn, started time.Time, bytes int64) error {
	message, err := json.Marshal(Measurement{AppInfo: &AppInfo{ElapsedTime: time.Since(started).Microseconds(), NumBytes: bytes}})
	if err != nil {
		return fmt.Errorf("writing a measurement: %w", err)
	}

	if err := conn.Write(ctx, websocket.MessageText, message); err != nil {
		return fmt.Errorf("sending a measurement: %w", err)
	}

	return nil
}

// Serve answers on the listener until the context ends. With a TLS configuration the connection is encrypted.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler, config *tls.Config) error {
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: headerTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		TLSConfig:         config,
	}

	failed := make(chan error, 1)

	go func() {
		if config != nil {
			failed <- httpServer.ServeTLS(listener, "", "")

			return
		}

		failed <- httpServer.Serve(listener)
	}()

	select {
	case err := <-failed:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()

	if err := httpServer.Shutdown(stopCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("stopping the server: %w", err)
	}

	return nil
}
