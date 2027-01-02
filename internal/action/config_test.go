package action_test

// The configuration that judges a change is the one the base branch has now.
// Whoever makes the change chooses the commit it starts from, and must not
// choose an older configuration with it.

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const notCurrent = "is not the one main has now"

// exemptAll is a configuration under which every change is exempt.
const exemptAll = `{"exempt_patterns": ["**"]}` + "\n"

// baseMovesOn puts a commit on the base that gives the configuration this
// content, or takes the file away if it is empty. The change stays where it is.
func (c *change) baseMovesOn(config string) {
	c.t.Helper()
	old := c.platform.baseSHA
	c.git("switch", "-q", "--detach", old)
	if config == "" {
		c.git("rm", "-q", configFile)
	} else {
		c.write(configFile, config)
	}
	sha := c.commit("the base moves on", start)
	c.git("push", "-q", "origin", sha+":refs/heads/main")
	c.git("switch", "-q", "feature")
	c.platform.baseUpdated("push", old, sha)
}

// startsFrom moves the change onto another commit, as its Author can.
func (c *change) startsFrom(commit string) {
	c.t.Helper()
	c.git("rebase", "-q", "--onto", commit, c.git("merge-base", "feature", commit), "feature")
	before, head := c.platform.headSHA, c.git("rev-parse", "HEAD")
	c.platform.commits[len(c.platform.commits)-1].sha = head
	c.platform.pushed(author, before, head)
}

func TestTheConfigurationIsTheCurrentOne(t *testing.T) {
	// loosened is a base whose configuration let everything pass for one
	// commit, which is returned, and is as it was again.
	loosened := func(t *testing.T, loose string) (*change, string) {
		t.Helper()
		c := unproven(t)
		strict := c.git("show", "main:"+configFile) + "\n"
		c.baseMovesOn(loose)
		between := c.platform.baseSHA
		c.baseMovesOn(strict)
		return c, between
	}
	for name, loose := range map[string]string{
		"everything was exempt":          exemptAll,
		"the command was another":        testCommand(t, "! grep -q '\"hi\"' greet.sh"),
		"there was no configuration yet": "",
	} {
		t.Run(name, func(t *testing.T) {
			c, between := loosened(t, loose)
			c.startsFrom(between)

			c.run(synchronized).noVerdict(t, notCurrent)
		})
	}
	t.Run("the older one came in through a merge", func(t *testing.T) {
		c := unproven(t)
		base := c.platform.baseSHA
		c.git("switch", "-q", "--detach", base)
		c.write(configFile, exemptAll)
		loose := c.commit("loosen", start)
		back := c.git("commit-tree", base+"^{tree}", "-p", loose, "-m", "tighten")
		merge := c.git("commit-tree", base+"^{tree}", "-p", base, "-p", back, "-m", "merge")
		c.git("switch", "-q", "feature")
		c.platform.baseUpdated("pr_merge", base, merge)
		c.startsFrom(loose)

		c.run(synchronized).noVerdict(t, notCurrent)
	})
	t.Run("the base changed it since", func(t *testing.T) {
		c := proven(t)
		c.baseMovesOn(exemptAll)

		c.run(synchronized).noVerdict(t, notCurrent)
	})
	t.Run("the base took it away since", func(t *testing.T) {
		c := proven(t)
		c.baseMovesOn("")

		c.run(synchronized).noVerdict(t, notCurrent)
	})
	t.Run("a mark does not make up for it", func(t *testing.T) {
		c, between := loosened(t, exemptAll)
		c.startsFrom(between)
		c.platform.marked(maintainer, noBehaviourMark, false)

		c.run(relabeled).noVerdict(t, notCurrent)
	})
	t.Run("the base is merged into the change", func(t *testing.T) {
		c, _ := loosened(t, exemptAll)
		c.git("switch", "-q", "feature")
		c.git("merge", "-q", "-m", "merge the base", c.platform.baseSHA)
		c.platform.pushed(author, c.platform.headSHA, c.git("rev-parse", "HEAD"))

		c.run(synchronized).asIfThereWereNoMark(t)
	})
	t.Run("it is the same again, which is enough", func(t *testing.T) {
		c := proven(t)
		strict := c.git("show", "main:"+configFile) + "\n"
		c.baseMovesOn(exemptAll)
		c.baseMovesOn(strict)

		o := c.run(synchronized)

		if !o.passes {
			t.Errorf("the check fails:\n%s", o.shown)
		}
	})
	t.Run("there is none, then or now", func(t *testing.T) {
		c := proven(t)
		c.baseMovesOn("")
		c.startsFrom(c.platform.baseSHA)

		o := c.run(synchronized)

		o.names(t, "greet_test.sh", "cannot_falsify", "no_command_for_test")
	})
	// The platform could say where the change starts, but not what the
	// configuration is.
	t.Run("the checkout does not hold the tip of the base", func(t *testing.T) {
		c := proven(t)
		base, tip := c.platform.baseSHA, strings.Repeat("d", 40)
		c.platform.mergeBases = map[string]string{tip: base}
		c.platform.baseUpdated("push", base, tip)

		c.run(synchronized).noVerdict(t, "the checkout does not hold "+tip)
	})
}

// What a process was started with can be read from outside it. The program
// looks at every process above it, up to the one that started the check.
func TestNoProcessAboveTheProgramWasStartedWithTheToken(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	c := proven(t)
	seen := filepath.Join(t.TempDir(), "seen")
	c.platform.releases["v"+version] = standIn(`pid=$$
while [ "$pid" -gt 1 ] && [ -r "/proc/$pid/environ" ]; do
	tr '\0' '\n' <"/proc/$pid/environ" | sed "s/^/$pid /" >>'` + seen + `'
	pid=$(sed -n 's/^PPid:[[:space:]]*//p' "/proc/$pid/status")
done
exit 1`)
	c.env = []string{"GITHUB_TOKEN=a-token-to-look-for", "GH_TOKEN=a-token-to-look-for", "token=exported"}

	c.run(synchronized)

	found, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(found), " GITHUB_EVENT_PATH=") {
		t.Fatal("the program did not see how the check was started")
	}
	if strings.Contains(string(found), "a-token-to-look-for") {
		t.Error("a process above the program was started with the token")
	}
	used := false
	for _, r := range c.platform.requests {
		used = used || r.method == http.MethodGet && r.authorization == "Bearer a-token-to-look-for"
	}
	if !used {
		t.Error("the token was not used")
	}
}
