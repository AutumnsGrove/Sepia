package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/AutumnsGrove/sepia/internal/config"
)

// The deployment is code too: a compose file that quietly publishes a port or mounts the Docker socket is a
// change nobody would notice in a Go diff. These checks are the ones docs/STANDARDS.md 6 and docs/BUILD.md 2
// promise, asserted against the file that actually ships.

func repoFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", name)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(body)
}

// composeServices parses docker-compose.yml into the map a check can look at.
func composeServices(t *testing.T) map[string]any {
	t.Helper()
	var doc struct {
		Services map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(repoFile(t, "docker-compose.yml")), &doc); err != nil {
		t.Fatalf("docker-compose.yml is not YAML: %v", err)
	}
	if len(doc.Services) == 0 {
		t.Fatal("docker-compose.yml has no services")
	}
	return doc.Services
}

func service(t *testing.T) map[string]any {
	t.Helper()
	svc, ok := composeServices(t)["sepia"]
	if !ok {
		t.Fatal("docker-compose.yml has no sepia service")
	}
	m, ok := svc.(map[string]any)
	if !ok {
		t.Fatal("the sepia service is not a mapping")
	}
	return m
}

func TestComposeIsHardened(t *testing.T) {
	svc := service(t)

	// Host networking is the S13 decision: the container's loopback is the potato's, so config.Load's loopback
	// rule stays literally true and the watcher reaches the same 127.0.0.1:8893 as every other app.
	if got := svc["network_mode"]; got != "host" {
		t.Errorf("network_mode = %v, want host", got)
	}
	// Bad: a published port alongside host networking is ignored by Docker and hides the fact that the host
	// boundary is the only one. One or the other, never both.
	if _, ok := svc["ports"]; ok {
		t.Error("the sepia service publishes ports; host networking already uses the host's loopback")
	}
	// Sad: a writable root filesystem turns a bug in the service into a change on the board.
	if got := svc["read_only"]; got != true {
		t.Errorf("read_only = %v, want true", got)
	}
	if caps, ok := svc["cap_drop"].([]any); !ok || !slices.Contains(caps, any("ALL")) {
		t.Errorf("cap_drop = %v, want [ALL]", svc["cap_drop"])
	}
	opts, _ := svc["security_opt"].([]any)
	if !slices.Contains(opts, any("no-new-privileges:true")) {
		t.Errorf("security_opt = %v, want no-new-privileges:true", svc["security_opt"])
	}
	// House standard 2.17 (issue #109): a 2 GB board cannot absorb a runaway container. Parse the sizes
	// rather than trusting a non-empty string: an invalid size would fail only at update time, and a
	// memswap_limit no larger than mem_limit leaves no swap headroom at all.
	memLimit := composeBytes(t, "mem_limit", svc["mem_limit"])
	memswapLimit := composeBytes(t, "memswap_limit", svc["memswap_limit"])
	if memLimit > 0 && memswapLimit > 0 && memswapLimit <= memLimit {
		t.Errorf("memswap_limit (%d bytes) must exceed mem_limit (%d bytes) so there is swap headroom", memswapLimit, memLimit)
	}
	// The container never touches Docker (docs/UPDATE.md). A socket mount here would undo the whole design.
	for _, vol := range mounts(t, svc) {
		if strings.Contains(vol, "docker.sock") {
			t.Errorf("volume %q mounts the Docker socket into the container", vol)
		}
	}
	// The image and the ids are pinned in .env, which is also what the watcher rewrites on an update.
	image, _ := svc["image"].(string)
	if !strings.Contains(image, "${SEPIA_IMAGE") {
		t.Errorf("image = %q, want ${SEPIA_IMAGE...} from .env", image)
	}
	user, _ := svc["user"].(string)
	if !strings.Contains(user, "SEPIA_UID") || !strings.Contains(user, "SEPIA_GID") {
		t.Errorf("user = %q, want the uid and gid .env carries", user)
	}
}

// parseComposeBytes parses a Compose byte size (a number with an optional b, k, m or g suffix,
// optionally followed by b; powers of 1024 as Compose uses).
func parseComposeBytes(raw string) (int64, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	i := 0
	for i < len(raw) && ((raw[i] >= '0' && raw[i] <= '9') || raw[i] == '.') {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("not a byte size")
	}
	n, err := strconv.ParseFloat(raw[:i], 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("not a positive byte size")
	}
	multipliers := map[string]float64{
		"": 1, "b": 1,
		"k": 1024, "kb": 1024,
		"m": 1024 * 1024, "mb": 1024 * 1024,
		"g": 1024 * 1024 * 1024, "gb": 1024 * 1024 * 1024,
	}
	mult, ok := multipliers[raw[i:]]
	if !ok {
		return 0, fmt.Errorf("unknown byte suffix %q", raw[i:])
	}
	return int64(n * mult), nil
}

// composeBytes parses a Compose byte size and reports a missing or invalid value as a test failure.
func composeBytes(t *testing.T, field string, value any) int64 {
	t.Helper()
	raw, ok := value.(string)
	if !ok || strings.TrimSpace(raw) == "" {
		t.Errorf("%s = %v, want a byte size such as 128m", field, value)
		return 0
	}
	n, err := parseComposeBytes(raw)
	if err != nil {
		t.Errorf("%s = %q: %v", field, raw, err)
		return 0
	}
	return n
}

func TestParseComposeBytes(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int64
		ok   bool
	}{
		{"128m", 128 * 1024 * 1024, true},
		{"192M", 192 * 1024 * 1024, true},
		{"4096k", 4096 * 1024, true},
		{"1.5g", int64(1.5 * 1024 * 1024 * 1024), true},
		{"banana", 0, false},
		{"", 0, false},
		{"-1m", 0, false},
		{"128x", 0, false},
	} {
		got, err := parseComposeBytes(tc.raw)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("parseComposeBytes(%q) = (%d, %v), want (%d, nil)", tc.raw, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Errorf("parseComposeBytes(%q) = (%d, nil), want an error", tc.raw, got)
		}
	}
}

// mounts returns the service's volume lines as strings. Both the short string form and the long mapping form are
// accepted, because compose allows either and a check that misses one is not a check.
func mounts(t *testing.T, svc map[string]any) []string {
	t.Helper()
	raw, ok := svc["volumes"].([]any)
	if !ok {
		t.Fatal("the sepia service mounts nothing; the data directory and the signal directory must persist")
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		switch v := entry.(type) {
		case string:
			out = append(out, v)
		case map[string]any:
			source, _ := v["source"].(string)
			target, _ := v["target"].(string)
			readOnly, _ := v["read_only"].(bool)
			line := source + ":" + target
			if readOnly {
				line += ":ro"
			}
			out = append(out, line)
		default:
			t.Fatalf("volume entry %v is neither a string nor a mapping", entry)
		}
	}
	return out
}

func TestComposeMountsWhatTheAppNeeds(t *testing.T) {
	svc := service(t)
	got := mounts(t, svc)

	// Happy: the tree, the config and the signal directory are the three paths the service actually uses.
	for _, want := range []string{"./data:/data", "./config:/config:ro", ":/update-signal"} {
		found := slices.ContainsFunc(got, func(v string) bool { return strings.Contains(v, want) })
		if !found {
			t.Errorf("volumes %v are missing %q", got, want)
		}
	}

	// The config tree is read-only: it is shipped in the checkout and the app never writes to it.
	for _, v := range got {
		if strings.Contains(v, ":/config") && !strings.HasSuffix(v, ":ro") {
			t.Errorf("volume %q mounts config writable; it is a shipped tree", v)
		}
	}
}

// TestComposeEnvironmentIsKnownConfig feeds every SEPIA_ key the compose file passes to config.Load. A typo in
// the passthrough list would otherwise be a container that starts, ignores one setting, and reports healthy.
func TestComposeEnvironmentIsKnownConfig(t *testing.T) {
	svc := service(t)
	env, ok := svc["environment"].(map[string]any)
	if !ok || len(env) == 0 {
		t.Fatal("the sepia service passes no environment; the container cannot find its data directory")
	}
	var environ []string
	for key, value := range env {
		s := ""
		if text, ok := value.(string); ok {
			s = text
			// A compose placeholder is not a value config.Load can judge, and the defaults are what it
			// resolves to.
			if strings.Contains(text, "${") {
				s = ""
			}
		}
		environ = append(environ, key+"="+s)
	}
	if _, err := config.Load(environ); err != nil {
		t.Fatalf("the compose environment is not one config.Load accepts: %v", err)
	}
}

func TestImageRunsUnprivileged(t *testing.T) {
	dockerfile := repoFile(t, "Dockerfile")

	// Happy: the runtime stage is distroless and declares a non-root user, so a compose override is a pin rather
	// than the only thing standing between the service and root.
	if !strings.Contains(dockerfile, "gcr.io/distroless/static-debian12:nonroot") {
		t.Error("the final stage is not distroless static nonroot")
	}
	if !strings.Contains(dockerfile, "USER nonroot:nonroot") {
		t.Error("the final stage does not declare USER nonroot:nonroot")
	}
	// Bad: a shell in the image is a shell to keep patched, and Sepia needs none.
	if strings.Contains(dockerfile, "apk add") || strings.Contains(dockerfile, "apt-get") {
		t.Error("the image installs packages at runtime; the binary needs nothing")
	}
	// The frontend and Go stages build for the runner, not the target, so a multi-arch publish compiles twice.
	if strings.Count(dockerfile, "FROM --platform=$BUILDPLATFORM") != 2 {
		t.Error("the web and build stages must be pinned to $BUILDPLATFORM")
	}
}

// TestSignalFilesAreNeverCommitted: signal files carry a timestamp and an image digest, and a stale one in the
// repository would be picked up by a fresh checkout.
func TestSignalFilesAreNeverCommitted(t *testing.T) {
	ignore := repoFile(t, ".gitignore")
	for _, want := range []string{"update-signal/", ".env"} {
		if !slices.ContainsFunc(strings.Split(ignore, "\n"), func(line string) bool {
			// A leading slash anchors the path to the repository root and is still the same ignore rule.
			return strings.TrimPrefix(strings.TrimSpace(line), "/") == want
		}) {
			t.Errorf(".gitignore does not ignore %q", want)
		}
	}
}

// TestPublishWorkflow: the workflow that puts an image on GHCR is the supply chain the watcher installs. Its
// trigger, permissions and pinning are promises docs/CI.md 2 and 4 make, so they are checked here rather than
// trusted to review.
func TestPublishWorkflow(t *testing.T) {
	var doc struct {
		On struct {
			Push struct {
				Branches []string `yaml:"branches"`
			} `yaml:"push"`
			PullRequest any `yaml:"pull_request"`
		} `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Concurrency struct {
			CancelInProgress bool `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Uses string         `yaml:"uses"`
				Run  string         `yaml:"run"`
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(repoFile(t, ".github/workflows/docker-publish.yml")), &doc); err != nil {
		t.Fatalf("docker-publish.yml is not YAML: %v", err)
	}

	// Happy: main only. A pull request must never be able to push an image, because a fork's code would be in it.
	if want := []string{"main"}; !slices.Equal(doc.On.Push.Branches, want) {
		t.Errorf("push branches = %v, want %v", doc.On.Push.Branches, want)
	}
	if doc.On.PullRequest != nil {
		t.Error("the publish workflow also runs on pull_request")
	}
	// Bad: an interrupted multi-arch push can leave a partial manifest, so a later run queues instead of winning.
	if doc.Concurrency.CancelInProgress {
		t.Error("concurrency cancels in progress; an interrupted push can leave a partial manifest")
	}

	var packages, contents bool
	var platforms string
	var sbom bool
	var trivy bool
	trivyAt, latestAt := -1, -1
	var stepNo int
	for name, job := range doc.Jobs {
		perms := job.Permissions
		if perms == nil {
			perms = doc.Permissions
		}
		packages = packages || perms["packages"] == "write"
		contents = contents || perms["contents"] == "read"
		for _, step := range job.Steps {
			stepNo++
			action, _, _ := strings.Cut(step.Uses, "@")
			if step.Uses != "" && !pinnedAction(step.Uses) {
				t.Errorf("job %s uses %s; every action is pinned by a full commit sha", name, step.Uses)
			}
			switch action {
			case "docker/build-push-action":
				if got, _ := step.With["platforms"].(string); !strings.Contains(got, "linux/arm64") {
					t.Errorf("build platforms = %q, want linux/arm64 for the potato", got)
				} else {
					platforms = got
				}
				sbom, _ = step.With["sbom"].(bool)
				// The moving tag must not exist until Trivy has passed: the watcher resolves it, and an
				// unscanned image behind it would be installable by one tap.
				if tags, _ := step.With["tags"].(string); strings.Contains(tags, ":latest") {
					t.Errorf("the build pushes :latest before the scan; tags = %q", tags)
				}
			case "aquasecurity/trivy-action":
				trivy = true
				trivyAt = stepNo
				if got, _ := step.With["severity"].(string); !strings.Contains(got, "CRITICAL") {
					t.Errorf("trivy severity = %q, want CRITICAL", got)
				}
				if got, _ := step.With["exit-code"].(string); got != "1" {
					t.Errorf("trivy exit-code = %q, want 1", got)
				}
			}
			if strings.Contains(step.Run, "imagetools create") && strings.Contains(step.Run, ":latest") {
				latestAt = stepNo
			}
			// The pinned reference must be the digest :latest resolves to, not the build's: moving the tag
			// writes a new index, and a .env pinned to the old digest would look like an update forever.
			if strings.Contains(step.Run, "GITHUB_STEP_SUMMARY") {
				if !strings.Contains(step.Run, "steps.latest.outputs.digest") {
					t.Error("the summary does not print the digest :latest resolves to")
				}
				if strings.Contains(step.Run, "steps.build.outputs.digest") {
					t.Error("the summary prints the build digest, which is not the one :latest will resolve to")
				}
			}
		}
	}
	if latestAt < 0 {
		t.Error("nothing moves :latest, so the moving tag would never point at a new build")
	}
	// The scan gates the moving tag, not just the summary.
	if trivyAt < 0 || latestAt < trivyAt {
		t.Errorf(":latest is moved at step %d but Trivy runs at step %d; the scan must come first", latestAt, trivyAt)
	}
	if !packages || !contents {
		t.Errorf("permissions = %v, want contents read and packages write", doc.Permissions)
	}
	if platforms == "" {
		t.Error("nothing builds an image")
	}
	if !sbom {
		t.Error("the build does not generate an SBOM")
	}
	if !trivy {
		t.Error("the image is not scanned before it is used")
	}
}

// pinnedAction reports whether uses is name@<40 hex>. A tag can move; a commit cannot.
func pinnedAction(uses string) bool {
	_, ref, ok := strings.Cut(uses, "@")
	if !ok || len(ref) != 40 {
		return false
	}
	for _, r := range ref {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// TestHostScriptsAreExecutable: both units run their script by path, so a checkout where the file is mode 644 fails
// at the first tick with 203/EXEC and no backup ever runs. Git records the mode, so this is the deployed mode.
func TestHostScriptsAreExecutable(t *testing.T) {
	for _, path := range []string{
		filepath.Join("..", "..", "deploy", "backup", "backup.sh"),
		filepath.Join("..", "..", "deploy", "watcher", "update.sh"),
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("%s is mode %o; systemd runs it directly and would fail with 203/EXEC", path, info.Mode().Perm())
		}
	}
}

// TestSystemdUnits: installing the watcher and the backup means copying these eight files and substituting two
// placeholders. A unit that runs as root, has no bound, or points at a service that no longer exists is a silent
// outage on the board.
func TestSystemdUnits(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "systemd")
	update := repoFile(t, filepath.Join("deploy", "systemd", "sepia-update.service"))
	path := repoFile(t, filepath.Join("deploy", "systemd", "sepia-update.path"))
	updateTimer := repoFile(t, filepath.Join("deploy", "systemd", "sepia-update.timer"))
	beatService := repoFile(t, filepath.Join("deploy", "systemd", "sepia-heartbeat.service"))
	beatTimer := repoFile(t, filepath.Join("deploy", "systemd", "sepia-heartbeat.timer"))
	backupService := repoFile(t, filepath.Join("deploy", "systemd", "sepia-backup.service"))
	backupPath := repoFile(t, filepath.Join("deploy", "systemd", "sepia-backup.path"))
	backupTimer := repoFile(t, filepath.Join("deploy", "systemd", "sepia-backup.timer"))

	if !strings.Contains(update, "User=@USER@") {
		t.Error("the update service does not name a user; systemd would run it as root")
	}
	if strings.Contains(update, "User=root") {
		t.Error("the update service runs as root")
	}
	if !strings.Contains(update, "TimeoutStartSec=") {
		t.Error("the update service has no start timeout")
	}
	// resolve 60 + git 60 + pull 300 + up 60 + two health polls at 40x(6+3) = 720 + logs 20 = 1280s. The bound
	// must stay above that, or systemd kills the script mid-rollback and the result is never written.
	if !strings.Contains(update, "TimeoutStartSec=1800") {
		t.Error("TimeoutStartSec is not the 1800s the script's own bounds need")
	}
	if !strings.Contains(update, "update.sh") || !strings.Contains(update, "@INSTALL_DIR@") {
		t.Error("the update service does not run the installed script")
	}
	if !strings.Contains(path, "PathExists=@INSTALL_DIR@/update-signal/requested") ||
		!strings.Contains(path, "Unit=sepia-update.service") {
		t.Error("the path unit does not watch the request file or does not name the update service")
	}
	if !strings.Contains(updateTimer, "Unit=sepia-update.service") {
		t.Error("the backstop timer does not name the update service")
	}
	if !strings.Contains(beatService, "update.sh --heartbeat") {
		t.Error("the heartbeat service does not run the heartbeat subcommand")
	}
	if !strings.Contains(beatTimer, "OnUnitActiveSec=1min") {
		t.Error("the heartbeat is not refreshed every minute")
	}
	// The backup runs as her too, and its bound is above the script's own: sqlite3 120s plus two syncs and two
	// read-backs at 600s each.
	if !strings.Contains(backupService, "User=@USER@") || strings.Contains(backupService, "User=root") {
		t.Error("the backup service does not run as the operator")
	}
	if !strings.Contains(backupService, "TimeoutStartSec=2700") {
		t.Error("TimeoutStartSec is not the 2700s the backup script's own bounds need")
	}
	if !strings.Contains(backupService, "backup.sh") || !strings.Contains(backupService, "@INSTALL_DIR@") {
		t.Error("the backup service does not run the installed script")
	}
	if !strings.Contains(backupTimer, "OnCalendar=") || !strings.Contains(backupTimer, "Persistent=true") {
		t.Error("the backup timer is not a nightly calendar entry that catches up after downtime")
	}
	if !strings.Contains(backupTimer, "Unit=sepia-backup.service") {
		t.Error("the backup timer does not name the backup service")
	}
	if !strings.Contains(backupPath, "PathExists=@INSTALL_DIR@/update-signal/backup-requested") ||
		!strings.Contains(backupPath, "Unit=sepia-backup.service") {
		t.Error("the backup path unit does not watch the request file or does not name the backup service")
	}
	// Every one of the eight files is an installed artifact; a missing one is an install that half happened.
	for _, name := range []string{
		"sepia-update.path", "sepia-update.service", "sepia-update.timer",
		"sepia-heartbeat.service", "sepia-heartbeat.timer",
		"sepia-backup.path", "sepia-backup.service", "sepia-backup.timer",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("deploy/systemd is missing %s: %v", name, err)
		}
	}
}
