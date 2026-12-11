// Command chesstrain drills the two repertoire studies with spaced repetition. Run it without arguments: it serves
// on 127.0.0.1:8090 and opens the browser.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hperl/chesstrain/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "chesstrain:", err)
		os.Exit(1)
	}
}
