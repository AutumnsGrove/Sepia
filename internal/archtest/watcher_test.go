package archtest

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The watcher is shell, but it is the piece that can take the board down, so it is tested like code: a temporary
// install tree, a scripted fake Docker, git and registry, and every route the slice names. The fakes are files on
// PATH rather than a mocking library, which is also how a future failure is reproduced by hand.

const (
	oldDigest    = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newDigest    = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	brokenDigest = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	imageRepo    = "ghcr.io/autumnsgrove/sepia"
)

type watcherTree struct {
	root   string
	signal string
	env    string
	log    string
	bin    string
}

// newWatcher builds an install tree shaped like the potato's: the script under deploy/watcher, a .env pinning an
// image, and the signal directory the app writes into.
func newWatcher(t *testing.T) *watcherTree {
	t.Helper()
	root := t.TempDir()
	w := &watcherTree{
		root:   root,
		signal: filepath.Join(root, "update-signal"),
		env:    filepath.Join(root, ".env"),
		log:    filepath.Join(root, "fake.log"),
		bin:    filepath.Join(root, "bin"),
	}
	for _, dir := range []string{
		filepath.Join(root, "deploy", "watcher"), filepath.Join(root, "data", "backups"),
		filepath.Join(root, "config"), w.signal, w.bin,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	// The live database before an update. A rollback has to leave this file as it was.
	if err := os.WriteFile(filepath.Join(root, "data", "sepia.db"), []byte("older schema"), 0o600); err != nil {
		t.Fatalf("write database: %v", err)
	}
	// A WAL left behind by the newer schema; restoring a snapshot has to clear it, or SQLite would replay it over the
	// restored file.
	for _, side := range []string{"sepia.db-wal", "sepia.db-shm"} {
		if err := os.WriteFile(filepath.Join(root, "data", side), []byte("newer wal"), 0o600); err != nil {
			t.Fatalf("write %s: %v", side, err)
		}
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "deploy", "watcher", "update.sh"))
	if err != nil {
		t.Fatalf("read update.sh: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "deploy", "watcher", "update.sh"), script, 0o755); err != nil {
		t.Fatalf("copy update.sh: %v", err)
	}
	w.pin(t, oldDigest)
	for name, body := range fakes() {
		if err := os.WriteFile(filepath.Join(w.bin, name), []byte(body), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
	}
	return w
}

func (w *watcherTree) pin(t *testing.T, digest string) {
	t.Helper()
	body := strings.Join([]string{
		"SEPIA_IMAGE=" + imageRepo + "@" + digest,
		"SEPIA_UID=1000",
		"SEPIA_GID=1000",
		"SEPIA_TMDB_API_KEY=",
		"SEPIA_OPENROUTER_API_KEY=",
		"",
	}, "\n")
	if err := os.WriteFile(w.env, []byte(body), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
}

func (w *watcherTree) pinned() string {
	body, err := os.ReadFile(w.env)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "SEPIA_IMAGE=") {
			return strings.TrimPrefix(line, "SEPIA_IMAGE=")
		}
	}
	return ""
}

func (w *watcherTree) request(t *testing.T, action, target string) {
	t.Helper()
	body := "action=" + action + "\n"
	if target != "" {
		body += "target=" + target + "\n"
	}
	if err := os.WriteFile(filepath.Join(w.signal, "requested"), []byte(body), 0o644); err != nil {
		t.Fatalf("write requested: %v", err)
	}
}

// run executes the watcher with the fakes first on PATH and the given environment overrides.
func (w *watcherTree) run(t *testing.T, extra map[string]string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "bash",
		append([]string{filepath.Join(w.root, "deploy", "watcher", "update.sh")}, args...)...)
	env := []string{
		"PATH=" + w.bin + ":" + os.Getenv("PATH"),
		"HOME=" + w.root,
		"SEPIA_INSTALL_DIR=" + w.root,
		"SEPIA_UPDATE_DIR=" + w.signal,
		"SEPIA_HEALTH_TRIES=2",
		"SEPIA_HEALTH_DELAY=0",
		"FAKE_LOG=" + w.log,
		"FAKE_DIGEST=" + newDigest,
		"FAKE_VERSION=r219.e4f5a6b",
	}
	for key, value := range extra {
		env = append(env, key+"="+value)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (w *watcherTree) calls(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(w.log)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read fake log: %v", err)
	}
	return string(body)
}

// indexOf is where a call appears in the fake log, or -1. The order matters: a snapshot taken after the image moved
// is not a snapshot of the old database.
func (w *watcherTree) indexOf(t *testing.T, call string) int {
	t.Helper()
	lines := strings.Split(w.calls(t), "\n")
	for i, line := range lines {
		if strings.Contains(line, call) {
			return i
		}
	}
	return -1
}

// database is the file the container's database is mounted from, which is what a rollback restores.
func (w *watcherTree) database(t *testing.T) string {
	t.Helper()
	return w.dataFile(t, "sepia.db")
}

// dataFile reads a file under data/, so a test can say which copy it means.
func (w *watcherTree) dataFile(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(w.root, "data", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(body)
}

func (w *watcherTree) heartbeat(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(w.signal, "heartbeat"))
	if err != nil {
		t.Fatalf("read heartbeat: %v", err)
	}
	return strings.TrimSpace(string(body))
}

type availableFile struct {
	Latest          string `json:"latest"`
	LatestDigest    string `json:"latest_digest"`
	CheckedAt       string `json:"checked_at"`
	UpdateAvailable bool   `json:"update_available"`
	Error           string `json:"error"`
}

type resultFile struct {
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	Target     string `json:"target"`
	FinishedAt string `json:"finished_at"`
}

func (w *watcherTree) available(t *testing.T) availableFile {
	t.Helper()
	var got availableFile
	readJSON(t, filepath.Join(w.signal, "available"), &got)
	return got
}

func (w *watcherTree) result(t *testing.T) resultFile {
	t.Helper()
	var got resultFile
	readJSON(t, filepath.Join(w.signal, "result"), &got)
	return got
}

func readJSON(t *testing.T, path string, dst any) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		t.Fatalf("%s is not the JSON the contract names: %v\n%s", path, err, body)
	}
}

func (w *watcherTree) requestGone(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(w.signal, "requested")); !os.IsNotExist(err) {
		t.Error("requested was not cleared, so every later trigger would replay it")
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("%q is not an RFC 3339 instant: %v", value, err)
	}
	return parsed
}

// Happy: the heartbeat is fresh, so the app can say the helper is running.
func TestWatcherWritesHeartbeat(t *testing.T) {
	w := newWatcher(t)
	if _, err := w.run(t, nil, "--heartbeat"); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	beat := mustTime(t, w.heartbeat(t))
	if d := time.Since(beat); d > time.Minute || d < -time.Minute {
		t.Errorf("heartbeat is %v from now", d)
	}
}

// Happy: a check finds the newer digest and names its version, and leaves the request cleared.
func TestWatcherCheckFindsNewer(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "check", "")
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("check: %v", err)
	}
	got := w.available(t)
	if !got.UpdateAvailable {
		t.Error("update_available = false, want true")
	}
	if want := imageRepo + "@" + newDigest; got.LatestDigest != want {
		t.Errorf("latest_digest = %q, want %q", got.LatestDigest, want)
	}
	if got.Latest != "r219.e4f5a6b" {
		t.Errorf("latest = %q, want the version annotation", got.Latest)
	}
	mustTime(t, got.CheckedAt)
	w.requestGone(t)
	mustTime(t, w.heartbeat(t))
}

// Happy: a check with nothing new says so.
func TestWatcherCheckWhenAlreadyPinned(t *testing.T) {
	w := newWatcher(t)
	w.pin(t, newDigest)
	w.request(t, "check", "")
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("check: %v", err)
	}
	if got := w.available(t); got.UpdateAvailable {
		t.Error("update_available = true while .env already pins that digest")
	}
}

// Sad: an unreachable registry is recorded, not reported as up to date.
func TestWatcherCheckWhenRegistryIsDown(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "check", "")
	if _, err := w.run(t, map[string]string{"FAKE_REGISTRY_FAIL": "1"}); err == nil {
		t.Fatal("a failed check exited zero")
	}
	got := w.available(t)
	if got.Error == "" {
		t.Fatal("available carries no error; the panel would say up to date")
	}
	if !strings.Contains(got.Error, "GHCR") {
		t.Errorf("error %q does not name the registry", got.Error)
	}
	if got.UpdateAvailable {
		t.Error("update_available = true after a failed check")
	}
	w.requestGone(t)
}

// Happy: an update fast-forwards the checkout, pins, pulls, recreates and reports done.
func TestWatcherUpdateSucceeds(t *testing.T) {
	w := newWatcher(t)
	target := imageRepo + "@" + newDigest
	w.request(t, "update", target)
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	got := w.result(t)
	if got.Status != "ok" {
		t.Fatalf("status = %q, detail = %q", got.Status, got.Detail)
	}
	if got.Target != target {
		t.Errorf("target = %q, want %q", got.Target, target)
	}
	mustTime(t, got.FinishedAt)
	if want := target; w.pinned() != want {
		t.Errorf(".env pins %q, want %q", w.pinned(), want)
	}
	calls := w.calls(t)
	for _, want := range []string{"pull --ff-only origin main", "compose pull sepia", "compose up -d --force-recreate --no-deps sepia"} {
		if !strings.Contains(calls, want) {
			t.Errorf("commands did not run %q:\n%s", want, calls)
		}
	}
	w.requestGone(t)
}

// Happy: an update with no target resolves the latest digest itself.
func TestWatcherUpdateResolvesWithoutATarget(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", "")
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := w.result(t); got.Status != "ok" {
		t.Fatalf("status = %q, detail = %q", got.Status, got.Detail)
	}
	if want := imageRepo + "@" + newDigest; w.pinned() != want {
		t.Errorf(".env pins %q, want %q", w.pinned(), want)
	}
}

// Bad: a target from another repository (or not a digest at all) is refused before anything is touched.
func TestWatcherRefusesAForeignTarget(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", "ghcr.io/someone-else/sepia@"+brokenDigest)
	if _, err := w.run(t, nil); err == nil {
		t.Fatal("a foreign image was accepted")
	}
	got := w.result(t)
	if got.Status != "failed" || !strings.Contains(got.Detail, "refused") {
		t.Errorf("result = %+v, want a refusal", got)
	}
	if calls := w.calls(t); strings.Contains(calls, "compose") {
		t.Errorf("docker ran for a refused target:\n%s", calls)
	}
	if w.pinned() != imageRepo+"@"+oldDigest {
		t.Error(".env moved for a refused target")
	}
	w.requestGone(t)
}

// Bad: a checkout that cannot fast-forward fails the update before the image is touched.
func TestWatcherUpdateWhenGitFails(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	if _, err := w.run(t, map[string]string{"FAKE_GIT_FAIL": "1"}); err == nil {
		t.Fatal("a failed install exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" || !strings.Contains(got.Detail, "checkout") {
		t.Errorf("result = %+v, want a checkout failure", got)
	}
	if calls := w.calls(t); strings.Contains(calls, "compose pull") {
		t.Errorf("the image was pulled after the checkout failed:\n%s", calls)
	}
	if w.pinned() != imageRepo+"@"+oldDigest {
		t.Error(".env moved after a failed checkout")
	}
	w.requestGone(t)
}

// Sad: the new container never passes its health check, so the previous image is put back and the result says so.
func TestWatcherUpdateRollsBackOnAFailedHealthCheck(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+brokenDigest)
	_, err := w.run(t, map[string]string{
		"FAKE_HEALTH":         "by-env",
		"FAKE_HEALTHY_DIGEST": oldDigest,
	})
	if err == nil {
		t.Fatal("a failed health check exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" {
		t.Fatalf("status = %q, want failed", got.Status)
	}
	if !strings.Contains(got.Detail, "previous version is running again") {
		t.Errorf("detail = %q, want the rollback sentence", got.Detail)
	}
	if want := imageRepo + "@" + oldDigest; w.pinned() != want {
		t.Errorf(".env pins %q, want the previous image %q", w.pinned(), want)
	}
	if ups := strings.Count(w.calls(t), "compose up"); ups != 2 {
		t.Errorf("docker compose up ran %d times, want 2 (new, then rollback)", ups)
	}
	w.requestGone(t)
}

// Sad, and worse: the rollback fails too, so the result does not claim the old version came back.
func TestWatcherUpdateRollbackCanFailToo(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+brokenDigest)
	if _, err := w.run(t, map[string]string{"FAKE_HEALTH": "fail"}); err == nil {
		t.Fatal("a failed health check exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" {
		t.Fatalf("status = %q, want failed", got.Status)
	}
	if !strings.Contains(got.Detail, "may be down") {
		t.Errorf("detail = %q, want the rollback-also-failed sentence", got.Detail)
	}
}

// Happy: the app is asked for a database snapshot before anything changes. The order is the point: a snapshot taken
// after the checkout moved or the digest was pinned is not a snapshot of the database the update is about to open.
func TestWatcherSnapshotsBeforeAnythingChanges(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	snapshot := w.indexOf(t, "compose exec -T sepia /sepia snapshot")
	if snapshot < 0 {
		t.Fatalf("the app was never asked for a snapshot:\n%s", w.calls(t))
	}
	for _, after := range []string{"git pull", "compose pull sepia", "compose up"} {
		if at := w.indexOf(t, after); at >= 0 && at < snapshot {
			t.Errorf("%q ran before the snapshot", after)
		}
	}
}

// Bad: a snapshot that fails refuses the update and changes nothing at all: no pull, no new pin, no new container.
func TestWatcherRefusesWhenTheSnapshotFails(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	if _, err := w.run(t, map[string]string{"FAKE_SNAPSHOT_FAIL": "1"}); err == nil {
		t.Fatal("an update without a snapshot exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" || !strings.Contains(got.Detail, "nothing was changed") {
		t.Errorf("result = %+v, want a refusal that changed nothing", got)
	}
	calls := w.calls(t)
	for _, unwanted := range []string{"git pull", "compose pull", "compose up"} {
		if strings.Contains(calls, unwanted) {
			t.Errorf("%q ran after the snapshot failed:\n%s", unwanted, calls)
		}
	}
	if want := imageRepo + "@" + oldDigest; w.pinned() != want {
		t.Errorf(".env pins %q, want the previous image %q", w.pinned(), want)
	}
	w.requestGone(t)
}

// Bad: the command said it worked but wrote nothing, which is the shape a half-mounted data directory has.
func TestWatcherRefusesAMissingSnapshotFile(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	if _, err := w.run(t, map[string]string{"FAKE_SNAPSHOT_MISSING": "1"}); err == nil {
		t.Fatal("an update with no snapshot file exited zero")
	}
	if got := w.result(t); got.Status != "failed" {
		t.Errorf("status = %q, want failed", got.Status)
	}
	if calls := w.calls(t); strings.Contains(calls, "compose pull") {
		t.Errorf("the image was pulled without a snapshot:\n%s", calls)
	}
	w.requestGone(t)
}

// Sad: the new image migrates the database and then fails its health check. The rollback puts the previous image back
// and the snapshot with it, so the older binary never reads a newer schema.
func TestWatcherRestoresTheSnapshotOnRollback(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+brokenDigest)
	_, err := w.run(t, map[string]string{
		"FAKE_HEALTH":         "by-env",
		"FAKE_HEALTHY_DIGEST": oldDigest,
		"FAKE_MIGRATE":        "1",
		"FAKE_MIGRATE_NOT":    oldDigest,
	})
	if err == nil {
		t.Fatal("a failed health check exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" || !strings.Contains(got.Detail, "previous version is running again") {
		t.Fatalf("result = %+v, want a rollback", got)
	}
	if database := w.database(t); database != "older schema" {
		t.Errorf("data/sepia.db holds %q after the rollback, want the snapshot", database)
	}
	for _, side := range []string{"sepia.db-wal", "sepia.db-shm"} {
		if _, err := os.Stat(filepath.Join(w.root, "data", side)); !os.IsNotExist(err) {
			t.Errorf("%s survived the rollback; SQLite would replay it over the restored file", side)
		}
	}
	if want := imageRepo + "@" + oldDigest; w.pinned() != want {
		t.Errorf(".env pins %q, want the previous image %q", w.pinned(), want)
	}
	// The stop is what makes the copy safe: a database cannot be swapped under an open connection.
	if w.indexOf(t, "compose stop sepia") < 0 {
		t.Errorf("the container was not stopped before the database was replaced:\n%s", w.calls(t))
	}
	// The database the rollback replaced is kept, WAL and all, because the app keeps serving between the snapshot and
	// the new container's start: a review saved in that window exists only in this copy.
	if kept := w.dataFile(t, filepath.Join("backups", "pre-rollback.db")); kept != "newer schema" {
		t.Errorf("the database from before the rollback was not kept, it holds %q", kept)
	}
	if wal := w.dataFile(t, filepath.Join("backups", "pre-rollback.db-wal")); wal != "newer wal" {
		t.Errorf("the kept database lost its WAL, so commits that had not been checkpointed are gone: %q", wal)
	}
	if !strings.Contains(got.Detail, "pre-rollback.db") {
		t.Errorf("detail = %q, does not say where the kept database is", got.Detail)
	}
}

// Bad: the database as it is cannot be kept, so the snapshot is not restored over it. Her latest words are in the
// live file; an older schema is a worse outcome than a database that needs the watcher's journal and a hand.
func TestWatcherRefusesToRestoreWhenTheCurrentDatabaseCannotBeKept(t *testing.T) {
	w := newWatcher(t)
	// A directory under the kept copy's name is what a full or oddly owned backups directory looks like from here:
	// every attempt to write the copy fails.
	if err := os.MkdirAll(filepath.Join(w.root, "data", "backups", "pre-rollback.db"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	w.request(t, "update", imageRepo+"@"+brokenDigest)
	_, err := w.run(t, map[string]string{
		"FAKE_HEALTH":         "by-env",
		"FAKE_HEALTHY_DIGEST": oldDigest,
		"FAKE_MIGRATE":        "1",
		"FAKE_MIGRATE_NOT":    oldDigest,
	})
	if err == nil {
		t.Fatal("a failed health check exited zero")
	}
	got := w.result(t)
	if got.Status != "failed" || !strings.Contains(got.Detail, "could not be restored") {
		t.Fatalf("result = %+v, want an honest refusal to restore", got)
	}
	// The migrated database is still the live one: the restore did not delete her words.
	if database := w.database(t); database != "newer schema" {
		t.Errorf("data/sepia.db holds %q, want the live database left alone", database)
	}
	if want := imageRepo + "@" + oldDigest; w.pinned() != want {
		t.Errorf(".env pins %q, want the previous image %q", w.pinned(), want)
	}
}

// The first update after the snapshot command landed runs an image that does not have it. Refusing would leave the
// board unable to update itself ever again, so an unknown command is the one failure that proceeds, and says so.
func TestWatcherUpdatesAnImageWithoutTheSnapshotCommand(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	out, err := w.run(t, map[string]string{"FAKE_NO_SNAPSHOT_CMD": "1"})
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if got := w.result(t); got.Status != "ok" {
		t.Fatalf("status = %q, detail = %q", got.Status, got.Detail)
	}
	if !strings.Contains(out, "no snapshot command") {
		t.Errorf("the log does not say why no snapshot was taken:\n%s", out)
	}
}

// If the app is not running there is no database to snapshot, and the update may be the fix. Warbler has the same rule.
func TestWatcherSkipsTheSnapshotWhenTheAppIsNotRunning(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+newDigest)
	if _, err := w.run(t, map[string]string{"FAKE_RUNNING": "false"}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := w.result(t); got.Status != "ok" {
		t.Fatalf("status = %q, detail = %q", got.Status, got.Detail)
	}
	if calls := w.calls(t); strings.Contains(calls, "compose exec") {
		t.Errorf("the app was asked to snapshot while it was not running:\n%s", calls)
	}
}

// Happy, and honest: asking for the image that already runs installs nothing.
func TestWatcherUpdateSkipsTheSameImage(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "update", imageRepo+"@"+oldDigest)
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got := w.result(t); got.Status != "skipped" {
		t.Errorf("status = %q, want skipped", got.Status)
	}
	if calls := w.calls(t); strings.Contains(calls, "compose up") {
		t.Errorf("docker ran for an image that already runs:\n%s", calls)
	}
	w.requestGone(t)
}

// Happy: a restart recreates the container without pulling anything.
func TestWatcherRestartDoesNotPull(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "restart", "")
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("restart: %v", err)
	}
	if got := w.result(t); got.Status != "ok" {
		t.Fatalf("status = %q, detail = %q", got.Status, got.Detail)
	}
	calls := w.calls(t)
	if !strings.Contains(calls, "compose up") {
		t.Errorf("restart did not recreate the container:\n%s", calls)
	}
	if strings.Contains(calls, "compose pull") || strings.Contains(calls, "git pull") {
		t.Errorf("restart pulled something:\n%s", calls)
	}
}

// Bad: a request that cannot be read is refused and cleared rather than replayed forever.
func TestWatcherRefusesAMalformedRequest(t *testing.T) {
	w := newWatcher(t)
	w.request(t, "explode", "whatever")
	if _, err := w.run(t, nil); err == nil {
		t.Fatal("a malformed request exited zero")
	}
	if got := w.result(t); got.Status != "failed" {
		t.Errorf("status = %q, want failed", got.Status)
	}
	w.requestGone(t)
}

// The timer's backstop: no request means a check, so availability stays fresh without installing anything.
func TestWatcherTimerChecksWhenNothingIsQueued(t *testing.T) {
	w := newWatcher(t)
	if _, err := w.run(t, nil); err != nil {
		t.Fatalf("backstop: %v", err)
	}
	if got := w.available(t); got.LatestDigest == "" {
		t.Error("the backstop did not write available")
	}
	if calls := w.calls(t); strings.Contains(calls, "compose up") {
		t.Errorf("the backstop installed something:\n%s", calls)
	}
}

// fakes returns the scripted commands the watcher calls. Every one records into FAKE_LOG so a test can assert what
// ran, and reads its outcome from an environment variable so a failure is one line away.
func fakes() map[string]string {
	return map[string]string{
		"timeout": "#!/usr/bin/env bash\nshift\nexec \"$@\"\n",
		"flock":   "#!/usr/bin/env bash\nexit 0\n",
		"git": "#!/usr/bin/env bash\nprintf 'git %s\\n' \"$*\" >>\"$FAKE_LOG\"\n" +
			"if [ \"${FAKE_GIT_FAIL:-0}\" = 1 ]; then echo 'fatal: not possible to fast-forward' >&2; exit 1; fi\nexit 0\n",
		"docker": `#!/usr/bin/env bash
printf 'docker %s\n' "$*" >>"$FAKE_LOG"
case "$*" in
  'compose exec -T sepia /sepia snapshot'*)
    # The app's own snapshot command. The file it writes is the one rollback restores.
    [ "${FAKE_NO_SNAPSHOT_CMD:-0}" = 1 ] && { echo 'sepia: unknown command "snapshot"' >&2; exit 2; }
    [ "${FAKE_SNAPSHOT_FAIL:-0}" = 1 ] && { echo 'sepia: backup: the database is locked' >&2; exit 1; }
    [ "${FAKE_SNAPSHOT_MISSING:-0}" = 1 ] && exit 0
    mkdir -p "${SEPIA_INSTALL_DIR:?}/data/backups"
    printf 'older schema' >"${SEPIA_INSTALL_DIR:?}/data/backups/pre-update.db"
    exit 0 ;;
  'compose ps'*)
    echo 'cid-sepia'
    exit 0 ;;
  'inspect '*)
    echo "${FAKE_RUNNING:-true}"
    exit 0 ;;
  'compose stop'*)
    exit 0 ;;
  'compose pull'*)
    [ "${FAKE_PULL_FAIL:-0}" = 1 ] && { echo 'pull access denied' >&2; exit 1; }
    exit 0 ;;
  'compose up'*)
    # The new image runs its migrations against the database: the change a rollback has to undo. Any pinned image
    # other than the old one is "the new image", because a test can name the broken digest as the target.
    if [ "${FAKE_MIGRATE:-0}" = 1 ] && ! grep -q "${FAKE_MIGRATE_NOT:-nothing}" "${SEPIA_INSTALL_DIR:?}/.env" 2>/dev/null; then
      printf 'newer schema' >"${SEPIA_INSTALL_DIR:?}/data/sepia.db"
    fi
    [ "${FAKE_UP_FAIL:-0}" = 1 ] && { echo 'port is already allocated' >&2; exit 1; }
    exit 0 ;;
  'compose logs'*)
    echo 'sepia: config: unknown key'
    exit 0 ;;
esac
exit 0
`,
		"curl": `#!/usr/bin/env bash
printf 'curl %s\n' "$*" >>"$FAKE_LOG"
url="${!#}"
head=0
for arg in "$@"; do case "$arg" in -*I*) head=1 ;; esac; done
case "$url" in
  *"/token?"*)
    if [ "${FAKE_REGISTRY_FAIL:-0}" = 1 ]; then echo 'curl: (6) Could not resolve host: ghcr.io' >&2; exit 6; fi
    printf '{"token":"fake-token"}'
    ;;
  *"/manifests/latest"*)
    if [ "$head" = 1 ]; then
      printf 'HTTP/2 200\r\ndocker-content-digest: %s\r\n\r\n' "${FAKE_DIGEST:?}"
    else
      # GHCR writes pretty-printed JSON, with a space after the colon. The watcher has to read that shape.
      printf '{\n  "annotations": {\n    "org.opencontainers.image.version": "%s"\n  }\n}' "${FAKE_VERSION:-r219.e4f5a6b}"
    fi
    ;;
  *"/healthz"*)
    case "${FAKE_HEALTH:-ok}" in
      ok) printf '{"status":"ok","version":"r1"}' ;;
      by-env) if grep -q "${FAKE_HEALTHY_DIGEST:?}" .env; then printf '{"status":"ok"}'; else exit 22; fi ;;
      *) exit 22 ;;
    esac
    ;;
  *) exit 22 ;;
esac
`,
	}
}

// The one installed board predates the compose/ -> deploy/ rename, and its units still name compose/watcher/update.sh.
// A unit whose ExecStart does not exist writes no result, so the board would stop updating and stop backing up with
// nothing on the screen to say why. These shims are why that cannot happen; this test runs one of them for real.
func TestComposeShimsForwardToTheDeployScripts(t *testing.T) {
	signal := t.TempDir()
	shim := filepath.Join("..", "..", "compose", "watcher", "update.sh")
	cmd := exec.CommandContext(context.Background(), "bash", shim, "--heartbeat")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"SEPIA_UPDATE_DIR=" + signal,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the watcher shim did not run: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(signal, "heartbeat")); err != nil {
		t.Errorf("the shim forwarded nothing: the real watcher wrote no heartbeat (%v)", err)
	}

	// The backup shim is the same three lines, and running it would want sqlite3 and rclone, so it is checked by its
	// target rather than by a receipt.
	backup, err := os.ReadFile(filepath.Join("..", "..", "compose", "backup", "backup.sh"))
	if err != nil {
		t.Fatalf("read the backup shim: %v", err)
	}
	if !strings.Contains(string(backup), "deploy/backup/backup.sh") {
		t.Error("compose/backup/backup.sh no longer forwards to deploy/backup/backup.sh")
	}
}
