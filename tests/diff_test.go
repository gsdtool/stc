package stc_test

// Tests of -dry-run -diff: the changes of a plan as a unified diff, written nowhere.

import (
	"encoding/json"
	"testing"
)

// -dry-run -diff prints the tree, then a unified diff of every file in path order: a created file
// from /dev/null, an updated one with three lines of context; -json gives the diffs by path.
// Nothing is written.
func TestStc_Diff_PrintsChanges(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK(nameParam, map[string]string{
		"{{.name}}.txt.tmpl":  "hello {{.name}}\n",
		"list.txt@names.tmpl": "{{.name}}",
	})
	files["list.txt"] = templateFile("1\n2\n3\n4\n5\n# stc:names\n6\n7\n8\n9\n")
	fixture := newFixture(test, files)
	before := fixture.snapshot()

	// Act
	text := fixture.run("new", "k", "name=x", "-dry-run", "-diff")
	asJSON := fixture.run("new", "k", "name=x", "-dry-run", "-diff", "-json")
	withoutDryRun := fixture.run("new", "k", "name=x", "-diff")

	// Assert
	fixture.assertUnchanged(before)
	wantText := "k\n  create x.txt\n  update list.txt\n\n" +
		"--- list.txt\n+++ list.txt\n@@ -3,6 +3,7 @@\n 3\n 4\n 5\n+x\n # stc:names\n 6\n 7\n\n" +
		"--- /dev/null\n+++ x.txt\n@@ -0,0 +1 @@\n+hello x\n"
	if want := (outcome{stdout: wantText}); text != want {
		test.Errorf("-dry-run -diff = %+v, want %+v", text, want)
	}
	var result struct {
		Diff map[string]string `json:"diff"`
	}
	if err := json.Unmarshal([]byte(asJSON.stdout), &result); err != nil || len(result.Diff) != 2 ||
		result.Diff["x.txt"] != "--- /dev/null\n+++ x.txt\n@@ -0,0 +1 @@\n+hello x\n" {
		test.Errorf("-json diff = %+v (%v), want the diff of both files by path", asJSON, err)
	}
	if want := (outcome{stderr: "stc: -diff goes with -dry-run: it prints the changes the plan would make\n", code: 1}); withoutDryRun != want {
		test.Errorf("-diff without -dry-run = %+v, want %+v", withoutDryRun, want)
	}
}
