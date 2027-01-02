package action_test

// A mark counts only when the platform's record of both branches is whole: who
// pushed to the head, back to its beginning, and what became of the base, back
// to before the mark.

import (
	"net/http"
	"strings"
	"testing"
)

// theMaintainersPush is a change whose one commit the Author wrote and the
// Maintainer pushed.
func theMaintainersPush(t *testing.T) *change {
	t.Helper()
	c := unproven(t)
	c.platform.records[len(c.platform.records)-1].actor = maintainer
	return c
}

func TestEveryPushToTheBranchCounts(t *testing.T) {
	for name, again := range map[string]func(p *platform, head, base string){
		"the branch is reset to the base and pushed again": func(p *platform, head, base string) {
			p.pushed(author, head, base)
			p.pushed(author, base, head)
		},
		"the branch is deleted and created again": func(p *platform, head, base string) {
			p.pushed(author, head, none)
			p.pushed(author, none, head)
		},
		"both, one after the other": func(p *platform, head, base string) {
			p.pushed(author, head, base)
			p.pushed(author, base, none)
			p.pushed(author, none, head)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := theMaintainersPush(t)
			again(c.platform, c.platform.headSHA, c.platform.baseSHA)
			c.platform.marked(maintainer, noBehaviourMark, false)

			c.run(relabeled).refused(t, theyPushed)
		})
		t.Run(name+", and the Maintainer never pushed", func(t *testing.T) {
			c := unproven(t)
			again(c.platform, c.platform.headSHA, c.platform.baseSHA)
			c.platform.marked(maintainer, noBehaviourMark, false)

			c.run(relabeled).counted(t)
		})
	}
	t.Run("the Maintainer pushed a commit that is no longer in the branch", func(t *testing.T) {
		c := unproven(t)
		head, base, gone := c.platform.headSHA, c.platform.baseSHA, strings.Repeat("d", 40)
		c.platform.pushed(maintainer, head, gone)
		c.platform.pushed(author, gone, base)
		c.platform.pushed(author, base, head)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).refused(t, theyPushed)
	})
	t.Run("the Maintainer only created the branch at the base", func(t *testing.T) {
		c := unproven(t)
		first := len(c.platform.records) - 1
		push := c.platform.records[first]
		created := push
		created.actor, created.before, created.after = maintainer, none, c.platform.baseSHA
		c.platform.records = append(c.platform.records[:first], created)
		c.platform.pushed(author, push.before, push.after)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	t.Run("the Maintainer only deleted the branch", func(t *testing.T) {
		c := unproven(t)
		head := c.platform.headSHA
		c.platform.pushed(maintainer, head, none)
		c.platform.pushed(author, none, head)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	t.Run("a push before the reset is missing", func(t *testing.T) {
		c := theMaintainersPush(t)
		head, base := c.platform.headSHA, c.platform.baseSHA
		c.platform.pushed(author, head, base)
		c.platform.pushed(author, base, head)
		c.platform.marked(maintainer, noBehaviourMark, false)
		gaps(c, func(l []map[string]any) []map[string]any { return l[:2] })

		c.run(relabeled).refused(t, noStart)
	})
}

// Only the id of no commit in full, or a commit of the base, is where a whole
// record begins.
func TestWhereTheRecordOfThePushesBegins(t *testing.T) {
	for name, before := range map[string]any{
		"empty":                       "",
		"null":                        nil,
		"not there":                   "absent",
		"a number":                    0,
		"zeros, but too few":          "0000000",
		"zeros, but too many":         none + "0",
		"the name of the base branch": "main",
		"the first part of an id":     "short",
		"a commit nobody knows":       strings.Repeat("d", 40),
	} {
		t.Run(name, func(t *testing.T) {
			c := marked(t)
			gaps(c, func(l []map[string]any) []map[string]any {
				l[0]["before"] = before
				switch before {
				case "absent":
					delete(l[0], "before")
				case "short":
					l[0]["before"] = c.platform.baseSHA[:12]
				}
				return l
			})

			c.run(relabeled).refused(t, noStart)
		})
	}
	t.Run("empty in the middle, with the Maintainer's push before it", func(t *testing.T) {
		c := theMaintainersPush(t)
		more(c, author, "notes.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		gaps(c, func(l []map[string]any) []map[string]any { l[0]["before"] = ""; return l })

		c.run(relabeled).refused(t, incomplete)
	})
	t.Run("null on both sides of a gap", func(t *testing.T) {
		c := unproven(t)
		more(c, author, "notes.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		gaps(c, func(l []map[string]any) []map[string]any {
			l[0]["before"], l[1]["after"] = nil, nil
			return l
		})

		c.run(relabeled).refused(t, incomplete)
	})
	t.Run("an entry that names no branch", func(t *testing.T) {
		c := marked(t)
		gaps(c, func(l []map[string]any) []map[string]any { return append(l, map[string]any{}) })

		c.run(relabeled).refused(t, "the record of the pushes cannot be read")
	})
}

// baseRecord changes the record of the base branch, which is newest first.
func baseRecord(c *change, edit func(list []map[string]any) any) {
	c.platform.tamper["activity"] = func(answer any) any {
		list := answer.([]map[string]any)
		if len(list) == 0 || list[0]["ref"] != "refs/heads/main" {
			return answer
		}
		return edit(list)
	}
}

func TestTheRecordOfTheBaseMustBeWhole(t *testing.T) {
	// updated is a marked change whose base gained two commits after the mark.
	// Neither moved where the change starts.
	updated := func(t *testing.T) *change {
		t.Helper()
		c := marked(t)
		for range 2 {
			c.platform.baseUpdated("push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "more"))
		}
		return c
	}
	t.Run("whole", func(t *testing.T) {
		updated(t).run(synchronized).counted(t)
	})
	for name, edit := range map[string]func(l []map[string]any) any{
		"empty":         func([]map[string]any) any { return []any{} },
		"null":          func([]map[string]any) any { return nil },
		"a null entry":  func([]map[string]any) any { return []any{nil} },
		"an empty text": func([]map[string]any) any { return []any{""} },
		"an entry that names no branch": func(l []map[string]any) any {
			return append(l, map[string]any{})
		},
		"nothing from before the mark":    func(l []map[string]any) any { return l[:2] },
		"an update after it is missing":   func(l []map[string]any) any { return []any{l[0], l[2]} },
		"the newest update is missing":    func(l []map[string]any) any { return l[1:] },
		"an update does not say its kind": func(l []map[string]any) any { delete(l[1], "activity_type"); return l },
		"an update is of an unknown kind": func(l []map[string]any) any { l[1]["activity_type"] = "rewrite"; return l },
		"an update has no before":         func(l []map[string]any) any { l[1]["before"] = nil; return l },
		"a time with parts of a second": func(l []map[string]any) any {
			l[1]["timestamp"] = "2026-06-01T12:04:00.500Z"
			return l
		},
		"a time with an offset": func(l []map[string]any) any {
			l[1]["timestamp"] = "2026-06-01T12:04:00+00:00"
			return l
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := updated(t)
			baseRecord(c, edit)

			c.run(synchronized).refused(t, unknownRewrite)
		})
	}
	t.Run("the missing update moved the start", func(t *testing.T) {
		c := unproven(t)
		old, first := c.platform.baseSHA, c.platform.headSHA
		more(c, author, "notes.txt")
		c.platform.marked(maintainer, noBehaviourMark, false)
		c.git("push", "-q", "origin", first+":refs/heads/main")
		c.platform.baseUpdated("push", old, first)
		c.platform.baseUpdated("push", first, c.onBase(first, "more"))
		baseRecord(c, func(l []map[string]any) any { return []any{l[0], l[2]} })

		o := c.run(synchronized)

		if o.passes || !strings.Contains(plain(o.summary), plain(unknownRewrite)) {
			t.Errorf("want the label refused because %q:\n%s", unknownRewrite, o.shown)
		}
	})
	// A rewrite in the second of the mark must not sort before it.
	t.Run("a rewrite with parts of a second", func(t *testing.T) {
		c := marked(t)
		at := c.platform.records[len(c.platform.records)-1].at
		c.platform.baseUpdated("force_push", c.platform.baseSHA, c.onBase(c.platform.baseSHA, "again"))
		baseRecord(c, func(l []map[string]any) any {
			l[0]["timestamp"] = at.Format("2006-01-02T15:04:05") + ".500Z"
			return l
		})

		c.run(synchronized).refused(t, unknownRewrite)
	})
}

// Someone with write access can give a label the name of a mark, after a
// Maintainer applied it for another reason.
func TestALabelRenamedAfterItWasApplied(t *testing.T) {
	const (
		since   = "the label was edited after it was applied, or at the same moment"
		unknown = "whether the label was renamed after it was applied cannot be established"
	)
	t.Run("and the record gives the new name", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(maintainer, "question", false)
		c.platform.renamed("question", noBehaviourMark, true)

		c.run(synchronized).refused(t, since)
	})
	t.Run("and the record keeps the old name", func(t *testing.T) {
		c := unproven(t)
		c.platform.marked(maintainer, "question", false)
		c.platform.renamed("question", noBehaviourMark, false)

		c.run(synchronized).refused(t, "the platform has no record of who applied it")
	})
	// The Maintainer's mark was real, for an earlier head. Then the two labels
	// change names, and the record still says that the Maintainer applied one
	// of this name.
	t.Run("two labels change names, and the record keeps the old ones", func(t *testing.T) {
		c := marked(t)
		c.platform.renamed(noBehaviourMark, "done", false)
		c.platform.marked(author, "question", false)
		c.platform.renamed("question", noBehaviourMark, false)

		c.run(synchronized).refused(t, since)
	})
	t.Run("in the same second", func(t *testing.T) {
		c := marked(t)
		c.platform.edited[noBehaviourMark] = c.platform.records[len(c.platform.records)-1].at

		c.run(relabeled).refused(t, since)
	})
	t.Run("before it was applied, which changes nothing", func(t *testing.T) {
		c := unproven(t)
		c.platform.renamed("question", noBehaviourMark, false)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).counted(t)
	})
	// node is the one label in the answer.
	node := func(edit func(node map[string]any)) func(c *change) {
		return func(c *change) {
			c.platform.tamper["graphql"] = func(answer any) any {
				labels := c.platform.labelsUpdated()
				request := labels["data"].(map[string]any)["repository"].(map[string]any)["pullRequest"].(map[string]any)
				edit(request["labels"].(map[string]any)["nodes"].([]any)[0].(map[string]any))
				return labels
			}
		}
	}
	says := func(answer any) func(c *change) {
		return func(c *change) { c.platform.tamper["graphql"] = func(any) any { return answer } }
	}
	for name, prepare := range map[string]func(c *change){
		"it cannot be read":           func(c *change) { c.platform.broken["graphql"] = http.StatusForbidden },
		"there is no address to ask":  func(c *change) { c.env = []string{"GITHUB_GRAPHQL_URL="} },
		"the answer is an error":      says(map[string]any{"data": nil, "errors": []any{map[string]any{"message": "no"}}}),
		"the answer is empty":         says(map[string]any{}),
		"the answer names other ones": node(func(n map[string]any) { n["name"] = "question" }),
		"the time is null":            node(func(n map[string]any) { n["updatedAt"] = nil }),
		"the time has another form":   node(func(n map[string]any) { n["updatedAt"] = "2026-01-01" }),
		"part of the answer is an error": func(c *change) {
			c.platform.tamper["graphql"] = func(answer any) any {
				answer.(map[string]any)["errors"] = []any{map[string]any{"message": "no"}}
				return answer
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := marked(t)
			prepare(c)

			c.run(relabeled).refused(t, unknown)
		})
	}
	t.Run("asking writes nothing", func(t *testing.T) {
		c := marked(t)

		c.run(relabeled).counted(t)
		asked := 0
		for _, r := range c.platform.requests {
			switch {
			case r.path == "/graphql" && r.method == http.MethodPost && asksForTheLabels(r.body):
				asked++
			case r.method != http.MethodGet:
				t.Errorf("the check wrote to the platform: %s %s %s", r.method, r.path, r.body)
			}
		}
		if asked != 1 {
			t.Errorf("the platform was asked about the labels %d times", asked)
		}
	})
}
