package checker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

const configPath = ".eulerline/eulerchecker.json"

// config is the tool's configuration. It is read from the base commit and
// never from the head or the working tree: a change must not be able to
// reconfigure the tool that judges it.
type config struct {
	testPatterns   []pattern
	exemptPatterns []pattern
	testCommands   []testCommand
}

// testCommand says how the test files that match its patterns are run.
type testCommand struct {
	patterns []pattern
	command  string
	argument string
}

// definition is a testCommand as the configuration file writes it.
type definition struct {
	Patterns []string `json:"patterns"`
	Command  string   `json:"command"`
	Argument *string  `json:"argument"`
}

// What a command gets as its one argument.
const (
	argumentFile      = "file"
	argumentDirectory = "directory"
	argumentNone      = "none"
)

// loadConfig reads the configuration at the base commit. A missing file
// means the defaults. Every error it returns is a usage error.
func loadConfig(root, base string) (config, error) {
	cfg := config{testPatterns: parsePatterns(defaultTestPatterns)}
	kind, err := git(root, "cat-file", "-t", base+":"+configPath)
	if err != nil {
		return cfg, nil // not there at base
	}
	if strings.TrimSpace(string(kind)) != "blob" {
		return cfg, fmt.Errorf("%s at the base is not a file", configPath)
	}
	raw, err := git(root, "cat-file", "blob", base+":"+configPath)
	if err != nil {
		return cfg, err
	}
	var file struct {
		TestPatterns   *[]string    `json:"test_patterns"`
		ExemptPatterns *[]string    `json:"exempt_patterns"`
		TestCommands   []definition `json:"test_commands"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return cfg, fmt.Errorf("%s at the base: %v", configPath, err)
	}
	if dec.More() {
		return cfg, fmt.Errorf("%s at the base: more than one JSON value", configPath)
	}
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return cfg, fmt.Errorf("%s at the base: not a JSON object", configPath)
	}
	for name, lines := range map[string]*[]string{"test_patterns": file.TestPatterns, "exempt_patterns": file.ExemptPatterns} {
		if lines == nil {
			continue
		}
		if err := checkPatterns(*lines); err != nil {
			return cfg, fmt.Errorf("%s at the base: %s: %v", configPath, name, err)
		}
	}
	if file.TestPatterns != nil {
		cfg.testPatterns = parsePatterns(*file.TestPatterns)
	}
	if file.ExemptPatterns != nil {
		cfg.exemptPatterns = parsePatterns(*file.ExemptPatterns)
	}
	for i, def := range file.TestCommands {
		wrong := func(format string, args ...any) (config, error) {
			return cfg, fmt.Errorf("%s at the base: test_commands, entry %d: %s", configPath, i+1, fmt.Sprintf(format, args...))
		}
		if err := checkPatterns(def.Patterns); err != nil {
			return wrong("%v", err)
		}
		tc := testCommand{patterns: parsePatterns(def.Patterns), command: def.Command, argument: argumentFile}
		if len(tc.patterns) == 0 {
			return wrong("at least one pattern is required")
		}
		if strings.TrimSpace(tc.command) == "" {
			return wrong("a command is required")
		}
		if def.Argument != nil {
			tc.argument = *def.Argument
		}
		switch tc.argument {
		case argumentFile, argumentDirectory, argumentNone:
		default:
			return wrong("argument %q: it must be file, directory or none", tc.argument)
		}
		cfg.testCommands = append(cfg.testCommands, tc)
	}
	return cfg, nil
}

// commandFor looks up how a test file is run. The first definition that
// matches decides. The path is never written into the command: it is returned
// beside it, for the shell to hand over as "$1". It starts with "./", so that
// no name can be taken for an option. ok is false when nothing matches.
func (cfg config) commandFor(file string) (command, argument string, ok bool) {
	for _, tc := range cfg.testCommands {
		if !matchesAny(tc.patterns, file) {
			continue
		}
		switch tc.argument {
		case argumentNone:
			return tc.command, "", true
		case argumentDirectory:
			file = path.Dir(file)
		}
		if file != "." {
			file = "./" + file
		}
		return tc.command, file, true
	}
	return "", "", false
}

// checkPatterns refuses a pattern that could never match, so that a typing
// mistake does not silently change what counts as a test.
func checkPatterns(lines []string) error {
	for _, p := range parsePatterns(lines) {
		for _, segment := range p.segments {
			if _, err := path.Match(segment, ""); err != nil {
				return errors.New("malformed pattern " + strings.Join(p.segments, "/"))
			}
		}
	}
	return nil
}
