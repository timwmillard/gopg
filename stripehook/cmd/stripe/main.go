// Command stripe runs gopg's pinned Stripe CLI, the one stripehook.Listen
// uses, downloading it into the user cache directory on first use.
// Arguments are passed through to the CLI.
//
//	go get -tool github.com/timwmillard/gopg/stripehook/cmd/stripe
//	go tool stripe login
//	go tool stripe trigger payment_intent.succeeded
//
// If no release is published for this platform, or the download fails, a
// stripe on the PATH is used instead.
//
// To bump the pinned version (latest release if no version is given), from
// a gopg checkout:
//
//	go run ./stripehook/cmd/stripe -upgrade [vX.Y.Z]
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"

	"github.com/timwmillard/gopg/internal/stripecli"
)

func main() {
	ctx := context.Background()
	logf := func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "stripe: "+format+"\n", args...)
	}

	if len(os.Args) > 1 && (os.Args[1] == "-upgrade" || os.Args[1] == "--upgrade") {
		want := ""
		if len(os.Args) > 2 {
			want = os.Args[2]
		}
		from, to, err := stripecli.Upgrade(ctx, want)
		if err != nil {
			logf("%v", err)
			os.Exit(1)
		}
		if from == to {
			logf("already at %s", to)
		} else {
			logf("upgraded %s -> %s", from, to)
		}
		return
	}

	bin, err := stripecli.Find(ctx, logf)
	if err != nil {
		logf("%v", err)
		os.Exit(1)
	}

	// The terminal sends ^C to the CLI too; let it shut down (stripe listen
	// tidies up) and exit with its status instead of dying first. Notify,
	// not Ignore: an ignored signal stays ignored in the child.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)

	cmd := exec.Command(bin, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		logf("%v", err)
		os.Exit(1)
	}
}
