package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The pre-update snapshot is the one thing that makes an image rollback safe: the migrations only go forward, so an
// older binary reading a newer database is a broken install rather than a slow one. These tests are about the copy
// being real, being one file, and never replacing a good snapshot with a bad one.

// snapshotRequest is the shape every test uses: a live database in a temp directory and the file beside it.
func snapshotTree(t *testing.T) (database, target string) {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "sepia.db"), filepath.Join(dir, "backups", "pre-update.db")
}

func snapshotOnce(t *testing.T, database, target string) SnapshotResult {
	t.Helper()
	result, err := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: target})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	return result
}

// countsAt reads a database with the package's own inspector, so a test cannot disagree with the command about what
// a library holds.
func countsAt(t *testing.T, path string) Counts {
	t.Helper()
	counts, err := inspect(context.Background(), path)
	if err != nil {
		t.Fatalf("inspect %s: %v", path, err)
	}
	return counts
}

func siblingFiles(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("read %s: %v", filepath.Dir(path), err)
	}
	var found []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), filepath.Base(path)) {
			found = append(found, entry.Name())
		}
	}
	return found
}

// Happy: the snapshot is a real database holding the same rows, it is one file, and it is private.
func TestSnapshotWritesAVerifiedCopy(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 3, 2)

	result := snapshotOnce(t, database, target)

	if result.Path != target {
		t.Errorf("path = %q, want %q", result.Path, target)
	}
	want := Counts{Entries: 3, Revisions: 3, Media: 3, Sessions: 2}
	if result.Counts != want {
		t.Errorf("counts = %+v, want %+v", result.Counts, want)
	}
	if got := countsAt(t, target); got != want {
		t.Errorf("the snapshot holds %+v, want %+v", got, want)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	// One file, or a rollback would copy a database without the commits still in its WAL.
	if got := siblingFiles(t, target); len(got) != 1 || got[0] != filepath.Base(target) {
		t.Errorf("files beside the snapshot = %v, want only %s", got, filepath.Base(target))
	}
}

// Happy: a commit still sitting in the live database's WAL is in the snapshot. This is the whole reason the snapshot
// is VACUUM INTO rather than a file copy.
func TestSnapshotIncludesCommittedButUncheckpointedRows(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 1, 0)

	// A second connection stands in for the running app, with a commit that is not checkpointed.
	live, err := sql.Open("sqlite", database)
	if err != nil {
		t.Fatalf("open live: %v", err)
	}
	t.Cleanup(func() { _ = live.Close() })
	if _, err := live.ExecContext(context.Background(), "INSERT INTO sessions (id) VALUES ('s-live')"); err != nil {
		t.Fatalf("insert: %v", err)
	}

	result := snapshotOnce(t, database, target)
	if result.Counts.Sessions != 1 {
		t.Errorf("sessions in the snapshot = %d, want 1: the WAL was not read", result.Counts.Sessions)
	}
	if got := countsAt(t, target); got.Sessions != 1 {
		t.Errorf("the snapshot file holds %d sessions, want 1", got.Sessions)
	}
}

// Happy: a second update replaces the snapshot, so a stale one is never what a rollback restores.
func TestSnapshotReplacesAnEarlierOne(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 1, 0)
	snapshotOnce(t, database, target)

	db, err := sql.Open("sqlite", database)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, statement := range []string{
		"INSERT INTO entries (id, work_id) VALUES ('e-new', 'w1')",
		"INSERT INTO entry_revisions (id, entry_id) VALUES ('r-new', 'e-new')",
		"INSERT INTO media (id) VALUES ('m-new')",
	} {
		if _, err := db.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
	}
	_ = db.Close()

	if got := snapshotOnce(t, database, target).Counts.Entries; got != 2 {
		t.Errorf("the replaced snapshot holds %d entries, want 2", got)
	}
	if files := siblingFiles(t, target); len(files) != 1 {
		t.Errorf("a replaced snapshot left files behind: %v", files)
	}
}

// Bad: no database is a refusal, not an empty snapshot. The watcher turns this into "nothing was changed".
func TestSnapshotRefusesAMissingDatabase(t *testing.T) {
	database, target := snapshotTree(t)
	_, err := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: target})
	if !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("err = %v, want ErrNoDatabase", err)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Error("a refused snapshot wrote a file")
	}
}

// Bad: a file that is not a database fails, and the good snapshot already there is left untouched.
func TestSnapshotRefusesGarbageWithoutLosingTheLastOne(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 2, 0)
	snapshotOnce(t, database, target)
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}

	if writeErr := os.WriteFile(database, []byte("this is not a database"), 0o600); writeErr != nil {
		t.Fatalf("corrupt database: %v", writeErr)
	}
	if _, snapshotErr := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: target}); snapshotErr == nil {
		t.Fatal("a garbage database produced a snapshot")
	}
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if string(after) != string(before) {
		t.Error("a failed snapshot replaced the previous good one")
	}
	if files := siblingFiles(t, target); len(files) != 1 {
		t.Errorf("a failed snapshot left temp files behind: %v", files)
	}
}

// Bad: the target may not be the live database, and may not be a directory.
func TestSnapshotRefusesAnUnusableTarget(t *testing.T) {
	dir := t.TempDir()
	database := filepath.Join(dir, "sepia.db")
	makeDB(t, database, 1, 0)

	if _, err := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: database}); !errors.Is(err, ErrSnapshotTarget) {
		t.Errorf("snapshotting onto its own source: err = %v, want ErrSnapshotTarget", err)
	}
	if _, err := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: dir}); !errors.Is(err, ErrSnapshotTarget) {
		t.Errorf("snapshotting onto a directory: err = %v, want ErrSnapshotTarget", err)
	}
	if _, err := Snapshot(context.Background(), SnapshotRequest{Database: database}); !errors.Is(err, ErrSnapshotTarget) {
		t.Errorf("snapshotting with no target: err = %v, want ErrSnapshotTarget", err)
	}
	if got := countsAt(t, database); got.Entries != 1 {
		t.Errorf("the live database holds %d entries after a refused target, want 1", got.Entries)
	}
}

// Sad: a cancelled context is a refusal that writes nothing, which is what a systemd timeout looks like from here.
func TestSnapshotRefusesACancelledContext(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 1, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Snapshot(ctx, SnapshotRequest{Database: database, Into: target}); err == nil {
		t.Fatal("a cancelled snapshot wrote a file")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("a cancelled snapshot left a file")
	}
}

// Sad: an unwritable target directory fails and leaves no temp file. The watcher refuses the update on this.
func TestSnapshotRefusesAnUnwritableTarget(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into a read-only directory")
	}
	database, target := snapshotTree(t)
	makeDB(t, database, 1, 0)
	if err := os.MkdirAll(filepath.Dir(target), 0o500); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := Snapshot(context.Background(), SnapshotRequest{Database: database, Into: target}); err == nil {
		t.Fatal("a snapshot into an unwritable directory succeeded")
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("read target dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("a failed snapshot left %d files in the target directory", len(entries))
	}
}

// Sad: a temp file from a killed run is swept once it is old, and a fresh one is left alone: it belongs to a run that
// is still working.
func TestSnapshotSweepsStaleTemps(t *testing.T) {
	database, target := snapshotTree(t)
	makeDB(t, database, 1, 0)
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	stale := filepath.Join(filepath.Dir(target), "pre-update.db.tmp.stale")
	fresh := filepath.Join(filepath.Dir(target), "pre-update.db.tmp.fresh")
	for _, name := range []string{stale, fresh} {
		if err := os.WriteFile(name, []byte("half a copy"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatalf("age the temp file: %v", err)
	}

	snapshotOnce(t, database, target)

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a stale temp file was not swept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a fresh temp file was swept; it may belong to a run in progress: %v", err)
	}
}
