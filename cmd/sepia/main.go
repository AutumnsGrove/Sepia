// Command sepia is the service. S00 gives it one subcommand, because a walking skeleton should do one thing:
//
//	sepia serve     listen on 127.0.0.1:8893 and serve the health check and the embedded frontend
//	sepia version   print the version the health check reports
//
// restore arrived with S14; snapshot with the pre-update copy in issue #88; export and import arrive in S19.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/AutumnsGrove/sepia/internal/config"
	"github.com/AutumnsGrove/sepia/internal/version"
	"github.com/AutumnsGrove/sepia/internal/webui"
)

const usage = `sepia: a private review journal.

  sepia serve                            run the service on 127.0.0.1:8893 (override with SEPIA_ADDR)
  sepia doctor [--env-file path]         check the install: .env mode and owner, loopback, database protections
  sepia reindex                          rebuild the library's search index from the database
  sepia restore --snapshot path --into dir [--compare db]
                                         restore a snapshot into an empty directory and prove the copy
  sepia snapshot [--into path]           copy the live database for an update to roll back to
  sepia version                          print the version
  sepia help                             this text
`

func main() {
	// The signal context is the drain trigger: SIGINT and SIGTERM stop the listener and let an in-flight
	// request finish within the grace period.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Environ(), os.Stdout, os.Stderr))
}

// run is main without the process: it takes its context, its environment and its writers so a test can drive
// every path in-process, including the exit code.
func run(ctx context.Context, args []string, environ []string, stdout, stderr io.Writer) int {
	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
	}

	switch cmd {
	case "serve":
		cfg, err := config.Load(environ)
		if err != nil {
			fmt.Fprintf(stderr, "sepia: %v\n", err)
			return 1
		}
		log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
		if err := serve(ctx, cfg, log, webui.FS()); err != nil {
			fmt.Fprintf(stderr, "sepia: %v\n", err)
			return 1
		}
		return 0

	case "doctor":
		cfg, err := config.Load(environ)
		if err != nil {
			fmt.Fprintf(stderr, "sepia: %v\n", err)
			return 1
		}
		envFile, err := doctorArgs(args[1:])
		if err != nil {
			fmt.Fprintf(stderr, "sepia: doctor: %v\n\n%s", err, usage)
			return 2
		}
		return runDoctor(ctx, cfg, envFile, stdout)

	case "reindex":
		cfg, err := config.Load(environ)
		if err != nil {
			fmt.Fprintf(stderr, "sepia: %v\n", err)
			return 1
		}
		return reindex(ctx, cfg, stdout, stderr)

	case "restore":
		return runRestore(ctx, args[1:], stdout, stderr)

	case "snapshot":
		return runSnapshot(ctx, args[1:], environ, stdout, stderr)

	case "version":
		fmt.Fprintln(stdout, version.Version)
		return 0

	case "help", "-h", "--help", "usage":
		fmt.Fprint(stdout, usage)
		return 0

	default:
		fmt.Fprintf(stderr, "sepia: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
}
