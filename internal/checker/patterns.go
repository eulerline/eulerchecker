package checker

import (
	"path"
	"strings"
)

// defaultTestPatterns are the paths taken for tests when the configuration
// gives no list of its own. The syntax is that of .gitignore.
var defaultTestPatterns = []string{
	"*_test.*",
	"test_*.*",
	"*.test.*",
	"*_spec.*",
	"*.spec.*",
	"conftest.py",
	"test/",
	"tests/",
	"testdata/",
	"__tests__/",
	"spec/",
}

// pattern is one line of .gitignore syntax.
type pattern struct {
	negate   bool
	dirOnly  bool
	anchored bool
	segments []string
}

func parsePatterns(lines []string) []pattern {
	var out []pattern
	for _, line := range lines {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var p pattern
		if strings.HasPrefix(line, "!") {
			p.negate = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			p.dirOnly = true
			line = strings.TrimRight(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			p.anchored = true
			line = strings.TrimLeft(line, "/")
		} else if strings.Contains(line, "/") {
			p.anchored = true
		}
		if line == "" {
			continue
		}
		p.segments = strings.Split(strings.ReplaceAll(line, "[!", "[^"), "/")
		out = append(out, p)
	}
	return out
}

// matchesAny reports whether the file at the given path, written with
// forward slashes from the root of the repository, matches the patterns. As
// in .gitignore, the last pattern that matches decides, and a file under a
// matching directory matches whatever a later pattern says about the file.
func matchesAny(patterns []pattern, file string) bool {
	parts := strings.Split(file, "/")
	for k := 1; k <= len(parts); k++ {
		isDir := k < len(parts)
		matched := false
		for _, p := range patterns {
			if p.dirOnly && !isDir {
				continue
			}
			if p.matches(parts[:k]) {
				matched = !p.negate
			}
		}
		if isDir && matched {
			return true
		}
		if !isDir {
			return matched
		}
	}
	return false
}

func (p pattern) matches(parts []string) bool {
	if !p.anchored {
		return matchSegment(p.segments[0], parts[len(parts)-1])
	}
	return matchSegments(p.segments, parts)
}

func matchSegments(segments, parts []string) bool {
	if len(segments) == 0 {
		return len(parts) == 0
	}
	if segments[0] == "**" {
		if len(segments) == 1 {
			return true
		}
		for i := 0; i <= len(parts); i++ {
			if matchSegments(segments[1:], parts[i:]) {
				return true
			}
		}
		return false
	}
	if len(parts) == 0 {
		return false
	}
	return matchSegment(segments[0], parts[0]) && matchSegments(segments[1:], parts[1:])
}

func matchSegment(segment, name string) bool {
	ok, err := path.Match(segment, name)
	return err == nil && ok
}
