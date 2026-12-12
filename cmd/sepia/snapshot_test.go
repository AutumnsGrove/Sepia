package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The snapshot command is what the update watcher runs inside the running container before it changes anything
// (docs/UPDATE.md). It is thin on purpose: the copy and its proof live in internal/backup and are tested there against
// real databases, so this file tests the command's seams: the default target, the flags, and the exit codes.

func TestSnapshotArgs(t *testing.T) {
	req, err := snapshotArgs(nil)
	if err != nil {
		t.Fatalf("snapshotArgs: %v", err)
	}
	if req.Into != "" {
		t.Errorf("into = %q, want the empty default", req.Into)
	}

	for _, args := range [][]string{{"--into", "/data/backups/pre-update.db"}, {"--into=/data/pre.db"}} {
		req, err := snapshotArgs(args)
		if err != nil {
			t.Fatalf("snapshotArgs(%v): %v", args, err)
		}
		if req.Into == "" {
			t.Errorf("snapshotArgs(%v) dropped the path", args)
		}
	}

	bad := [][]string{
		{"--into"},
		{"--into", " "},
		{"--sometimes", "1"},
		{"extra"},
	}
	for _, args := range bad {
		if _, err := snapshotArgs(args); err == nil {
			t.Errorf("snapshotArgs(%v) accepted a bad command", args)
		}
	}
}

// Bad: a usage error exits 2 and prints the usage, which distinguishes it from a snapshot that refused to copy.
func TestSnapshotUsageError(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"snapshot", "--into"}, nil, &out, &errOut)
	if code != 2 {
		t.Fatalf("exit = %d, want 2; stderr %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "sepia snapshot") {
		t.Errorf("stderr does not name the command:\n%s", errOut.String())
	}
}

// Happy: with no --into the snapshot lands in the data directory's backups folder, which is the path the watcher
// restores on a rollback.
func TestSnapshotCommandWritesTheDefaultPath(t *testing.T) {
	dataDir := t.TempDir()
	makeSnapshotDB(t, filepath.Join(dataDir, "sepia.db"))

	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"snapshot"}, []string{"SEPIA_DATA_DIR=" + dataDir}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr %s", code, errOut.String())
	}
	want := filepath.Join(dataDir, "backups", "pre-update.db")
	if !strings.Contains(out.String(), want) {
		t.Errorf("output does not name %s:\n%s", want, out.String())
	}
	if !strings.Contains(out.String(), "entries=2") {
		t.Errorf("output does not name the counts:\n%s", out.String())
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("no snapshot at the default path: %v", err)
	}
}

// Happy: --into puts the snapshot where the caller asked.
func TestSnapshotCommandHonoursInto(t *testing.T) {
	dataDir := t.TempDir()
	makeSnapshotDB(t, filepath.Join(dataDir, "sepia.db"))
	target := filepath.Join(t.TempDir(), "elsewhere", "pre.db")

	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"snapshot", "--into", target}, []string{"SEPIA_DATA_DIR=" + dataDir}, &out, &errOut)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr %s", code, errOut.String())
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("no snapshot at %s: %v", target, err)
	}
}

// Sad: a board with no database yet is a plain failure, so the watcher refuses the update rather than guessing.
func TestSnapshotCommandWithNoDatabase(t *testing.T) {
	dataDir := t.TempDir()
	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"snapshot"}, []string{"SEPIA_DATA_DIR=" + dataDir}, &out, &errOut)
	if code != 1 {
		t.Fatalf("exit = %d, want 1; stderr %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "database") {
		t.Errorf("stderr does not explain the missing database:\n%s", errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dataDir, "backups", "pre-update.db")); !os.IsNotExist(err) {
		t.Error("a failed snapshot wrote a file")
	}
}

// Bad: a config mistake is caught before anything is copied.
func TestSnapshotCommandRefusesBadConfig(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"snapshot"}, []string{"SEPIA_ADDR=0.0.0.0:8893"}, &out, &errOut)
	if code != 1 {
		t.Fatalf("exit = %d, want 1; stderr %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "loopback") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

// makeSnapshotDB creates the four tables the snapshot's proof counts, so the command is exercised against a real
// database rather than a placeholder file.
func makeSnapshotDB(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = db.Close() }()
	for _, statement := range []string{
		"CREATE TABLE entries (id TEXT PRIMARY KEY)",
		"CREATE TABLE entry_revisions (id TEXT PRIMARY KEY)",
		"CREATE TABLE media (id TEXT PRIMARY KEY)",
		"CREATE TABLE sessions (id TEXT PRIMARY KEY)",
		"INSERT INTO entries (id) VALUES ('e1')",
		"INSERT INTO entries (id) VALUES ('e2')",
	} {
		if _, err := db.ExecContext(context.Background(), statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
	}
}
