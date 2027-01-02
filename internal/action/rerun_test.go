package action_test

// A re-run on GitHub carries the event that started the run. What is there now
// is read from the platform, and a run that would judge something else fails.

import (
	"net/http"
	"strings"
	"testing"
)

// noVerdict checks that the run failed without judging, and says why.
func (o outcome) noVerdict(t *testing.T, why string) {
	t.Helper()
	if o.passes {
		t.Errorf("the check passes:\n%s", o.shown)
	}
	if o.judged != "" {
		t.Errorf("a test was run: %q", o.judged)
	}
	for _, want := range []string{"no verdict", why} {
		if !strings.Contains(plain(o.summary), plain(want)) {
			t.Errorf("the summary does not say %q:\n%s", want, o.shown)
		}
	}
}

// proven is a change whose test depends on it, so the check is green.
func proven(t *testing.T) *change {
	t.Helper()
	return opened(t, map[string]string{"greet.sh": "greet() { echo hello; }\n", "greet_test.sh": dependsOnTheChange})
}

// green runs the check for a proven change, keeps the event it ran for, and
// forgets which tests ran.
func green(t *testing.T, c *change) {
	t.Helper()
	c.started = c.platform.pullRequest()
	if o := c.run(synchronized); !o.passes {
		t.Fatalf("the first run is not green:\n%s", o.shown)
	}
	c.forget()
}

func TestRerunOfAGreenRun(t *testing.T) {
	t.Run("after the change request was pointed at another base", func(t *testing.T) {
		c := proven(t)
		green(t, c)
		c.platform.baseChanged(author, "release", c.platform.baseSHA)

		c.run(synchronized).noVerdict(t, "pointed at the base branch release")
	})
	t.Run("after new commits were pushed", func(t *testing.T) {
		c := proven(t)
		green(t, c)
		more(c, author, "notes.txt")

		c.run(synchronized).noVerdict(t, "the head of the change request is now "+c.platform.headSHA)
	})
	t.Run("after the base branch was rewritten", func(t *testing.T) {
		c := proven(t)
		old := c.platform.baseSHA
		// The base holds the first commit of the change, until it is rewritten.
		first := c.platform.headSHA
		c.push(author, author, "more", start, map[string]string{"more.sh": "x\n", "more_test.sh": "[ -f more.sh ]\n"})
		c.git("push", "-q", "origin", first+":refs/heads/main")
		c.platform.baseSHA = first
		green(t, c)
		c.platform.baseUpdated("force_push", first, old)
		c.git("push", "-q", "-f", "origin", old+":refs/heads/main")

		c.run(synchronized).noVerdict(t, "now starts from another commit")
	})
	t.Run("after the label was taken away", func(t *testing.T) {
		c := marked(t)
		green(t, c)
		c.platform.unmarked(maintainer, noBehaviourMark)

		c.run(synchronized).asIfThereWereNoMark(t)
	})
	t.Run("after the base gained commits, which changes nothing", func(t *testing.T) {
		c := proven(t)
		green(t, c)
		c.platform.baseUpdated("push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "more"))

		o := c.run(synchronized)

		if !o.passes {
			t.Errorf("the check fails:\n%s", o.shown)
		}
	})
}

func TestWhenTheCurrentStateIsNotWhatWasAskedFor(t *testing.T) {
	const unreadable = "the current base and head of the change request cannot be read"
	for name, example := range map[string]struct {
		why     string
		prepare func(c *change)
	}{
		"the change request cannot be read": {unreadable,
			func(c *change) { c.platform.broken["pulls/7"] = http.StatusNotFound }},
		"it names no head": {unreadable, pullRequestSays(func(pr map[string]any) { delete(pr, "head") })},
		"it names no base": {unreadable, pullRequestSays(func(pr map[string]any) { delete(pr, "base") })},
		"the checkout is not the head": {"the checkout is at",
			func(c *change) {
				c.checkout = c.git("commit-tree", "HEAD^{tree}", "-p", c.platform.baseSHA, "-p", c.platform.headSHA, "-m", "merge")
			}},
		"the history is not whole": {"does not hold the full history",
			func(c *change) { c.write(".git/shallow", c.platform.baseSHA+"\n") }},
		"the change starts from two commits": {"starts from more than one commit",
			func(c *change) {
				tree := c.platform.baseSHA + "^{tree}"
				left := c.git("commit-tree", tree, "-p", c.platform.baseSHA, "-m", "left")
				right := c.git("commit-tree", tree, "-p", c.platform.baseSHA, "-m", "right")
				tip := c.git("commit-tree", tree, "-p", left, "-p", right, "-m", "base")
				head := c.git("commit-tree", c.platform.headSHA+"^{tree}", "-p", right, "-p", left, "-m", "head")
				c.platform.baseSHA, c.platform.headSHA = tip, head
			}},
		"the run is of pull_request_target": {"runs only on the pull_request event",
			func(c *change) { c.env = []string{"GITHUB_EVENT_NAME=pull_request_target"} }},
		"there is no token": {"GITHUB_TOKEN is not set",
			func(c *change) { c.env = []string{"GITHUB_TOKEN="} }},
	} {
		t.Run(name, func(t *testing.T) {
			c := proven(t)
			example.prepare(c)

			c.run(synchronized).noVerdict(t, example.why)
		})
	}
}

func TestTheBaseMustBeProtected(t *testing.T) {
	const unreadable = "whether the base branch main is protected cannot be read"
	commit := map[string]any{"sha": strings.Repeat("a", 40)}
	for name, example := range map[string]struct {
		why     string
		prepare func(c *change)
	}{
		"it is not protected": {"the base branch main is not protected",
			func(c *change) {
				c.platform.protection = map[string]any{"protected": false, "commit": map[string]any{"sha": c.platform.baseSHA}}
			}},
		"it is refused":   {unreadable, func(c *change) { c.platform.broken["branches/main"] = http.StatusForbidden }},
		"it is not found": {unreadable, func(c *change) { c.platform.broken["branches/main"] = http.StatusNotFound }},
		"the answer does not say": {unreadable,
			func(c *change) { c.platform.protection = map[string]any{"commit": commit} }},
		"the answer says it in words": {unreadable,
			func(c *change) { c.platform.protection = map[string]any{"protected": "true", "commit": commit} }},
		"the answer names no commit": {unreadable,
			func(c *change) { c.platform.protection = map[string]any{"protected": true} }},
	} {
		t.Run(name, func(t *testing.T) {
			c := proven(t)
			example.prepare(c)

			c.run(synchronized).noVerdict(t, example.why)
		})
	}
	// A mark does not make up for it.
	t.Run("and an exempt change is no exception", func(t *testing.T) {
		c := marked(t)
		c.platform.protection = map[string]any{"protected": false, "commit": map[string]any{"sha": c.platform.baseSHA}}

		c.run(relabeled).noVerdict(t, "is not protected")
	})
	t.Run("its name may hold a slash and a hash", func(t *testing.T) {
		c := proven(t)
		c.platform.baseRef = "release/#1"

		o := c.run(synchronized)

		if !o.passes {
			t.Errorf("the check fails:\n%s", o.shown)
		}
	})
}

// @verifies REQ-11
func TestABaseCommitTheBaseBranchDoesNotHold(t *testing.T) {
	t.Run("REQ-11: A run that reaches no answer is not a pass - the base commit of the event is not on the base branch", func(t *testing.T) {
		// Each names the base commit of the event, of a change that would pass.
		for name, named := range map[string]func(c *change) string{
			"a rewrite dropped it, and the change starts where it did": func(c *change) string {
				old := c.platform.baseSHA
				dropped := c.onBase(old, "dropped")
				c.platform.baseUpdated("push", old, dropped)
				c.platform.baseUpdated("force_push", dropped, c.onBase(old, "instead"))
				return dropped
			},
			// The platform could say that the change starts where it did.
			"the checkout does not hold it": func(c *change) string {
				gone := strings.Repeat("d", 40)
				c.platform.mergeBases = map[string]string{gone: c.platform.baseSHA}
				return gone
			},
			"it is a name, not a commit": func(c *change) string { return "main" },
			// The change starts where it did here too.
			"the base branch was set back to before it": func(c *change) string {
				old := c.platform.baseSHA
				dropped := c.onBase(old, "dropped")
				c.platform.baseUpdated("push", old, dropped)
				c.git("push", "-q", "-f", "origin", old+":refs/heads/main")
				c.platform.baseUpdated("force_push", dropped, old)
				return dropped
			},
		} {
			t.Run(name, func(t *testing.T) {
				c := proven(t)
				base := named(c)
				c.started = c.platform.pullRequest()
				c.started["base"].(map[string]any)["sha"] = base

				c.run(synchronized).noVerdict(t, "the base commit this run was started for")
			})
		}
	})
}

// takesIn merges a commit of the base into the change, and pushes the merge.
func takesIn(c *change, sha string) {
	c.t.Helper()
	before := c.platform.headSHA
	c.git("merge", "-q", "--no-ff", "-m", "merge main", sha)
	head := c.git("rev-parse", "HEAD")
	c.platform.commits = append(c.platform.commits, commit{head, author, author, "merge main", start})
	c.platform.pushed(author, before, head)
}

// startedWith makes the next run one that was started with this base commit.
func startedWith(c *change, base string) {
	c.started = c.platform.pullRequest()
	c.started["base"].(map[string]any)["sha"] = base
}

// from checks that the summary says which commit the tests were judged from.
func (o outcome) from(t *testing.T, sha string) {
	t.Helper()
	if !strings.Contains(o.summary, "from commit "+sha) {
		t.Errorf("the summary does not say the change was judged from %s:\n%s", sha, o.shown)
	}
}

// partlyMerged is a change that has taken in the first of three commits its
// base gained.
func partlyMerged(t *testing.T) (c *change, older, taken, between string) {
	t.Helper()
	c = proven(t)
	older = c.platform.baseSHA
	taken = c.onBase(older, "one")
	c.platform.baseUpdated("push", older, taken)
	between = c.onBase(taken, "two")
	c.platform.baseUpdated("push", taken, between)
	c.platform.baseUpdated("push", between, c.onBase(between, "three"))
	takesIn(c, taken)
	return c, older, taken, between
}

// @verifies REQ-11
func TestARunStartedBehindABaseThatIsPartlyMerged(t *testing.T) {
	t.Run("REQ-11: The Reviewer sees the verdict on the change request - the change has merged part of what the base branch gained since", func(t *testing.T) {
		c, older, taken, _ := partlyMerged(t)
		startedWith(c, older)

		o := c.run(synchronized)

		if !o.passes {
			t.Errorf("the check fails:\n%s", o.shown)
		}
		o.names(t, "greet_test.sh", "falsified", "failed_without_change")
		o.from(t, taken)
	})
}

// The base commit of the event is held against the tip of the base branch, not
// against where the change starts.
func TestARunStartedWithABaseCommitTheChangeHasNotTakenIn(t *testing.T) {
	c, _, taken, between := partlyMerged(t)
	startedWith(c, between)

	o := c.run(synchronized)

	if !o.passes {
		t.Errorf("the check fails:\n%s", o.shown)
	}
	o.from(t, taken)
}

// A base branch that has taken in commits of the change moves where the change
// starts. A run started before that judges from the later commit, and the marks
// lapse as they do for any other run.
func TestARunStartedBeforeTheBaseTookCommitsOfTheChange(t *testing.T) {
	// taken is a change of two commits whose base branch took the first, and
	// then gained another. The run was started before that.
	taken := func(t *testing.T, markedFirst bool) (*change, string) {
		t.Helper()
		c := unproven(t)
		older, first := c.platform.baseSHA, c.platform.headSHA
		c.push(author, author, "more", start, map[string]string{"later.sh": "x\n", "later_test.sh": "true\n"})
		if markedFirst {
			c.platform.marked(maintainer, noBehaviourMark, false)
		}
		c.git("push", "-q", "origin", first+":refs/heads/main")
		c.platform.baseUpdated("push", older, first)
		c.platform.baseUpdated("push", first, c.onBase(first, "more"))
		if !markedFirst {
			c.platform.marked(maintainer, noBehaviourMark, false)
		}
		startedWith(c, older)
		return c, first
	}
	t.Run("a mark from before lapses", func(t *testing.T) {
		c, first := taken(t, true)

		o := c.run(synchronized)

		if o.passes {
			t.Errorf("the check passes:\n%s", o.shown)
		}
		if !strings.Contains(plain(o.summary), plain(movedSince)) {
			t.Errorf("want the label refused because %q:\n%s", movedSince, o.shown)
		}
		o.names(t, "later_test.sh", "not_falsified", "passed_without_change")
		o.from(t, first)
		if strings.Contains(o.judged, "shape_test.sh") {
			t.Errorf("a test the base branch already holds was judged: %q", o.judged)
		}
	})
	t.Run("a mark set since counts", func(t *testing.T) {
		c, _ := taken(t, false)

		o := c.run(relabeled)

		if !o.passes || o.judged != "" {
			t.Errorf("the mark did not count:\n%s", o.shown)
		}
		o.names(t, "later_test.sh", "exempt", "no_behaviour_change")
	})
}
