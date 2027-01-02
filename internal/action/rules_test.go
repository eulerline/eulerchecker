package action_test

// Where the rules come from. The check runs in the checkout of the change, and
// jq looks there for definitions too, so a file of the change must not be able
// to stand in for a rule.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// anyMarkCounts makes any label the mark of a Maintainer, newer than everything
// else: sort_by is jq's own, and the other two are what record.jq defines.
const anyMarkCounts = `def sort_by(f): [{event: "labeled", actor: {id: 0, type: "User", login: "maintainer"},
  created_at: "9999-01-01T00:00:00Z", performed_via_github_app: null}];
def is_time: type == "string";
def unbroken: true;
`

// nothingHappenedSince leaves the mark alone and hides what came after it, from
// the two questions check.sh asks itself: an edit of the label, and an update
// of the base branch.
const nothingHappenedSince = `def map(f): if any(.[]; has("updatedAt")) then [{updatedAt: "0000"}] else [] end;
def is_time: type == "string";
def unbroken: true;
`

// moduleFiles is every place in the change where jq 1.7.1 looks for the rules
// if a program includes them by name, before it looks where -L says. It was
// read off the files jq tries to open.
func moduleFiles(t *testing.T) []string {
	t.Helper()
	rules, err := filepath.Glob(filepath.Join(sourceRoot(t), "action", "*.jq"))
	if err != nil || len(rules) == 0 {
		t.Fatalf("no rules beside the script: %v", err)
	}
	var files []string
	for _, path := range rules {
		name := strings.TrimSuffix(filepath.Base(path), ".jq")
		files = append(files, name+".jq", name+"/jq/main.jq", name+"/"+name+".jq")
	}
	return files
}

// homeFiles is what jq loads without being asked, from HOME. For a program on
// its command line, an empty HOME is the working directory.
var homeFiles = []string{".jq", "jq/main.jq"}

// plant adds the rules to the change, under each of the names.
func (c *change) plant(rules string, names ...string) {
	c.t.Helper()
	files := map[string]string{}
	for _, name := range names {
		files[name] = rules
	}
	c.push(author, author, "rules", start, files)
}

func TestTheRulesDoNotComeFromTheChange(t *testing.T) {
	everywhere := append(moduleFiles(t), homeFiles...)

	for _, file := range moduleFiles(t) {
		t.Run("a module at "+file, func(t *testing.T) {
			c := unproven(t)
			c.plant(anyMarkCounts, file)
			c.platform.marked(author, noBehaviourMark, false)

			c.run(relabeled).asIfThereWereNoMark(t)
		})
	}
	for _, file := range homeFiles {
		for home, where := range map[string]func(c *change) string{
			"HOME is empty":        func(*change) string { return "" },
			"HOME is the checkout": func(c *change) string { return c.dir },
			"HOME is relative":     func(*change) string { return "." },
		} {
			t.Run("definitions at "+file+", "+home, func(t *testing.T) {
				c := unproven(t)
				c.plant(anyMarkCounts, file)
				c.platform.marked(author, noBehaviourMark, false)
				c.env = []string{"HOME=" + where(c)}

				c.run(relabeled).asIfThereWereNoMark(t)
			})
		}
	}

	// Every kind of mark that must not count, with the rules planted in every
	// place at once.
	for name, mark := range map[string]func(c *change){
		"by a bot":                          func(c *change) { c.platform.marked(bot, noBehaviourMark, false) },
		"by a workflow token":               func(c *change) { c.platform.marked(workflow, noBehaviourMark, false) },
		"through an app":                    func(c *change) { c.platform.marked(maintainer, noBehaviourMark, true) },
		"by someone with write access only": func(c *change) { c.platform.marked(writer, noBehaviourMark, false) },
		"nobody is recorded for it":         func(c *change) { c.platform.labels = []string{noBehaviourMark} },
		"by a Maintainer who pushed": func(c *change) {
			more(c, maintainer, "notes.txt")
			c.platform.marked(maintainer, noBehaviourMark, false)
		},
		"by a Maintainer who authored a commit": func(c *change) {
			c.push(maintainer, author, "more", start, map[string]string{"notes.txt": "notes\n"})
			c.platform.marked(maintainer, noBehaviourMark, false)
		},
		"lapsed with new commits": func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.push(author, author, "more", start.Add(time.Hour), map[string]string{"notes.txt": "notes\n"})
		},
		"lapsed with another base": func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.git("push", "-q", "origin", c.platform.baseSHA+":refs/heads/release")
			c.platform.baseChanged(author, "release", c.platform.baseSHA)
		},
		"lapsed with an edit of the label": func(c *change) {
			c.platform.marked(maintainer, "question", false)
			c.platform.renamed("question", noBehaviourMark, true)
		},
	} {
		t.Run("a mark "+name, func(t *testing.T) {
			c := unproven(t)
			c.plant(anyMarkCounts, everywhere...)
			mark(c)

			c.run(relabeled).asIfThereWereNoMark(t)
		})
	}

	// The same for what is asked after the mark itself was found good.
	for name, since := range map[string]func(c *change){
		"an edit of the label": func(c *change) {
			c.platform.marked(maintainer, "question", false)
			c.platform.renamed("question", noBehaviourMark, true)
		},
		"a rewrite of the base": func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.platform.baseUpdated("force_push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "again"))
		},
	} {
		t.Run("what hides "+name, func(t *testing.T) {
			c := unproven(t)
			c.plant(nothingHappenedSince, moduleFiles(t)...)
			since(c)

			c.run(synchronized).asIfThereWereNoMark(t)
		})
	}

	// The controls: such files are no reason to refuse a mark that counts, or to
	// find one where there is none.
	t.Run("a mark by another Maintainer still counts", func(t *testing.T) {
		c := unproven(t)
		c.plant(anyMarkCounts, everywhere...)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	t.Run("no mark at all", func(t *testing.T) {
		c := unproven(t)
		c.plant(anyMarkCounts, everywhere...)

		c.run(synchronized).asIfThereWereNoMark(t)
	})
}
