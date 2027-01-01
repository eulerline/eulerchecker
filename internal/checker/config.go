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
}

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
		TestPatterns   *[]string `json:"test_patterns"`
		ExemptPatterns *[]string `json:"exempt_patterns"`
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
	return cfg, nil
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
