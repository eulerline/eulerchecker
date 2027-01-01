package release_test

// REQ-10, the publishing half: the Maintainer publishes a version with the
// release script, and the test looks at what that version offers.
//
//	sh scripts/release.sh <version> <output-dir>
//
// fills the output directory with one program per supported platform, named
// eulerchecker_<os>_<arch> (".exe" added for windows), and checksums.txt,
// which has one "<sha256>  <name>" line per program, as sha256sum writes it.

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const (
	releaseScript = "scripts/release.sh"
	checksumFile  = "checksums.txt"
	mainPackage   = "github.com/eulerline/eulerchecker"
)

var (
	programName  = regexp.MustCompile(`^eulerchecker_([a-z0-9]+)_([a-z0-9]+)(\.exe)?$`)
	checksumLine = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)
)

// maintainerPublishes runs the release script for the version and returns
// the directory that holds what the version offers.
func maintainerPublishes(t *testing.T, version string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// Reading the script here also makes go test's cache depend on it.
	if _, err := os.ReadFile(filepath.Join(root, releaseScript)); err != nil {
		t.Fatalf("the Maintainer has no way to publish a version: %v", err)
	}
	out := t.TempDir()
	cmd := exec.Command("sh", releaseScript, version, out)
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sh %s %s %s: %v\n%s", releaseScript, version, out, err, output)
	}
	return out
}

// publishedChecksums returns the checksum the version offers for each name.
func publishedChecksums(t *testing.T, published string) map[string]string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(published, checksumFile))
	if err != nil {
		t.Fatalf("the version offers no checksums: %v", err)
	}
	sums := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		m := checksumLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("%s: not a checksum line: %q", checksumFile, line)
		}
		if _, twice := sums[m[2]]; twice {
			t.Fatalf("%s: %s is listed more than once", checksumFile, m[2])
		}
		sums[m[2]] = m[1]
	}
	return sums
}

// publishedPrograms returns the names of everything the version offers
// besides the checksum file.
func publishedPrograms(t *testing.T, published string) []string {
	t.Helper()
	entries, err := os.ReadDir(published)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if entry.Name() == checksumFile {
			continue
		}
		if !entry.Type().IsRegular() {
			t.Fatalf("the version offers %s, which is not a file", entry.Name())
		}
		names = append(names, entry.Name())
	}
	return names
}

// @verifies REQ-10
func TestPublishingAVersion(t *testing.T) {
	t.Run("REQ-10: The Maintainer publishes a version", func(t *testing.T) {
		// A version that no source file holds, so that finding it in a
		// program shows it was built for this release.
		const version = "9.8.7-req10"
		published := maintainerPublishes(t, version)
		sums := publishedChecksums(t, published)

		offered := map[string]string{} // platform to program
		for _, name := range publishedPrograms(t, published) {
			m := programName.FindStringSubmatch(name)
			if m == nil {
				t.Errorf("the version offers %s, which is not named as a program for a platform", name)
				continue
			}
			platform := m[1] + "/" + m[2]
			if other, twice := offered[platform]; twice {
				t.Errorf("%s has two programs, %s and %s", platform, other, name)
			}
			offered[platform] = name

			content, err := os.ReadFile(filepath.Join(published, name))
			if err != nil {
				t.Fatal(err)
			}
			want, listed := sums[name]
			if got := fmt.Sprintf("%x", sha256.Sum256(content)); !listed {
				t.Errorf("%s has no checksum", name)
			} else if got != want {
				t.Errorf("%s has checksum %s, but %s says %s", name, got, checksumFile, want)
			}
			delete(sums, name)

			// What the program was really built for, whatever its name says.
			info, err := buildinfo.Read(bytes.NewReader(content))
			if err != nil {
				t.Errorf("%s is not a Go program: %v", name, err)
				continue
			}
			settings := map[string]string{}
			for _, s := range info.Settings {
				settings[s.Key] = s.Value
			}
			if built := settings["GOOS"] + "/" + settings["GOARCH"]; built != platform {
				t.Errorf("%s is built for %s", name, built)
			}
			if info.Path != mainPackage {
				t.Errorf("%s is built from %s, want %s", name, info.Path, mainPackage)
			}
			if !bytes.Contains(content, []byte(version)) {
				t.Errorf("%s does not carry the version %s", name, version)
			}
		}
		for name := range sums {
			t.Errorf("%s lists %s, which the version does not offer", checksumFile, name)
		}

		// The Pipeline runs on linux/amd64 here and in ci.yml; the test may
		// also be run elsewhere.
		host := runtime.GOOS + "/" + runtime.GOARCH
		for _, platform := range []string{"linux/amd64", host} {
			if offered[platform] == "" {
				t.Errorf("the version offers no program for %s", platform)
			}
		}
		if offered[host] == "" {
			return
		}
		program := filepath.Join(published, offered[host])
		out, err := exec.Command(program, "--version").Output()
		if err != nil {
			t.Fatalf("the published program does not run as it is offered: %v", err)
		}
		if string(out) != version+"\n" {
			t.Errorf("the published program reports version %q, want %q", out, version+"\n")
		}
	})
}
