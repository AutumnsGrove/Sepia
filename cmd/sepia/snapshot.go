package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/AutumnsGrove/sepia/internal/backup"
	"github.com/AutumnsGrove/sepia/internal/config"
)

// snapshotArgs is the flag set: where to write the copy. The default is the file the update watcher restores, so the
// watcher's call is one word (`sepia snapshot`) and there is no second place to keep two paths in step.
func snapshotArgs(args []string) (backup.SnapshotRequest, error) {
	var req backup.SnapshotRequest
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--into":
			if i+1 >= len(args) {
				return backup.SnapshotRequest{}, fmt.Errorf("--into needs a path")
			}
			i++
			req.Into = args[i]
		case strings.HasPrefix(args[i], "--into="):
			req.Into = strings.TrimPrefix(args[i], "--into=")
		default:
			return backup.SnapshotRequest{}, fmt.Errorf("unknown argument %q", args[i])
		}
	}
	if req.Into != "" && strings.TrimSpace(req.Into) == "" {
		return backup.SnapshotRequest{}, fmt.Errorf("--into needs a path")
	}
	return req, nil
}

// snapshotDefault is the copy the watcher restores during a rollback (deploy/watcher/update.sh, docs/UPDATE.md). It
// sits in the data directory because that is what the container and the host share.
func snapshotDefault(dataDir string) string {
	return filepath.Join(dataDir, "backups", "pre-update.db")
}

// runSnapshot is the command the watcher runs inside the running container before it installs anything.
func runSnapshot(ctx context.Context, args []string, environ []string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(environ)
	if err != nil {
		fmt.Fprintf(stderr, "sepia: %v\n", err)
		return 1
	}
	req, err := snapshotArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "sepia: snapshot: %v\n\n%s", err, usage)
		return 2
	}
	req.Database = filepath.Join(cfg.DataDir, "sepia.db")
	if req.Into == "" {
		req.Into = snapshotDefault(cfg.DataDir)
	}
	result, err := backup.Snapshot(ctx, req)
	if err != nil {
		fmt.Fprintf(stderr, "sepia: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "snapshot %s\n%s\n%s\n", result.Path, humanBytes(result.Bytes), result.Counts)
	return 0
}
