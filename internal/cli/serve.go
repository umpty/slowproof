package cli

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"

	"github.com/umpty/slowproof/internal/ndt7"
)

const serveUsage = `usage: slowproof serve [--listen address] [--token-file file] [--cert file --key file] [--max-tests n] [--max-seconds n]

Runs a test server of your own, which speaks ndt7, so that a connection can be measured without M-Lab.
It keeps no log of clients.

  --listen        address and port, default 127.0.0.1:8080
  --token-file    a file that holds a secret of at least 16 characters that clients must send
  --cert, --key   a certificate and its key, for wss://
  --max-tests     tests at the same time, default 4; others are told to come back later
  --max-seconds   the longest a test may last, default 15

An address that is not this computer or a private network needs both a token and a certificate.
Exit codes: 0 stopped by you, 1 failure, 2 wrong usage.

Example: slowproof serve --listen 192.168.1.5:8080 --token-file token
`

const minimumToken = 16

type serveOptions struct {
	listen      string
	tokenFile   string
	certificate string
	key         string
	maxTests    int
	maxSeconds  int
}

func (chosen *serveOptions) check() error {
	switch {
	case (chosen.certificate == "") != (chosen.key == ""):
		return usageError("--cert and --key go together")
	case chosen.maxTests < 1 || chosen.maxSeconds < 1:
		return usageError("--max-tests and --max-seconds are at least 1")
	default:
		return nil
	}
}

func serve(ctx context.Context, arguments []string, env *Environment) error {
	set := flags("serve")
	chosen := &serveOptions{}
	set.StringVar(&chosen.listen, "listen", "127.0.0.1:8080", "")
	set.StringVar(&chosen.tokenFile, "token-file", "", "")
	set.StringVar(&chosen.certificate, "cert", "", "")
	set.StringVar(&chosen.key, "key", "", "")
	set.IntVar(&chosen.maxTests, "max-tests", ndt7.DefaultMaxTests, "")
	set.IntVar(&chosen.maxSeconds, "max-seconds", ndt7.DefaultMaxSeconds, "")

	if err := parse(set, arguments, serveUsage, env); err != nil {
		return err
	}

	if err := chosen.check(); err != nil {
		return err
	}

	handler, config, err := chosen.prepare()
	if err != nil {
		return err
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", chosen.listen)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", sanitize(chosen.listen), err)
	}

	outf(env.Stderr, "listening on %s\n", listener.Addr())

	if err := ndt7.Serve(ctx, listener, handler.Handler(), config); err != nil {
		return fmt.Errorf("serving: %w", err)
	}

	return nil
}

// prepare reads the token and the certificate and refuses a server that strangers could use without them.
func (chosen *serveOptions) prepare() (*ndt7.Server, *tls.Config, error) {
	token, err := readServerToken(chosen.tokenFile)
	if err != nil {
		return nil, nil, err
	}

	if !private(chosen.listen) && (token == "" || chosen.certificate == "") {
		return nil, nil, usageError("%s is reachable from outside this computer and private networks: give --token-file and --cert with --key", sanitize(chosen.listen))
	}

	config, err := loadCertificate(chosen.certificate, chosen.key)
	if err != nil {
		return nil, nil, err
	}

	handler, err := ndt7.NewServer(ndt7.ServerConfig{Token: token, MaxTests: chosen.maxTests, MaxSeconds: chosen.maxSeconds})
	if err != nil {
		return nil, nil, fmt.Errorf("starting the server: %w", err)
	}

	return handler, config, nil
}

func loadCertificate(certificate, key string) (*tls.Config, error) {
	if certificate == "" {
		return nil, nil //nolint:nilnil // no certificate means no encryption, which the caller allows only for private addresses
	}

	pair, err := tls.LoadX509KeyPair(certificate, key)
	if err != nil {
		return nil, fmt.Errorf("reading the certificate: %w", err)
	}

	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}

func readServerToken(path string) (string, error) {
	if path == "" {
		return "", nil
	}

	data, err := os.ReadFile(path) //nolint:gosec // the user named this file
	if err != nil {
		return "", fmt.Errorf("reading the token file: %w", err)
	}

	token := strings.TrimSpace(string(data))
	if len(token) < minimumToken {
		return "", usageError("the token in %s has fewer than %d characters", sanitize(path), minimumToken)
	}

	return token, nil
}

// private says whether an address is this computer or a private network. A name or a wildcard is not known to be.
func private(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}

	address, err := netip.ParseAddr(host)

	return err == nil && !address.IsUnspecified() && (address.IsLoopback() || address.IsPrivate())
}
