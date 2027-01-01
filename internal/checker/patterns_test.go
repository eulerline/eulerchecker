package checker

import "testing"

// @verifies REQ-6
func TestDefaultTestPatterns(t *testing.T) {
	patterns := parsePatterns(defaultTestPatterns)
	cases := map[string]bool{
		"greet_test.sh":               true,
		"pkg/greet_test.go":           true,
		"test_greet.py":               true,
		"src/app.test.ts":             true,
		"src/app.spec.ts":             true,
		"app_spec.rb":                 true,
		"conftest.py":                 true,
		"pkg/conftest.py":             true,
		"tests/helper.py":             true,
		"pkg/testdata/in.json":        true,
		"src/__tests__/a/b.js":        true,
		"test/run.sh":                 true,
		"spec/models/user.rb":         true,
		"greet.sh":                    false,
		"latest.go":                   false,
		"contest.py":                  false,
		"testing/tool.go":             false,
		"tests":                       false, // a file, not a directory
		"src/attest.go":               false,
		"docs/specification/intro.md": false,
	}
	for path, want := range cases {
		if got := matchesAny(patterns, path); got != want {
			t.Errorf("%s: taken for a test = %v, want %v", path, got, want)
		}
	}
}

// @verifies REQ-6
func TestPatternSyntax(t *testing.T) {
	cases := []struct {
		patterns []string
		path     string
		want     bool
	}{
		{[]string{"/build"}, "build/a.o", true},
		{[]string{"/build"}, "src/build/a.o", false},
		{[]string{"doc/*.md"}, "doc/a.md", true},
		{[]string{"doc/*.md"}, "doc/sub/a.md", false},
		{[]string{"doc/*.md"}, "src/doc/a.md", false},
		{[]string{"**/fixtures/*.json"}, "a/b/fixtures/x.json", true},
		{[]string{"**/fixtures/*.json"}, "fixtures/x.json", true},
		{[]string{"a/**/z"}, "a/z", true},
		{[]string{"a/**/z"}, "a/b/c/z", true},
		{[]string{"a/**"}, "a/b/c", true},
		{[]string{"*.md", "!keep.md"}, "keep.md", false},
		{[]string{"*.md", "!keep.md"}, "other.md", true},
		{[]string{"docs/", "!docs/keep.md"}, "docs/keep.md", true}, // under a matching directory
		{[]string{"# a comment", "", "x.txt"}, "x.txt", true},
		{[]string{`\#x`}, "#x", true},
		{[]string{"[!a]b"}, "cb", true},
		{[]string{"[!a]b"}, "ab", false},
		{[]string{"?.go"}, "a.go", true},
		{[]string{"*.go"}, "dir/a.go", true},
		{[]string{"["}, "[", false}, // a malformed pattern matches nothing
	}
	for _, c := range cases {
		if got := matchesAny(parsePatterns(c.patterns), c.path); got != c.want {
			t.Errorf("%q against %s = %v, want %v", c.patterns, c.path, got, c.want)
		}
	}
}
