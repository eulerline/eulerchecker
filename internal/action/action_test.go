package action_test

// action.yml is what another repository uses: one step that runs the script
// beside it, with the inputs as environment variables.

import (
	"os"
	"path/filepath"
	"slices"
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

// No workflow says where the program comes from: the address is written once,
// in the environment of the step that runs the script, which a variable of the
// same name from the workflow does not replace, and there is no input for it.
func TestNoInputSaysWhereTheProgramComesFrom(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(sourceRoot(t), "action.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var inputs, env []string
	section, inEnv := "", false
	for _, line := range strings.Split(string(content), "\n") {
		text := strings.TrimSpace(line)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case indent == 0:
			section = text
		case section == "inputs:" && indent == 2:
			inputs = append(inputs, strings.TrimSuffix(text, ":"))
		case section == "runs:" && text == "env:":
			inEnv = true
			continue
		case inEnv && indent == 8:
			env = append(env, text)
			continue
		}
		inEnv = false
	}
	want := []string{"version", "no-behaviour-change-label", "tests-only-label", "token"}
	if !slices.Equal(inputs, want) {
		t.Errorf("the inputs are %q, want %q", inputs, want)
	}
	if line := releasesVariable + ": https://github.com"; !slices.Contains(env, line) {
		t.Errorf("the step's environment %q does not hold %q", env, line)
	}
	if n := strings.Count(string(content), releasesVariable); n != 1 {
		t.Errorf("action.yml names %s %d times, want once", releasesVariable, n)
	}
}
