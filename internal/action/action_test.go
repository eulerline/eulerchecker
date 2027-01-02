package action_test

// action.yml is what another repository uses: one step that runs the script
// beside it, with the inputs as environment variables.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheActionPassesItsInputsToTheScript(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(sourceRoot(t), "action.yml"))
	if err != nil {
		t.Fatal(err)
	}
	action := string(content)
	for _, line := range []string{
		`run: exec sh "$GITHUB_ACTION_PATH/action/check.sh"`,
		"EULERCHECKER_VERSION: ${{ inputs.version }}",
		"EULERCHECKER_NO_BEHAVIOUR_CHANGE_LABEL: ${{ inputs.no-behaviour-change-label }}",
		"EULERCHECKER_TESTS_ONLY_LABEL: ${{ inputs.tests-only-label }}",
		"GITHUB_TOKEN: ${{ inputs.token }}",
		// Written out, so that no input and nothing of the platform the job
		// runs on says where the program comes from.
		releasesVariable + ": https://github.com",
		"default: " + noBehaviourMark,
		"default: " + testsOnlyMark,
		"default: ${{ github.token }}",
	} {
		if !strings.Contains(action, line+"\n") {
			t.Errorf("action.yml does not hold %q", line)
		}
	}
	// An expression in a script would be run as part of it.
	for _, line := range strings.Split(action, "\n") {
		if strings.Contains(line, "run:") && strings.Contains(line, "${{") {
			t.Errorf("an expression inside a script: %q", line)
		}
	}
}
