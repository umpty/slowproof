// Command slowproof measures an internet connection for weeks and writes a report that says what was measured.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"sync/atomic"
	"syscall"

	"github.com/umpty/slowproof/internal/cli"
)

const signalExitBase = 128

func main() {
	os.Exit(run())
}

func run() int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var caught atomic.Int64

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)

	go func() {
		if received, ok := <-signals; ok {
			if number, isSignal := received.(syscall.Signal); isSignal {
				caught.Store(int64(number))
			}

			cancel()
		}
	}()

	code := cli.Main(ctx, os.Args[1:], cli.Real(version()))

	if number := caught.Load(); number != 0 {
		return signalExitBase + int(number)
	}

	return code
}

// version returns the tag the program was built from.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "unknown"
	}

	return info.Main.Version
}
