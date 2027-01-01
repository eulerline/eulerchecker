package pipeline_test

// REQ-10, the fetching half: the Pipeline names an exact version, and runs
// only a program that matches the checksum published for it. The programs here
// are stand-ins that record that they were run.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// records is a program that leaves a mark when it is run.
func records(mark string) string {
	return "echo ran >>'" + mark + "'"
}

func ran(mark string) bool {
	_, err := os.Stat(mark)
	return err == nil
}

// @verifies REQ-10
func TestRunningAVerifiedVersion(t *testing.T) {
	t.Run("REQ-10: The Pipeline runs a verified version", func(t *testing.T) {
		c := opened(t, map[string]string{"greet_test.sh": passesWithout})
		dir := t.TempDir()
		exact, other := filepath.Join(dir, "exact"), filepath.Join(dir, "other")
		c.platform.releases["v"+version] = standIn(records(exact))
		c.platform.releases["v9.8.8"] = standIn(records(other))

		o := c.run(synchronized)

		if !ran(exact) {
			t.Errorf("the program of the version the Pipeline named was not run:\n%s", o.shown)
		}
		if ran(other) {
			t.Error("the program of another version was run")
		}
	})
}

// @verifies REQ-10
func TestAProgramThatDoesNotMatch(t *testing.T) {
	t.Run("REQ-10: A program that does not match is never run", func(t *testing.T) {
		for name, spoil := range map[string]func(assets map[string][]byte, mark string){
			"the program was altered": func(assets map[string][]byte, mark string) {
				assets[hostProgram()] = []byte("#!/bin/sh\n" + records(mark) + "\n# altered\n")
			},
			"no checksum is published for it": func(assets map[string][]byte, mark string) {
				assets["checksums.txt"] = []byte(strings.ReplaceAll(string(assets["checksums.txt"]), hostProgram(), "another_program"))
			},
		} {
			t.Run(name, func(t *testing.T) {
				c := opened(t, map[string]string{"greet_test.sh": passesWithout})
				mark := filepath.Join(t.TempDir(), "ran")
				assets := standIn(records(mark))
				spoil(assets, mark)
				c.platform.releases["v"+version] = assets

				o := c.run(synchronized)

				if ran(mark) {
					t.Error("a program that does not match its published checksum was run")
				}
				if o.passes {
					t.Errorf("the check passes:\n%s", o.shown)
				}
				if !strings.Contains(plain(o.shown), "checksum") {
					t.Errorf("the check does not say that the checksum is why:\n%s", o.shown)
				}
			})
		}
	})
}
