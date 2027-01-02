package action_test

// The check as a pipeline runs it on a change request. The Pipeline checks out
// the head of the change and runs
//
//	sh <eulerchecker>/action/check.sh
//
// in that checkout, with the environment GitHub Actions gives a pull_request
// run and the inputs
//
//	EULERCHECKER_VERSION                    the exact version to fetch and run
//	EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL  the label that marks "no behaviour change"
//	EULERCHECKER_TESTS_ONLY_LABEL           the label that marks "tests only"
//
// and the address of this project's releases, which action.yml writes itself
//
//	EULERCHECKER_RELEASES_SERVER
//
// The run is the one check: it passes when the script exits 0 and fails
// otherwise. What the Reviewer reads is what the script prints and what it
// writes to GITHUB_STEP_SUMMARY.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	// The programs under test are built by a script. This import makes go
	// test's cache depend on their source too.
	_ "github.com/eulerline/eulerchecker/internal/checker"
)

const (
	checkScript     = "action/check.sh"
	markRules       = "action/mark.jq"   // read by the script beside it
	recordRules     = "action/record.jq" // the same
	version         = "9.8.7"
	noBehaviourMark = "no behaviour change"
	testsOnlyMark   = "tests only"
	configFile      = ".eulerline/eulerchecker.json"
	// releasesVariable is how action.yml hands the script the address of
	// this project's releases.
	releasesVariable = "EULERCHECKER_RELEASES_SERVER"
)

// released holds the programs of this source, built once by the release
// script.
var released struct {
	once   sync.Once
	dir    string
	assets map[string][]byte
	err    error
}

func TestMain(m *testing.M) {
	// The repositories under test must not pick up the machine's git settings.
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	code := m.Run()
	if released.dir != "" {
		os.RemoveAll(released.dir)
	}
	os.Exit(code)
}

func sourceRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// theCheck returns the script the Pipeline runs.
func theCheck(t *testing.T) string {
	t.Helper()
	script := filepath.Join(sourceRoot(t), checkScript)
	// Reading the script and its rules here also makes go test's cache depend
	// on them.
	for _, path := range []string{script, filepath.Join(sourceRoot(t), markRules), filepath.Join(sourceRoot(t), recordRules)} {
		if _, err := os.ReadFile(path); err != nil {
			t.Fatalf("the Pipeline has no way to run the check on a change request: %v", err)
		}
	}
	return script
}

func publishedVersion(t *testing.T) map[string][]byte {
	t.Helper()
	released.once.Do(func() {
		released.dir, released.err = os.MkdirTemp("", "eulerchecker-release-")
		if released.err != nil {
			return
		}
		cmd := exec.Command("sh", "scripts/release.sh", version, released.dir)
		cmd.Dir = sourceRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			released.err = fmt.Errorf("release.sh: %v\n%s", err, out)
			return
		}
		entries, err := os.ReadDir(released.dir)
		if err != nil {
			released.err = err
			return
		}
		released.assets = map[string][]byte{}
		for _, e := range entries {
			content, err := os.ReadFile(filepath.Join(released.dir, e.Name()))
			if err != nil {
				released.err = err
				return
			}
			released.assets[e.Name()] = content
		}
	})
	if released.err != nil {
		t.Fatal(released.err)
	}
	return released.assets
}

func hostProgram() string {
	return "eulerchecker_" + runtime.GOOS + "_" + runtime.GOARCH
}

// standIn is a version whose program is a shell script, with its checksum.
func standIn(script string) map[string][]byte {
	program := []byte("#!/bin/sh\n" + script + "\n")
	return map[string][]byte{
		hostProgram():   program,
		"checksums.txt": []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(program), hostProgram())),
	}
}

// releasesServer is the address a run is handed, in the place of action.yml.
// A test that brings its own way out, which leads to the public address, runs
// with the address action.yml writes. Every other test has the releases on the
// platform's double and is handed that.
func (c *change) releasesServer() string {
	if !slices.ContainsFunc(c.env, func(e string) bool { return strings.HasPrefix(e, "https_proxy=") }) {
		return c.platform.server.URL
	}
	content, err := os.ReadFile(filepath.Join(sourceRoot(c.t), "action.yml"))
	if err != nil {
		c.t.Fatal(err)
	}
	for _, line := range strings.Split(string(content), "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), releasesVariable+": "); ok {
			return value
		}
	}
	// Then the run is handed none, as the action would.
	return ""
}

// change is a change request of the Author, with the repository it is on.
type change struct {
	t        *testing.T
	platform *platform
	dir      string // the checkout
	judged   string // the tests the base's command was run for

	// What a test can set to run the check otherwise.
	started  map[string]any // the pull request as the event held it, if older
	checkout string         // what is checked out, if not that head
	env      []string       // further environment, which wins
}

const (
	dependsOnTheChange = ". ./greet.sh; [ \"$(greet)\" = \"hello\" ]\n"
	passesWithout      = ". ./greet.sh; [ -n \"$(greet)\" ]\n"
)

// none is the id the platform gives for no commit.
var none = strings.Repeat("0", 40)

// opened is a change request the Author has opened: the base says how shell
// tests are run, and the files are what the Author's commit writes.
func opened(t *testing.T, files map[string]string) *change {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &change{t: t, platform: newPlatform(t), dir: filepath.Join(top, "repo"), judged: filepath.Join(top, "judged")}
	if err := os.Mkdir(c.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	c.git("init", "-q", "-b", "main")
	c.git("config", "user.email", "test@example.invalid")
	c.git("config", "user.name", "test")
	c.write("greet.sh", "greet() { echo hi; }\n")
	c.write(configFile, testCommand(t, `echo "$1" >>'`+c.judged+`'; sh "$1"`))
	c.platform.baseUpdated("branch_creation", none, c.commit("base", start.Add(-time.Hour)))
	origin := filepath.Join(top, "origin.git")
	c.git("clone", "-q", "--bare", c.dir, origin)
	c.git("remote", "add", "origin", origin)
	c.git("fetch", "-q", "origin")
	c.git("switch", "-q", "-c", "feature")
	c.push(author, author, "change", start.Add(-time.Minute), files)
	c.platform.releases["v"+version] = nil
	return c
}

func testCommand(t *testing.T, command string) string {
	t.Helper()
	content, err := json.Marshal(map[string]any{
		"test_commands": []map[string]any{{"patterns": []string{"*_test.sh"}, "command": command}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(content) + "\n"
}

func (c *change) git(args ...string) string {
	c.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", c.dir}, args...)...).CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (c *change) write(path, content string) {
	c.t.Helper()
	full := filepath.Join(c.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

// commit commits everything, with the date the commit is to claim.
func (c *change) commit(message string, date time.Time) string {
	c.t.Helper()
	c.git("add", "-A")
	cmd := exec.Command("git", "-C", c.dir, "commit", "-q", "-m", message)
	stamp := date.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	if out, err := cmd.CombinedOutput(); err != nil {
		c.t.Fatalf("git commit: %v\n%s", err, out)
	}
	return c.git("rev-parse", "HEAD")
}

// push adds a commit by one person to the change request, pushed by another
// or the same.
func (c *change) push(wrote, pusher user, message string, date time.Time, files map[string]string) {
	c.t.Helper()
	for path, content := range files {
		c.write(path, content)
	}
	sha := c.commit(message, date)
	before := c.platform.headSHA
	if before == "" {
		before = c.platform.baseSHA
	}
	c.platform.commits = append(c.platform.commits, commit{sha, wrote, wrote, message, date})
	c.platform.pushed(pusher, before, sha)
}

// outcome is what the Reviewer sees after a run.
type outcome struct {
	passes  bool
	shown   string // what the run printed and its summary
	judged  string // the tests that were run
	written []string
	log     string // what the run printed
	summary string // the job summary
}

type trigger struct {
	action string // of the pull_request event
	label  string // for "labeled"
}

var synchronized = trigger{action: "synchronize"}

// run is the Pipeline's run of the check for the event.
func (c *change) run(event trigger) outcome {
	c.t.Helper()
	script := theCheck(c.t)
	if c.platform.releases["v"+version] == nil {
		c.platform.releases["v"+version] = publishedVersion(c.t)
	}
	pullRequest := c.platform.pullRequest()
	if c.started != nil {
		pullRequest = c.started
	}
	checkout := c.checkout
	if checkout == "" {
		checkout = pullRequest["head"].(map[string]any)["sha"].(string)
	}
	c.git("switch", "-q", "--detach", checkout)

	scratch := c.t.TempDir()
	payload := map[string]any{
		"action":       event.action,
		"number":       number,
		"pull_request": pullRequest,
		"repository":   map[string]any{"full_name": repository, "default_branch": "main"},
		"sender":       author,
	}
	if event.label != "" {
		payload["label"] = map[string]any{"name": event.label}
	}
	content, err := json.Marshal(payload)
	if err != nil {
		c.t.Fatal(err)
	}
	eventPath := filepath.Join(scratch, "event.json")
	summary := filepath.Join(scratch, "summary.md")
	for path, text := range map[string]string{eventPath: string(content), summary: ""} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
	arch := map[string]string{"amd64": "X64", "arm64": "ARM64"}[runtime.GOARCH]
	osName := map[string]string{"linux": "Linux", "darwin": "macOS"}[runtime.GOOS]

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", script)
	cmd.Dir = c.dir
	cmd.WaitDelay = 5 * time.Second
	// Built from nothing, so that a pipeline running these tests does not
	// show through. The proxy is a closed port: only the double answers.
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + scratch,
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"http_proxy=http://127.0.0.1:9",
		"https_proxy=http://127.0.0.1:9",
		"HTTPS_PROXY=http://127.0.0.1:9",
		"no_proxy=127.0.0.1,localhost",
		"NO_PROXY=127.0.0.1,localhost",
		"CI=true",
		"GITHUB_ACTIONS=true",
		"GITHUB_EVENT_NAME=pull_request",
		"GITHUB_EVENT_PATH=" + eventPath,
		"GITHUB_REPOSITORY=" + repository,
		"GITHUB_SERVER_URL=" + c.platform.server.URL,
		"GITHUB_API_URL=" + c.platform.server.URL,
		"GITHUB_GRAPHQL_URL=" + c.platform.server.URL + "/graphql",
		"GITHUB_TOKEN=test-token",
		"GH_TOKEN=test-token",
		"GITHUB_WORKSPACE=" + c.dir,
		"GITHUB_REF=refs/pull/7/merge",
		"GITHUB_HEAD_REF=" + c.platform.headRef,
		"GITHUB_BASE_REF=" + c.platform.baseRef,
		"GITHUB_SHA=" + c.platform.headSHA,
		"GITHUB_STEP_SUMMARY=" + summary,
		"GITHUB_OUTPUT=" + filepath.Join(scratch, "output"),
		"RUNNER_TEMP=" + scratch,
		"RUNNER_OS=" + osName,
		"RUNNER_ARCH=" + arch,
		"EULERCHECKER_VERSION=" + version,
		"EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL=" + noBehaviourMark,
		"EULERCHECKER_TESTS_ONLY_LABEL=" + testsOnlyMark,
		releasesVariable + "=" + c.releasesServer(),
	}
	cmd.Env = append(cmd.Env, c.env...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		c.t.Fatalf("the check did not end\n%s", out)
	}
	if _, exited := err.(*exec.ExitError); err != nil && !exited {
		c.t.Fatalf("%v\n%s", err, out)
	}
	written, err2 := os.ReadFile(summary)
	if err2 != nil {
		c.t.Fatal(err2)
	}
	judged, _ := os.ReadFile(c.judged)
	c.platform.mu.Lock()
	defer c.platform.mu.Unlock()
	return outcome{
		passes:  err == nil,
		shown:   string(out) + "\n" + string(written),
		judged:  string(judged),
		written: c.platform.checksWritten,
		log:     string(out),
		summary: string(written),
	}
}

// plain makes what is shown comparable: a verdict may be written with spaces
// or with underscores.
func plain(s string) string {
	return strings.ToLower(strings.NewReplacer(`\`, "", "_", " ").Replace(s))
}

// names checks that one line of what is shown names the test with its verdict
// and reason.
func (o outcome) names(t *testing.T, test, verdict, reason string) {
	t.Helper()
	for _, line := range strings.Split(o.shown, "\n") {
		line = plain(line)
		if !strings.Contains(line, plain(test)) {
			continue
		}
		found := strings.Contains(line, plain(verdict)) && strings.Contains(line, plain(reason))
		// "falsified" is also the end of "not falsified".
		if verdict == "falsified" && strings.Contains(line, "not falsified") {
			found = false
		}
		if found {
			return
		}
	}
	t.Errorf("the check does not name %s with the verdict %q and the reason %q:\n%s", test, verdict, reason, o.shown)
}
