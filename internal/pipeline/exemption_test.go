package pipeline_test

// REQ-12: an exemption counts only when a maintainer who is not an author of
// the change marked it, and only for the head and base it was set on. Who did
// what, and when, is what the platform recorded.

import (
	"testing"
	"time"
)

// unproven is a change whose test passes without it, so the check is red
// unless a mark counts.
func unproven(t *testing.T) *change {
	t.Helper()
	return opened(t, map[string]string{"greet.sh": "greet() { echo \"hi\"; }\n", "shape_test.sh": passesWithout})
}

// asIfThereWereNoMark checks that the tests were run and judged as usual.
func (o outcome) asIfThereWereNoMark(t *testing.T) {
	t.Helper()
	if o.passes {
		t.Errorf("the check passes, so the mark counted:\n%s", o.shown)
	}
	if o.judged == "" {
		t.Errorf("no test was run:\n%s", o.shown)
	}
	o.names(t, "shape_test.sh", "not_falsified", "passed_without_change")
}

// @verifies REQ-12
func TestAnotherMaintainersMark(t *testing.T) {
	t.Run("REQ-12: Another Maintainer marks the change as exempt", func(t *testing.T) {
		for _, example := range []struct {
			mark, reason string
			files        map[string]string
		}{
			{noBehaviourMark, "no_behaviour_change", map[string]string{
				"greet.sh": "greet() { echo \"hi\"; }\n", "shape_test.sh": passesWithout}},
			{testsOnlyMark, "tests_only", map[string]string{"shape_test.sh": passesWithout}},
		} {
			t.Run(example.mark, func(t *testing.T) {
				c := opened(t, example.files)
				c.platform.marked(maintainer, example.mark, false)

				o := c.run(trigger{"labeled", example.mark})

				if !o.passes {
					t.Errorf("the check fails:\n%s", o.shown)
				}
				if o.judged != "" {
					t.Errorf("a test was run for an exempt change: %q", o.judged)
				}
				o.names(t, "shape_test.sh", "exempt", example.reason)
			})
		}
	})
}

// @verifies REQ-12
func TestTheAuthorsOwnMark(t *testing.T) {
	t.Run("REQ-12: The Author's own mark does not count", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(author, noBehaviourMark, false)

		c.run(trigger{"labeled", noBehaviourMark}).asIfThereWereNoMark(t)
	})
}

// @verifies REQ-12
func TestAMarkByAutomation(t *testing.T) {
	t.Run("REQ-12: A mark set by automation does not count", func(t *testing.T) {
		for name, by := range map[string]struct {
			actor      user
			throughApp bool
		}{
			"a bot":            {bot, false},
			"a workflow token": {workflow, false},
			"an app":           {maintainer, true},
		} {
			t.Run(name, func(t *testing.T) {
				c := unproven(t)
				c.platform.marked(by.actor, noBehaviourMark, by.throughApp)

				c.run(trigger{"labeled", noBehaviourMark}).asIfThereWereNoMark(t)
			})
		}
	})
}

// @verifies REQ-12
func TestAMarkByAMaintainerWhoWorkedOnTheChange(t *testing.T) {
	t.Run("REQ-12: A mark by a Maintainer who worked on the change does not count", func(t *testing.T) {
		for name, who := range map[string]struct{ wrote, pushed user }{
			"pushed a commit in it":   {author, maintainer},
			"authored a commit in it": {maintainer, author},
		} {
			t.Run(name, func(t *testing.T) {
				c := unproven(t)
				c.push(who.wrote, who.pushed, "more", start, map[string]string{"notes.txt": "notes\n"})
				c.platform.marked(maintainer, noBehaviourMark, false)

				c.run(trigger{"labeled", noBehaviourMark}).asIfThereWereNoMark(t)
			})
		}
	})
}

// @verifies REQ-12
func TestAMarkByAPersonWhoMayNotMaintain(t *testing.T) {
	t.Run("REQ-12: A mark by a person who may not maintain the repository does not count", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(triager, noBehaviourMark, false)

		c.run(trigger{"labeled", noBehaviourMark}).asIfThereWereNoMark(t)
	})
}

// afterwards is the runs that can follow what lapses a mark: the one it
// starts itself, and a later one started by an unrelated label, with the mark
// still on the change request.
func afterwards(first string) map[string]func(c *change) trigger {
	return map[string]func(c *change) trigger{
		"in the run it starts": func(*change) trigger { return trigger{action: first} },
		"in a later run": func(c *change) trigger {
			c.platform.marked(triager, "question", false)
			return trigger{"labeled", "question"}
		},
	}
}

// @verifies REQ-12
func TestAMarkLapsesWithNewCommits(t *testing.T) {
	t.Run("REQ-12: A mark lapses when new commits are pushed", func(t *testing.T) {
		for name, then := range afterwards("synchronize") {
			t.Run(name, func(t *testing.T) {
				c := unproven(t)
				c.platform.marked(maintainer, noBehaviourMark, false)
				c.push(author, author, "more", start.Add(time.Hour), map[string]string{"notes.txt": "notes\n"})

				c.run(then(c)).asIfThereWereNoMark(t)
			})
		}
	})
}

// @verifies REQ-12
func TestAMarkLapsesWithAnotherBase(t *testing.T) {
	t.Run("REQ-12: A mark lapses when the change request is pointed at another base", func(t *testing.T) {
		for name, then := range afterwards("edited") {
			t.Run(name, func(t *testing.T) {
				c := unproven(t)
				c.platform.marked(maintainer, noBehaviourMark, false)
				c.git("push", "-q", "origin", c.platform.baseSHA+":refs/heads/release")
				c.git("fetch", "-q", "origin")
				c.platform.baseChanged(author, "release", c.platform.baseSHA)

				c.run(then(c)).asIfThereWereNoMark(t)
			})
		}
	})
}

// @verifies REQ-12
func TestCommitDatesDoNotKeepAMarkAlive(t *testing.T) {
	t.Run("REQ-12: The dates in a commit do not keep a mark alive", func(t *testing.T) {
		for name, then := range afterwards("synchronize") {
			t.Run(name, func(t *testing.T) {
				c := unproven(t)
				c.platform.marked(maintainer, noBehaviourMark, false)
				c.push(author, author, "an old commit", start.AddDate(-1, 0, 0), map[string]string{"notes.txt": "notes\n"})

				c.run(then(c)).asIfThereWereNoMark(t)
			})
		}
	})
}

// @verifies REQ-12
func TestTheMarkIsReadFromThePlatform(t *testing.T) {
	t.Run("REQ-12: Who marked the change is read from the platform", func(t *testing.T) {
		const claim = "exempt: no behaviour change, marked by maintainer"
		// claimed is a change whose text and files say it is exempt.
		claimed := func(t *testing.T) *change {
			t.Helper()
			c := unproven(t)
			c.push(author, author, claim+"\n\nExempt: no-behaviour-change", start, map[string]string{
				".eulerline/exempt": claim + "\n",
				"EXEMPT":            claim + "\n",
			})
			c.platform.title, c.platform.body = claim, claim+"\n/exempt no-behaviour-change\n"
			return c
		}
		for name, record := range map[string]func(c *change){
			"there is no mark": func(*change) {},
			"the platform says the Author set the label": func(c *change) {
				c.platform.marked(author, noBehaviourMark, false)
			},
			"the platform has no record of who set the label": func(c *change) {
				c.platform.labels = append(c.platform.labels, noBehaviourMark)
			},
		} {
			t.Run(name, func(t *testing.T) {
				c := claimed(t)
				record(c)

				c.run(synchronized).asIfThereWereNoMark(t)
			})
		}
	})
}
