package release_test

// What release_test.go leaves open about publishing a version: the platforms
// are exactly these, a rebuild gives the same checksums, and a publication
// that cannot be sound is not made.

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	// The tests below build the program in a subprocess. Importing it makes
	// go test's cache depend on its sources.
	_ "github.com/eulerline/eulerchecker/internal/checker"
)

// release runs the release script of the tree from the directory dir and
// returns the exit code and what it wrote.
func release(t *testing.T, tree, dir string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(tree, releaseScript)}, args...)...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(output)
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// copyOfTheSources returns a new directory that holds what a release is built
// from, so that a test can build elsewhere or break a source file without
// touching the working tree.
func copyOfTheSources(t *testing.T) string {
	t.Helper()
	root, tree := repositoryRoot(t), t.TempDir()
	for _, dir := range []string{"internal", "scripts"} {
		if err := os.CopyFS(filepath.Join(tree, dir), os.DirFS(filepath.Join(root, dir))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go.mod", "main.go"} {
		content, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(tree, name), string(content))
	}
	return tree
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// @verifies REQ-10
func TestWhatAPublishedVersionHolds(t *testing.T) {
	// Every kind of character a version may hold.
	const version = "9.8.7-rc.1+Build5"
	published := maintainerPublishes(t, version)
	sums := publishedChecksums(t, published)

	t.Run("one program for each supported platform and nothing else", func(t *testing.T) {
		want := []string{
			"eulerchecker_darwin_amd64",
			"eulerchecker_darwin_arm64",
			"eulerchecker_linux_amd64",
			"eulerchecker_linux_arm64",
		}
		if got := publishedPrograms(t, published); !slices.Equal(got, want) {
			t.Errorf("the version offers %q, want %q", got, want)
		}
		if got := slices.Sorted(maps.Keys(sums)); !slices.Equal(got, want) {
			t.Errorf("%s lists %q, want %q", checksumFile, got, want)
		}
	})

	// The second build is of the same sources, but in another directory, in a
	// repository with another history and an uncommitted file that is not a
	// source file, and on a machine set up differently. A published version can
	// only be compared with a rebuild if none of that reaches the programs. An
	// uncommitted source file would: the script does not keep it out.
	t.Run("a rebuild elsewhere gives the same checksums", func(t *testing.T) {
		tree := copyOfTheSources(t)
		for _, args := range [][]string{
			{"init", "--quiet"},
			{"add", "."},
			{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false",
				"commit", "--quiet", "--no-verify", "-m", "a copy"},
		} {
			if output, err := exec.Command("git", append([]string{"-C", tree}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, output)
			}
		}
		writeFile(t, filepath.Join(tree, "uncommitted"), "")

		// The output directory is named relative to where the Maintainer
		// stands, which is not the repository. CDPATH offers another directory
		// of that name.
		elsewhere, decoy := t.TempDir(), t.TempDir()
		rebuilt := filepath.Join(elsewhere, "out")
		for _, dir := range []string{rebuilt, filepath.Join(decoy, "out")} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		settings := t.TempDir()
		goEnv := filepath.Join(settings, "env")
		writeFile(t, goEnv, "GOFLAGS=-gcflags=all=-l\n")
		for name, value := range map[string]string{
			"CDPATH":             decoy,
			"CGO_ENABLED":        "1",
			"GO111MODULE":        "off",
			"GOAMD64":            "v3",
			"GOARM64":            "v8.2",
			"GOCLOBBERDEADHASH":  "1",
			"GOCOMPILEDEBUG":     "checkptr=1",
			"GOENV":              goEnv,
			"GOEXPERIMENT":       "fieldtrack",
			"GOFIPS140":          "latest",
			"GOFLAGS":            "-gcflags=all=-l",
			"GOROOT":             filepath.Join(settings, "missing"),
			"GOSSADIR":           filepath.Join(settings, "ssa"),
			"GOSSAFUNC":          "main",
			"GOTOOLCHAIN":        "go1.999.0",
			"GOWORK":             filepath.Join(settings, "missing.work"),
			"GO_EXTLINK_ENABLED": "1",
		} {
			t.Setenv(name, value)
		}

		if code, output := release(t, tree, elsewhere, version, "out"); code != 0 {
			t.Fatalf("exit %d\n%s", code, output)
		}
		if got := publishedChecksums(t, rebuilt); !maps.Equal(got, sums) {
			t.Errorf("the rebuild has checksums\n%v\nthe first build has\n%v", got, sums)
		}
	})
}

// @verifies REQ-10
func TestPublishingIsRefused(t *testing.T) {
	root := repositoryRoot(t)
	// Each case gets a directory of its own holding an empty directory "out",
	// and the script runs from it.
	cases := []struct {
		name string
		args []string
		// A file that is already in the output directory.
		holds string
		// The directory the script runs from, if not the one that holds "out".
		from string
		// The output directory may be entered and written, but not listed.
		unreadable bool
	}{
		{name: "no arguments"},
		{name: "no output directory argument", args: []string{"1.0.0"}},
		{name: "one argument too many", args: []string{"1.0.0", "out", "more"}},
		{name: "empty version", args: []string{"", "out"}},
		{name: "version with a space", args: []string{"1.0.0 -s", "out"}},
		{name: "version starting with -", args: []string{"-1.0.0", "out"}},
		{name: "version with a quote", args: []string{`1.0.0'`, "out"}},
		{name: "version with a slash", args: []string{"release/1.0.0", "out"}},
		{name: "version with an underscore", args: []string{"1.0.0_1", "out"}},
		{name: "version with a second line", args: []string{"1.0.0\n2", "out"}},
		{name: "output directory that does not exist", args: []string{"1.0.0", "missing"}},
		{name: "output directory that holds a file", args: []string{"1.0.0", "out"}, holds: "old"},
		{name: "output directory that holds a hidden file", args: []string{"1.0.0", "out"}, holds: ".old"},
		{name: "output directory that holds a file named by a line break", args: []string{"1.0.0", "out"}, holds: "\n"},
		{name: "output directory that cannot be read", args: []string{"1.0.0", "out"}, holds: "old", unreadable: true},
		// Both would resolve to the empty directory "out".
		{name: "empty output directory argument", args: []string{"1.0.0", ""}, from: "out"},
		{name: "output directory -", args: []string{"1.0.0", "-"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "out")
			if err := os.Mkdir(out, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("OLDPWD", out) // what "cd -" goes to
			want := []string{".", "out"}
			if c.holds != "" {
				writeFile(t, filepath.Join(out, c.holds), "kept")
				want = append(want, "out/"+c.holds)
			}
			if c.unreadable {
				if err := os.Chmod(out, 0o300); err != nil {
					t.Fatal(err)
				}
				// For the cleanup, also when the test stops early.
				defer os.Chmod(out, 0o755)
				if _, err := os.ReadDir(out); err == nil {
					t.Skip("this user, root for example, reads the directory whatever its mode")
				}
			}

			if code, output := release(t, root, filepath.Join(dir, c.from), c.args...); code != 64 || output == "" {
				t.Errorf("exit %d, want 64 with a message\n%s", code, output)
			}
			if err := os.Chmod(out, 0o755); err != nil {
				t.Fatal(err)
			}

			var got []string
			err := fs.WalkDir(os.DirFS(dir), ".", func(path string, _ fs.DirEntry, err error) error {
				got = append(got, path)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, want) {
				t.Errorf("the refusal left %q, want %q", got, want)
			}
			if c.holds != "" {
				content, err := os.ReadFile(filepath.Join(out, c.holds))
				if err != nil || !bytes.Equal(content, []byte("kept")) {
					t.Errorf("%s is changed: %q %v", c.holds, content, err)
				}
			}
		})
	}
}

// A version that lacks a program for one platform is not to be published, and
// gets no checksums.
//
// @verifies REQ-10
func TestAPlatformThatDoesNotBuildStopsThePublication(t *testing.T) {
	tree := copyOfTheSources(t)
	// Only the last platform of the script fails, after the others are built.
	writeFile(t, filepath.Join(tree, "broken_darwin_arm64.go"), "package main\n\nvar _ = undefined\n")
	out := t.TempDir()

	code, output := release(t, tree, tree, "1.0.0", out)
	if code == 0 {
		t.Errorf("exit 0 although a program did not build\n%s", output)
	}
	if _, err := os.Stat(filepath.Join(out, checksumFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is there although a program did not build: %v", checksumFile, err)
	}
}

// What a version is built from is in the checkout. A module that is missing
// stops the build, also on a machine set up to fetch it.
//
// @verifies REQ-10
func TestAMissingModuleIsNotFetched(t *testing.T) {
	// A name that never resolves, so that a fetch fails too, but otherwise.
	const module = "example.invalid/missing"
	for name, env := range map[string]map[string]string{
		"through a proxy":      {"GOPROXY": "https://example.invalid"},
		"as a private module":  {"GOPRIVATE": "*"},
		"as one without proxy": {"GONOPROXY": "*"},
	} {
		t.Run(name, func(t *testing.T) {
			tree, out := copyOfTheSources(t), t.TempDir()
			mod, err := os.ReadFile(filepath.Join(tree, "go.mod"))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(tree, "go.mod"), string(mod)+"\nrequire "+module+" v1.0.0\n")
			// Any well-formed hash: without one Go stops before it would fetch.
			hash := "h1:" + strings.Repeat("A", 43) + "=\n"
			writeFile(t, filepath.Join(tree, "go.sum"),
				module+" v1.0.0 "+hash+module+" v1.0.0/go.mod "+hash)
			writeFile(t, filepath.Join(tree, "needs.go"), "package main\n\nimport _ \""+module+"\"\n")
			for name, value := range env {
				t.Setenv(name, value)
			}

			code, output := release(t, tree, tree, "1.0.0", out)
			if code == 0 || !strings.Contains(output, "disabled by GOPROXY=off") {
				t.Errorf("exit %d, want the build to stop before a fetch\n%s", code, output)
			}
			if got := publishedPrograms(t, out); len(got) != 0 {
				t.Errorf("the version offers %q although a module is missing", got)
			}
		})
	}
}

// Only the release script names a version. A program built any other way must
// not pass for a published one.
//
// @verifies REQ-10
func TestAnUnpublishedBuildReportsDev(t *testing.T) {
	program := filepath.Join(t.TempDir(), "eulerchecker")
	build := exec.Command("go", "build", "-o", program, ".")
	build.Dir = repositoryRoot(t)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}
	out, err := exec.Command(program, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "dev\n" {
		t.Errorf("--version printed %q, want %q", out, "dev\n")
	}
}
