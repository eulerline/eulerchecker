package action_test

// When a mark lapses, and when the platform's record is not whole enough to
// tell.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	pushedSince    = "commits were pushed after it was applied, or at the same moment"
	baseSince      = "the base branch was changed or rewritten after it was applied"
	movedSince     = "the change has started from another commit since it was applied"
	unknownRewrite = "whether the base branch was rewritten after it was applied cannot be established"
	incomplete     = "the platform's record does not say who pushed every commit, and when"
	noStart        = "the record of the pushes does not go back to the start of the change"
	theyPushed     = "the person who applied it pushed to the branch of the change request"
)

// onBase is a new commit on top of another that changes nothing.
func (c *change) onBase(parent, message string) string {
	c.t.Helper()
	sha := c.git("commit-tree", parent+"^{tree}", "-p", parent, "-m", message)
	c.git("push", "-q", "-f", "origin", sha+":refs/heads/main")
	return sha
}

func more(c *change, by user, path string) {
	c.t.Helper()
	c.push(author, by, "more", start, map[string]string{path: "notes\n"})
}

func TestPushesAfterAMark(t *testing.T) {
	t.Run("someone other than the Author pushed", func(t *testing.T) {
		c := marked(t)
		more(c, writer, "notes.txt")

		c.run(synchronized).refused(t, pushedSince)
	})
	t.Run("in the same second", func(t *testing.T) {
		c := marked(t)
		more(c, author, "notes.txt")
		c.platform.records[len(c.platform.records)-1].at = c.platform.records[len(c.platform.records)-2].at

		c.run(synchronized).refused(t, pushedSince)
	})
	t.Run("a mark set again after the push counts", func(t *testing.T) {
		c := marked(t)
		more(c, author, "notes.txt")
		c.platform.unmarked(maintainer, noBehaviourMark)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
}

func TestChangesOfTheBaseAndAMark(t *testing.T) {
	for _, kind := range []string{"base_ref_changed", "base_ref_force_pushed", "automatic_base_change_succeeded"} {
		t.Run(kind+" after it", func(t *testing.T) {
			c := marked(t)
			c.platform.event(kind, workflow)

			c.run(synchronized).refused(t, baseSince)
		})
		t.Run(kind+" before it", func(t *testing.T) {
			c := unproven(t)
			c.platform.event(kind, workflow)
			c.platform.marked(maintainer, noBehaviourMark, false)

			c.run(relabeled).counted(t)
		})
	}
	t.Run("changed in the same second", func(t *testing.T) {
		c := marked(t)
		c.platform.event("base_ref_changed", workflow)
		c.platform.records[len(c.platform.records)-1].at = c.platform.records[len(c.platform.records)-2].at

		c.run(synchronized).refused(t, baseSince)
	})
	t.Run("the base gains commits and the change starts where it did", func(t *testing.T) {
		c := marked(t)
		c.platform.baseUpdated("push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "more"))

		c.run(synchronized).counted(t)
	})
	t.Run("the base takes a commit of the change", func(t *testing.T) {
		c := unproven(t)
		old, first := c.platform.baseSHA, c.platform.headSHA
		more(c, author, "notes.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		c.git("push", "-q", "origin", first+":refs/heads/main")
		c.platform.baseUpdated("push", old, first)
		// Then it gains another, which leaves the start where that put it.
		c.platform.baseUpdated("push", first, c.onBase(first, "more"))

		o := c.run(synchronized)

		if o.passes || !strings.Contains(plain(o.summary), plain(movedSince)) {
			t.Errorf("want the label refused because %q:\n%s", movedSince, o.shown)
		}
	})
	t.Run("the base was rewritten and the start kept", func(t *testing.T) {
		c := marked(t)
		c.platform.baseUpdated("force_push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "again"))

		c.run(synchronized).refused(t, movedSince)
	})
	t.Run("the base was rewritten before the mark", func(t *testing.T) {
		c := unproven(t)
		c.platform.baseUpdated("force_push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "again"))
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	// A commit the checkout does not hold is looked up on the platform.
	gone := strings.Repeat("d", 40)
	t.Run("the base was at a commit that is gone, and the platform knows it", func(t *testing.T) {
		c := marked(t)
		c.platform.mergeBases = map[string]string{gone: c.platform.baseSHA}
		c.platform.records[0].after = gone
		c.platform.baseUpdated("push", gone, c.platform.baseSHA)

		c.run(synchronized).counted(t)
	})
	t.Run("the base was at a commit from which the change started elsewhere", func(t *testing.T) {
		c := marked(t)
		c.platform.mergeBases = map[string]string{gone: strings.Repeat("e", 40)}
		c.platform.records[0].after = gone
		c.platform.baseUpdated("push", gone, c.platform.baseSHA)

		c.run(synchronized).refused(t, movedSince)
	})
	t.Run("the base was at a commit nobody can look up", func(t *testing.T) {
		c := marked(t)
		c.platform.records[0].after = gone
		c.platform.baseUpdated("push", gone, c.platform.baseSHA)

		c.run(synchronized).refused(t, unknownRewrite)
	})
	t.Run("the record of the base branch is behind it", func(t *testing.T) {
		c := marked(t)
		c.platform.baseUpdated("push", c.platform.baseSHA, c.platform.baseSHA)
		c.platform.records[len(c.platform.records)-1].after = gone

		c.run(synchronized).refused(t, unknownRewrite)
	})
	t.Run("the record of the base branch has no time", func(t *testing.T) {
		c := marked(t)
		c.platform.baseUpdated("push", c.platform.baseSHA, c.platform.baseSHA)
		c.platform.tamper["activity"] = func(answer any) any {
			for _, entry := range answer.([]map[string]any) {
				if entry["ref"] == "refs/heads/main" {
					delete(entry, "timestamp")
				}
			}
			return answer
		}

		c.run(synchronized).refused(t, unknownRewrite)
	})
}

// gaps changes the record of the pushes, which is newest first.
func gaps(c *change, edit func(list []map[string]any) []map[string]any) {
	c.platform.tamper["activity"] = func(answer any) any {
		list := answer.([]map[string]any)
		if len(list) == 0 || list[0]["ref"] != "refs/heads/feature" {
			return answer
		}
		return edit(list)
	}
}

func TestGapsInTheRecordOfThePushes(t *testing.T) {
	// threePushes is a marked change that was pushed three times before.
	threePushes := func(t *testing.T) *change {
		t.Helper()
		c := unproven(t)
		more(c, author, "one.txt")
		more(c, author, "two.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		return c
	}
	t.Run("whole", func(t *testing.T) {
		threePushes(t).run(relabeled).counted(t)
	})
	for name, example := range map[string]struct {
		why  string
		edit func(list []map[string]any) []map[string]any
	}{
		"empty": {noStart, func([]map[string]any) []map[string]any { return []map[string]any{} }},
		"the first push is missing": {noStart,
			func(l []map[string]any) []map[string]any { return l[:2] }},
		"a push in the middle is missing": {incomplete,
			func(l []map[string]any) []map[string]any { return []map[string]any{l[0], l[2]} }},
		"the last push is missing": {incomplete,
			func(l []map[string]any) []map[string]any { return l[1:] }},
		"nobody is named for a push": {incomplete,
			func(l []map[string]any) []map[string]any { l[1]["actor"] = nil; return l }},
		"a push has no time": {incomplete,
			func(l []map[string]any) []map[string]any { delete(l[1], "timestamp"); return l }},
	} {
		t.Run(name, func(t *testing.T) {
			c := threePushes(t)
			gaps(c, example.edit)

			c.run(relabeled).refused(t, example.why)
		})
	}
	t.Run("the branch was created with the change", func(t *testing.T) {
		c := marked(t)
		gaps(c, func(l []map[string]any) []map[string]any { l[0]["before"] = strings.Repeat("0", 40); return l })

		c.run(relabeled).counted(t)
	})
}

func TestAForkAsTheHead(t *testing.T) {
	// forked is a change whose head branch is in another repository.
	forked := func(t *testing.T, pusher user) *change {
		t.Helper()
		c := unproven(t)
		c.platform.headRepo = "contributor/project"
		more(c, pusher, "notes.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		return c
	}
	t.Run("the pushes are read from the fork", func(t *testing.T) {
		forked(t, author).run(relabeled).counted(t)
	})
	t.Run("the Maintainer pushed to the fork", func(t *testing.T) {
		forked(t, maintainer).run(relabeled).refused(t, theyPushed)
	})
}

func TestRecordsOnSeveralPages(t *testing.T) {
	// paged is a marked change whose records come one entry at a time.
	paged := func(t *testing.T, before func(c *change)) *change {
		t.Helper()
		c := unproven(t)
		before(c)
		c.platform.pageSize = 1
		return c
	}
	t.Run("the mark is on the last page", func(t *testing.T) {
		c := paged(t, func(c *change) {
			more(c, author, "notes.txt")
			c.platform.event("subscribed", triager)
			c.platform.marked(maintainer, noBehaviourMark, false)
		})

		c.run(relabeled).counted(t)
	})
	t.Run("the removal of the label is on a later page", func(t *testing.T) {
		c := paged(t, func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.platform.unmarked(maintainer, noBehaviourMark)
			c.platform.labels = []string{noBehaviourMark}
		})

		c.run(relabeled).refused(t, "the platform has no record of who applied it")
	})
	t.Run("the Maintainer's push is on a later page", func(t *testing.T) {
		c := paged(t, func(c *change) {
			more(c, maintainer, "one.txt")
			more(c, author, "two.txt")
			c.platform.marked(maintainer, noBehaviourMark, false)
		})

		c.run(relabeled).refused(t, theyPushed)
	})
	t.Run("a rewrite of the base is on a later page", func(t *testing.T) {
		c := paged(t, func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			first := c.onBase(c.platform.baseSHA, "again")
			c.platform.baseUpdated("force_push", c.platform.baseSHA, first)
			c.platform.baseUpdated("push", first, c.onBase(first, "more"))
		})

		c.run(synchronized).refused(t, movedSince)
	})
	t.Run("a page cannot be read", func(t *testing.T) {
		c := paged(t, func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.platform.event("subscribed", triager)
		})
		c.platform.brokenPage = 2

		c.run(synchronized).refused(t, "the record of the change request cannot be read")
	})
	t.Run("a next page elsewhere is not asked, so the token stays", func(t *testing.T) {
		var asked atomic.Int32
		elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
		t.Cleanup(elsewhere.Close)
		c := paged(t, func(c *change) {
			c.platform.marked(maintainer, noBehaviourMark, false)
			c.platform.event("subscribed", triager)
		})
		c.platform.nextAt = elsewhere.URL

		c.run(synchronized).refused(t, "the record of the change request cannot be read")
		if n := asked.Load(); n != 0 {
			t.Errorf("another host was asked %d times", n)
		}
	})
}

// A commit's own dates are the committer's to choose, so a later one changes
// nothing either.
func TestALaterCommitDateDoesNotLapseAMark(t *testing.T) {
	c := unproven(t)
	c.push(author, author, "dated ahead", start.Add(1000*time.Hour), map[string]string{"notes.txt": "notes\n"})
	c.platform.marked(maintainer, noBehaviourMark, false)

	c.run(relabeled).counted(t)
}
