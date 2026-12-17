// Command devdb keeps the dev database running on its own, so it isn't
// restarted along with the server. Use it with a hot reloader, or to look
// at the data while the server is stopped:
//
//	go run ./cmd/devdb
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"

	"github.com/timwmillard/gopg/devdb"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Like the server, so both see DEVDB_PORT and DEVDB_DATA_DIR set there.
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Error("Load .env", "err", err)
		os.Exit(1)
	}

	// The same options as cmd/frontendserver.
	_, stop, err := devdb.Start(ctx, devdb.Options{Database: "frontend", Port: 5440})
	if err != nil {
		slog.Error("Fatal", "err", err)
		os.Exit(1)
	}
	slog.Info("Dev database ready; Ctrl+C to stop")
	<-ctx.Done()
	if err := stop(); err != nil {
		slog.Error("Stop", "err", err)
		os.Exit(1)
	}
}
