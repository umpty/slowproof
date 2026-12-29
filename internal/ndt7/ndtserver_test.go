//go:build ndtserver

package ndt7_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/umpty/slowproof/internal/ndt7"
)

func freePort(t *testing.T) int {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	noError(t, err)

	port := listener.Addr().(*net.TCPAddr).Port //nolint:forcetypeassert // a TCP listener has a TCP address
	noError(t, listener.Close())

	return port
}

// certificate makes the pair of files that the server of M-Lab insists on, even when only the plain port is used.
func certificate(t *testing.T, dir string) (string, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	noError(t, err)

	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	noError(t, err)

	keyDER, err := x509.MarshalECPrivateKey(key)
	noError(t, err)

	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	noError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	noError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600))

	return certPath, keyPath
}

// TestRealNdtServer runs the client against the server of M-Lab, which the environment names in NDT_SERVER. It is
// the only test that does, and it runs on this computer: nothing leaves it.
func TestRealNdtServer(t *testing.T) {
	binary := os.Getenv("NDT_SERVER")
	if binary == "" {
		t.Skip("NDT_SERVER names the program of the server of M-Lab")
	}

	dir := t.TempDir()
	certPath, keyPath := certificate(t, dir)
	plain := freePort(t)

	command := exec.CommandContext(t.Context(), binary, "-datadir", dir, "-cert", certPath, "-key", keyPath, //nolint:gosec // the program is named by the test run
		"-ndt7_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-ndt7_addr_cleartext", fmt.Sprintf("127.0.0.1:%d", plain),
		"-ndt5_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-ndt5_ws_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		"-ndt5_wss_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-prometheusx.listen-address", fmt.Sprintf("127.0.0.1:%d", freePort(t)))
	noError(t, command.Start())

	t.Cleanup(func() {
		_ = command.Process.Kill() //nolint:errcheck // the server is a test helper
		_ = command.Wait()         //nolint:errcheck // it was killed
	})

	address := fmt.Sprintf("127.0.0.1:%d", plain)

	waitFor(t, address)

	target, err := ndt7.WithPath("ws://"+address, "")
	noError(t, err)

	options := ndt7.Options{Seconds: 2, MaxBytes: 1 << 40, Connections: 1}

	down, err := ndt7.NewMeter().Download(t.Context(), target.Download, options)
	noError(t, err)
	is(t, "download arrived", down.Bps > 0, true)

	up, err := ndt7.NewMeter().Upload(t.Context(), target.Upload, options)
	noError(t, err)
	is(t, "upload arrived", up.Bps > 0, true)
	is(t, "upload counted by the server, a little more than the payload for the frames", up.Bytes > 0 && float64(up.Bytes) < float64(up.Moved)*1.05, true)

	several := ndt7.Options{Seconds: 2, MaxBytes: 1 << 40, Connections: 3}
	upMore, err := ndt7.NewMeter().Upload(t.Context(), target.Upload, several)
	noError(t, err)
	is(t, "upload over three connections", upMore.Bps > 0, true)
}

// TestAgainstTheOfficialClient measures the same shaped link with this client and with the official one of M-Lab,
// on the same server, and wants the speeds within 5 %. The link is shaped by the script of the lab, which names the
// client in NDT_CLIENT and sets NDT_COMPARE.
func TestAgainstTheOfficialClient(t *testing.T) {
	client := os.Getenv("NDT_CLIENT")
	if client == "" || os.Getenv("NDT_COMPARE") == "" || os.Getenv("NDT_SERVER") == "" {
		t.Skip("NDT_SERVER, NDT_CLIENT and NDT_COMPARE are set by lab/ndt.sh, on a link that tc has made slow")
	}

	dir := t.TempDir()
	certPath, keyPath := certificate(t, dir)
	plain := freePort(t)

	command := exec.CommandContext(t.Context(), os.Getenv("NDT_SERVER"), "-datadir", dir, "-cert", certPath, "-key", keyPath, //nolint:gosec // the program is named by the test run
		"-ndt7_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-ndt7_addr_cleartext", fmt.Sprintf("127.0.0.1:%d", plain),
		"-ndt5_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-ndt5_ws_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		"-ndt5_wss_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)), "-prometheusx.listen-address", fmt.Sprintf("127.0.0.1:%d", freePort(t)),
		"-health_addr", fmt.Sprintf("127.0.0.1:%d", freePort(t)))
	noError(t, command.Start())

	t.Cleanup(func() {
		_ = command.Process.Kill() //nolint:errcheck // the server is a test helper
		_ = command.Wait()         //nolint:errcheck // it was killed
	})

	address := fmt.Sprintf("127.0.0.1:%d", plain)
	waitFor(t, address)

	target, err := ndt7.WithPath("ws://"+address, "")
	noError(t, err)

	options := ndt7.Options{Seconds: 10, MaxBytes: 1 << 40, Connections: 1}
	down, err := ndt7.NewMeter().Download(t.Context(), target.Download, options)
	noError(t, err)

	up, err := ndt7.NewMeter().Upload(t.Context(), target.Upload, options)
	noError(t, err)

	output, err := exec.CommandContext(t.Context(), client, "-scheme", "ws", "-server", address, "-quiet").CombinedOutput() //nolint:gosec // the program is named by the test run
	noError(t, err)

	officialDown, officialUp := officialSpeeds(t, string(output))
	t.Logf("download %.1f against %.1f, upload %.1f against %.1f Mbit/s", float64(down.Bps)/1e6, officialDown, float64(up.Bps)/1e6, officialUp)

	for what, pair := range map[string][2]float64{"download": {float64(down.Bps) / 1e6, officialDown}, "upload": {float64(up.Bps) / 1e6, officialUp}} {
		is(t, what+" within 5 % of the official client", pair[0] > pair[1]*0.95 && pair[0] < pair[1]*1.05, true)
	}
}

func waitFor(t *testing.T, address string) {
	t.Helper()

	for range 100 {
		if connection, err := net.DialTimeout("tcp", address, 100*time.Millisecond); err == nil {
			noError(t, connection.Close())

			return
		}

		time.Sleep(100 * time.Millisecond)
	}

	t.Fatal("the server did not start")
}

// officialSpeeds reads the two Throughput lines of the summary of the official client.
func officialSpeeds(t *testing.T, output string) (down, up float64) {
	t.Helper()

	var found []float64

	for _, line := range strings.Split(output, "\n") {
		if _, rest, ok := strings.Cut(line, "Throughput:"); ok {
			var value float64

			if _, err := fmt.Sscanf(strings.TrimSpace(rest), "%f", &value); err == nil {
				found = append(found, value)
			}
		}
	}

	if len(found) != 2 {
		t.Fatalf("the summary of the official client holds %d speeds: %s", len(found), output)
	}

	return found[0], found[1]
}
