package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the pure-Go driver, the only one this build has
)

// An update moves the image forward and the migrations with it. Should the new image then fail its health check, the
// watcher puts the previous image back; without a snapshot it would hand that older binary a database the migrations
// have already moved, and the older binary cannot read it. This file is the snapshot that makes that rollback safe
// (docs/UPDATE.md, issue #88).
//
// It runs inside the running container, as `sepia snapshot`, because that is the process whose data directory and
// user the update will use, and because the app may be writing while it runs: VACUUM INTO takes one consistent read
// transaction, which a file copy cannot promise under WAL.

// MaxSnapshotTempAge is when a temp file from a killed run stops belonging to a run still in progress. An hour is
// far longer than a snapshot of a few megabytes takes, and short enough that a board that was unplugged mid-update
// does not accumulate them.
const MaxSnapshotTempAge = time.Hour

// ErrNoDatabase is a snapshot with nothing to copy: the file is missing, empty, or not a database at all. The watcher
// refuses the update on this rather than installing an image over a database it could not save.
var ErrNoDatabase = errors.New("backup: there is no database to snapshot")

// ErrSnapshotTarget is a target that cannot be written: missing, a directory, or the live database itself. A snapshot
// never writes over the database it is reading.
var ErrSnapshotTarget = errors.New("backup: the snapshot target is not usable")

// SnapshotRequest is one pre-update snapshot: the live database and the file to write.
type SnapshotRequest struct {
	// Database is the live database file, which keeps serving while it is read.
	Database string
	// Into is the file to write. It is replaced atomically, so a failed run leaves the previous snapshot in place.
	Into string
}

// SnapshotResult is what was written.
type SnapshotResult struct {
	Path   string
	Bytes  int64
	Counts Counts
}

// Snapshot writes a consistent copy of a running database, proves it, and only then puts it in place under the name
// the watcher restores. Every failure leaves the previous snapshot untouched: a broken copy must never replace the
// one a rollback would need.
func Snapshot(ctx context.Context, req SnapshotRequest) (SnapshotResult, error) {
	database, err := filepath.Abs(req.Database)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("%w: %w", ErrNoDatabase, err)
	}
	if strings.TrimSpace(req.Into) == "" {
		return SnapshotResult{}, fmt.Errorf("%w: no target file", ErrSnapshotTarget)
	}
	target, err := filepath.Abs(req.Into)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("%w: %w", ErrSnapshotTarget, err)
	}
	if target == database {
		return SnapshotResult{}, fmt.Errorf("%w: %s is the live database", ErrSnapshotTarget, target)
	}
	if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
		return SnapshotResult{}, fmt.Errorf("%w: %s is a directory", ErrSnapshotTarget, target)
	}

	info, err := os.Stat(database)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return SnapshotResult{}, fmt.Errorf("%w: %s does not exist", ErrNoDatabase, database)
	case err != nil:
		return SnapshotResult{}, fmt.Errorf("%w: %w", ErrNoDatabase, err)
	case info.IsDir():
		return SnapshotResult{}, fmt.Errorf("%w: %s is a directory", ErrNoDatabase, database)
	case info.Size() == 0:
		return SnapshotResult{}, fmt.Errorf("%w: %s is empty", ErrNoDatabase, database)
	}

	if mkErr := os.MkdirAll(filepath.Dir(target), 0o750); mkErr != nil {
		return SnapshotResult{}, fmt.Errorf("%w: %w", ErrSnapshotTarget, mkErr)
	}
	sweepTemps(target)

	tmp, err := tempName(target)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("%w: %w", ErrSnapshotTarget, err)
	}
	// A crash leaves the temp file behind; every failure path that returns normally removes it.
	defer func() { _ = os.Remove(tmp) }()

	// Read-only, because a snapshot may not change the database it is copying. VACUUM INTO writes only the new file.
	live, err := sql.Open("sqlite", "file:"+database+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("backup: open %s: %w", database, err)
	}
	live.SetMaxOpenConns(1)
	defer func() { _ = live.Close() }()
	if pingErr := live.PingContext(ctx); pingErr != nil {
		return SnapshotResult{}, fmt.Errorf("backup: open %s: %w", database, pingErr)
	}
	// The target is bound rather than pasted in, so a path with a quote in it is just a path.
	if _, copyErr := live.ExecContext(ctx, "VACUUM INTO ?", tmp); copyErr != nil {
		return SnapshotResult{}, fmt.Errorf("backup: copy %s: %w", database, copyErr)
	}

	if chmodErr := os.Chmod(tmp, 0o600); chmodErr != nil {
		return SnapshotResult{}, fmt.Errorf("backup: make the snapshot private: %w", chmodErr)
	}
	counts, err := inspect(ctx, tmp)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("backup: the snapshot did not verify: %w", err)
	}
	// A review saved between the copy and this read explains a smaller snapshot, and that is fine. More rows than the
	// source cannot happen, so it is a bad copy. Read after the VACUUM, so a busy database never looks corrupt.
	source, err := inspect(ctx, database)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("backup: read %s: %w", database, err)
	}
	if over := moreThan(counts, source); over != "" {
		return SnapshotResult{}, fmt.Errorf("backup: the snapshot holds more %s than %s does", over, database)
	}
	// A WAL and its shared-memory file beside the snapshot would be a second file to restore. They appear only if
	// something opened the copy; nothing does, and they are ours if they do.
	_ = os.Remove(tmp + "-wal")
	_ = os.Remove(tmp + "-shm")

	if renameErr := os.Rename(tmp, target); renameErr != nil {
		return SnapshotResult{}, fmt.Errorf("backup: put the snapshot in place: %w", renameErr)
	}
	written, err := os.Stat(target)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("backup: read the snapshot: %w", err)
	}
	return SnapshotResult{Path: target, Bytes: written.Size(), Counts: counts}, nil
}

// moreThan names the first count the snapshot holds more rows in than the source, or the empty string. It is a
// fingerprint, not a proof of identity: a copy can be missing the newest review without being broken.
func moreThan(snapshot, source Counts) string {
	switch {
	case snapshot.Entries > source.Entries:
		return "entries"
	case snapshot.Revisions > source.Revisions:
		return "revisions"
	case snapshot.Media > source.Media:
		return "media"
	case snapshot.Sessions > source.Sessions:
		return "sessions"
	}
	return ""
}

// tempName is the file the copy is written into before its rename. The name carries the pid and random bytes so two
// runs cannot collide, and it stays in the target's directory so the rename is atomic.
func tempName(target string) (string, error) {
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s.tmp.%d.%s", target, os.Getpid(), hex.EncodeToString(suffix[:])), nil
}

// sweepTemps removes temp files a killed run left behind. Only names this package writes are touched, and only once
// they are older than a run could be: a fresh one may belong to a snapshot that is still copying.
func sweepTemps(target string) {
	pattern := target + ".tmp."
	dir := filepath.Dir(target)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-MaxSnapshotTempAge)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), filepath.Base(pattern)) {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, entry.Name()))
	}
}
