package action_test

// Who may exempt a change, beyond the scenarios: every way of not being able
// to tell ends with the tests judged as usual. Each case starts from a mark
// that would count, and says why it does not.

import (
	"net/http"
	"strings"
	"testing"
)

// marked is a change whose test passes without it, which another Maintainer
// has marked. Nothing else stands in the way of that mark.
func marked(t *testing.T) *change {
	t.Helper()
	c := unproven(t)
	c.platform.marked(maintainer, noBehaviourMark, false)
	return c
}

var relabeled = trigger{"labeled", noBehaviourMark}

// counted checks that the change was exempt and none of its tests run.
func (o outcome) counted(t *testing.T) {
	t.Helper()
	if !o.passes || o.judged != "" {
		t.Errorf("the mark did not count:\n%s", o.shown)
	}
	o.names(t, "shape_test.sh", "exempt", "no_behaviour_change")
}

// refused checks that the tests were judged as usual, and that the summary
// says why the label did not count.
func (o outcome) refused(t *testing.T, why string) {
	t.Helper()
	o.asIfThereWereNoMark(t)
	want := plain("does not count as an exemption: " + why)
	if !strings.Contains(plain(o.summary), want) {
		t.Errorf("the summary does not say %q:\n%s", want, o.summary)
	}
}

// answers changes what the platform answers for one path.
func answers(path string, edit func(list []map[string]any)) func(c *change) {
	return func(c *change) {
		c.platform.tamper[path] = func(answer any) any {
			edit(answer.([]map[string]any))
			return answer
		}
	}
}

func pullRequestSays(edit func(pr map[string]any)) func(c *change) {
	return func(c *change) {
		c.platform.tamper["pulls/7"] = func(answer any) any {
			edit(answer.(map[string]any))
			return answer
		}
	}
}

func TestWhoMayExempt(t *testing.T) {
	t.Run("the maintain role is enough", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(keeper, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	t.Run("write access is not", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(writer, noBehaviourMark, false)

		c.run(relabeled).refused(t, "writer may not maintain the repository")
	})

	const permission = "collaborators/maintainer/permission"
	const unsaid = "the platform does not say who applied it, or when"
	for name, example := range map[string]struct {
		why     string
		prepare func(c *change)
	}{
		"the permission is refused": {"whether maintainer may maintain the repository cannot be read",
			func(c *change) { c.platform.broken[permission] = http.StatusForbidden }},
		"the permission answer says nothing": {"maintainer may not maintain the repository",
			func(c *change) { c.platform.tamper[permission] = func(any) any { return map[string]any{} } }},
		"the events cannot be read": {"the record of the change request cannot be read",
			func(c *change) { c.platform.broken["issues/7/events"] = http.StatusForbidden }},
		"the events are not a list": {"the record of the change request cannot be read",
			func(c *change) {
				c.platform.tamper["issues/7/events"] = func(any) any { return map[string]any{"message": "no"} }
			}},
		"the commits cannot be read": {"the record of the change request cannot be read",
			func(c *change) { c.platform.broken["pulls/7/commits"] = http.StatusForbidden }},
		"the pushes cannot be read": {"the record of the pushes cannot be read",
			func(c *change) { c.platform.broken["activity"] = http.StatusForbidden }},
		"it is not said whether an app set the label": {"it was applied through an app, or that cannot be ruled out",
			answers("issues/7/events", func(list []map[string]any) { delete(list[len(list)-1], "performed_via_github_app") })},
		"who set the label has no account": {unsaid,
			answers("issues/7/events", func(list []map[string]any) { list[len(list)-1]["actor"] = nil })},
		"when the label was set is not said": {unsaid,
			answers("issues/7/events", func(list []map[string]any) { delete(list[len(list)-1], "created_at") })},
		"the label was not set by a person": {"it was not applied by a person",
			answers("issues/7/events", func(list []map[string]any) {
				list[len(list)-1]["actor"] = user{"group", 2, "Organization"}
			})},
		"who opened the change request is not said": {"the platform does not say who opened the change request",
			pullRequestSays(func(pr map[string]any) { pr["user"] = nil })},
		"the platform lists fewer commits than there are": {"the platform does not list every commit of the change request",
			pullRequestSays(func(pr map[string]any) { pr["commits"] = 251 })},
		"the listed commits do not include the head": {"the platform does not list every commit of the change request",
			answers("pulls/7/commits", func(list []map[string]any) { list[0]["sha"] = strings.Repeat("a", 40) })},
		"a commit has an author without an account": {"a commit in the change request has an author without an account",
			answers("pulls/7/commits", func(list []map[string]any) { list[0]["author"] = nil })},
	} {
		t.Run(name, func(t *testing.T) {
			c := marked(t)
			example.prepare(c)

			c.run(relabeled).refused(t, example.why)
		})
	}
}

func TestWhichLabelCounts(t *testing.T) {
	t.Run("the name is compared without regard to case", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(maintainer, "No Behaviour Change", false)

		c.run(relabeled).counted(t)
	})
	t.Run("the name comes from the input", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(maintainer, "refactor $(echo x)", false)
		c.env = []string{"EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL=refactor $(echo x)"}

		c.run(trigger{"labeled", "refactor"}).counted(t)
	})
	t.Run("an empty input turns the exemption off", func(t *testing.T) {
		c := marked(t)
		c.env = []string{"EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL="}

		c.run(relabeled).asIfThereWereNoMark(t)
	})
	t.Run("the other label counts when the first does not", func(t *testing.T) {
		c := opened(t, map[string]string{"shape_test.sh": passesWithout})
		c.platform.marked(author, noBehaviourMark, false)
		c.platform.marked(maintainer, testsOnlyMark, false)

		o := c.run(trigger{"labeled", testsOnlyMark})

		if !o.passes || o.judged != "" {
			t.Errorf("the mark did not count:\n%s", o.shown)
		}
		o.names(t, "shape_test.sh", "exempt", "tests_only")
	})
	t.Run("the Author sets it again after a Maintainer", func(t *testing.T) {
		c := marked(t)
		c.platform.unmarked(maintainer, noBehaviourMark)
		c.platform.marked(author, noBehaviourMark, false)

		c.run(relabeled).refused(t, "the person who applied it opened the change request")
	})
	t.Run("the record says it was taken away since", func(t *testing.T) {
		c := marked(t)
		c.platform.unmarked(maintainer, noBehaviourMark)
		c.platform.labels = []string{noBehaviourMark}

		c.run(relabeled).refused(t, "the platform has no record of who applied it")
	})
}
