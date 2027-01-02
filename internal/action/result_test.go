package action_test

// REQ-11: a change request shows one check, and it follows the verdict.

import "testing"

// oneCheck checks that the run added no check or status beside itself.
func (o outcome) oneCheck(t *testing.T) {
	t.Helper()
	if len(o.written) != 0 {
		t.Errorf("the Reviewer would see more than one check: %v", o.written)
	}
}

// @verifies REQ-11
func TestTheCheckFollowsTheVerdict(t *testing.T) {
	t.Run("REQ-11: The Reviewer sees the verdict on the change request", func(t *testing.T) {
		const greeting = "greet() { echo hello; }\n"
		type named struct{ test, verdict, reason string }
		depends := named{"greet_test.sh", "falsified", "failed_without_change"}
		for _, example := range []struct {
			result string
			files  map[string]string
			mark   string
			passes bool
			tests  []named
		}{
			{
				result: "falsified",
				files: map[string]string{"greet.sh": greeting,
					"greet_test.sh": dependsOnTheChange, "more_test.sh": dependsOnTheChange},
				passes: true,
				tests:  []named{depends, {"more_test.sh", "falsified", "failed_without_change"}},
			},
			{
				result: "exempt",
				files:  map[string]string{"greet.sh": "greet() { echo \"hi\"; }\n", "shape_test.sh": passesWithout},
				mark:   noBehaviourMark,
				passes: true,
				tests:  []named{{"shape_test.sh", "exempt", "no_behaviour_change"}},
			},
			{
				result: "not falsified",
				files: map[string]string{"greet.sh": greeting,
					"greet_test.sh": dependsOnTheChange, "shape_test.sh": passesWithout},
				tests: []named{depends, {"shape_test.sh", "not_falsified", "passed_without_change"}},
			},
			{
				result: "cannot falsify",
				files: map[string]string{"greet.sh": greeting,
					"greet_test.sh": dependsOnTheChange, "broken_test.sh": "false\n"},
				tests: []named{depends, {"broken_test.sh", "cannot_falsify", "fails_at_head"}},
			},
		} {
			t.Run(example.result, func(t *testing.T) {
				c := opened(t, example.files)
				event := synchronized
				if example.mark != "" {
					c.platform.marked(maintainer, example.mark, false)
					event = trigger{"labeled", example.mark}
				}

				o := c.run(event)

				if o.passes != example.passes {
					t.Errorf("the check passes: %v, want %v\n%s", o.passes, example.passes, o.shown)
				}
				o.oneCheck(t)
				for _, n := range example.tests {
					o.names(t, n.test, n.verdict, n.reason)
				}
			})
		}
	})
}

// @verifies REQ-11
func TestARunWithoutAnAnswer(t *testing.T) {
	t.Run("REQ-11: A run that reaches no answer is not a pass", func(t *testing.T) {
		// Each change would pass if its run reached an answer.
		files := map[string]string{"greet.sh": "greet() { echo hello; }\n", "greet_test.sh": dependsOnTheChange}
		// brokenBase is a change request on a base with this configuration.
		brokenBase := func(t *testing.T, config string) *change {
			t.Helper()
			c := opened(t, files)
			c.git("switch", "-q", "main")
			c.write(configFile, config)
			c.platform.baseSHA = c.commit("the base moves on", start)
			c.git("push", "-q", "origin", "main")
			c.git("switch", "-q", "feature")
			c.git("rebase", "-q", "main")
			head := c.git("rev-parse", "HEAD")
			c.platform.commits[0].sha = head
			c.platform.pushed(author, c.platform.headSHA, head)
			return c
		}
		for name, prepare := range map[string]func(t *testing.T) *change{
			"the configuration is wrong": func(t *testing.T) *change {
				return brokenBase(t, "{\n")
			},
			"the program is killed during the run": func(t *testing.T) *change {
				return brokenBase(t, testCommand(t, `kill -KILL $PPID`))
			},
			"the program ends with an internal error": func(t *testing.T) *change {
				c := opened(t, files)
				c.platform.releases["v"+version] = standIn("echo 'internal error' >&2; exit 1")
				return c
			},
			"the version cannot be fetched": func(t *testing.T) *change {
				c := opened(t, files)
				c.platform.releases["v"+version] = map[string][]byte{}
				return c
			},
		} {
			t.Run(name, func(t *testing.T) {
				c := prepare(t)

				o := c.run(synchronized)

				if o.passes {
					t.Errorf("the check passes although the run reached no answer:\n%s", o.shown)
				}
				o.oneCheck(t)
			})
		}
	})
}

// mergedBase is a change request that has taken in a commit its base gained,
// and a run that was started with the base commit from before it.
func mergedBase(t *testing.T, files map[string]string, mark string) (*change, trigger) {
	t.Helper()
	c := opened(t, files)
	older := c.platform.baseSHA
	newer := c.onBase(older, "more")
	c.platform.baseUpdated("push", older, newer)
	before := c.platform.headSHA
	c.git("merge", "-q", "--no-ff", "-m", "merge main", newer)
	head := c.git("rev-parse", "HEAD")
	c.platform.commits = append(c.platform.commits, commit{head, author, author, "merge main", start})
	c.platform.pushed(author, before, head)
	event := synchronized
	if mark != "" {
		c.platform.marked(maintainer, mark, false)
		event = trigger{"labeled", mark}
	}
	c.started = c.platform.pullRequest()
	c.started["base"].(map[string]any)["sha"] = older
	return c, event
}

// @verifies REQ-11
func TestTheVerdictOfARunStartedWithAnOlderBaseCommit(t *testing.T) {
	t.Run("REQ-11: The Reviewer sees the verdict on the change request - the run was started with an older base commit", func(t *testing.T) {
		const greeting = "greet() { echo hello; }\n"
		type named struct{ test, verdict, reason string }
		depends := named{"greet_test.sh", "falsified", "failed_without_change"}
		for _, example := range []struct {
			result string
			files  map[string]string
			mark   string
			passes bool
			tests  []named
		}{
			{
				result: "falsified",
				files:  map[string]string{"greet.sh": greeting, "greet_test.sh": dependsOnTheChange},
				passes: true,
				tests:  []named{depends},
			},
			{
				result: "exempt",
				files:  map[string]string{"greet.sh": "greet() { echo \"hi\"; }\n", "shape_test.sh": passesWithout},
				mark:   noBehaviourMark,
				passes: true,
				tests:  []named{{"shape_test.sh", "exempt", "no_behaviour_change"}},
			},
			{
				result: "not falsified",
				files: map[string]string{"greet.sh": greeting,
					"greet_test.sh": dependsOnTheChange, "shape_test.sh": passesWithout},
				tests: []named{depends, {"shape_test.sh", "not_falsified", "passed_without_change"}},
			},
			{
				result: "cannot falsify",
				files: map[string]string{"greet.sh": greeting,
					"greet_test.sh": dependsOnTheChange, "broken_test.sh": "false\n"},
				tests: []named{depends, {"broken_test.sh", "cannot_falsify", "fails_at_head"}},
			},
		} {
			t.Run(example.result, func(t *testing.T) {
				c, event := mergedBase(t, example.files, example.mark)

				o := c.run(event)

				if o.passes != example.passes {
					t.Errorf("the check passes: %v, want %v\n%s", o.passes, example.passes, o.shown)
				}
				o.oneCheck(t)
				for _, n := range example.tests {
					o.names(t, n.test, n.verdict, n.reason)
				}
			})
		}
	})
}
