package stc_test

// Tests of the expected output of examples: stc check -update writes it to .stc/expected, and stc
// check compares the plan of each example with it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// expectedFixture gives a project whose recipe k creates <name>.txt and inserts the name into
// list.txt, with two examples.
func expectedFixture(test *testing.T) fixture {
	test.Helper()
	manifest := nameParam + "examples:\n  - name: a\n  - name: b\n"
	files := recipeK(manifest, map[string]string{
		"{{.name}}.txt.tmpl":  "hello {{.name}}\n",
		"list.txt@names.tmpl": "- {{.name}}",
	})
	files["list.txt"] = templateFile("# stc:names\n")
	return newFixture(test, files)
}

// -update writes, per example, the files it creates and the text of each insert into an existing
// file as <path>@<anchor>; check then compares against it, and the files of the project stay as
// they were.
func TestStc_Expected_UpdateThenCompare(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := expectedFixture(test)

	// Act
	updated := fixture.run("check", "-update")
	checked := fixture.run("check")
	fixture.write("list.txt", "# items\n# stc:names\n- old\n")
	grown := fixture.run("check")

	// Assert
	want := outcome{stdout: "checked 1 recipe and 2 examples\nwrote the expected output of 2 examples to .stc/expected\n"}
	if updated != want {
		test.Errorf("check -update = %+v, want %+v", updated, want)
	}
	for path, content := range map[string]string{
		".stc/expected/k/1/a.txt":          "hello a\n",
		".stc/expected/k/1/list.txt@names": "- a\n",
		".stc/expected/k/2/b.txt":          "hello b\n",
		".stc/expected/k/2/list.txt@names": "- b\n",
	} {
		if got := fixture.read(path); got != content {
			test.Errorf("%s = %q, want %q", path, got, content)
		}
	}
	if fixture.read("list.txt") != "# items\n# stc:names\n- old\n" {
		test.Errorf("list.txt = %q, want it as written", fixture.read("list.txt"))
	}
	wantChecked := outcome{stdout: "checked 1 recipe and 2 examples, 2 of them against .stc/expected\n"}
	if checked != wantChecked {
		test.Errorf("check = %+v, want %+v", checked, wantChecked)
	}
	if grown != wantChecked {
		test.Errorf("check after list.txt grew = %+v, want %+v: an insert keeps only its text", grown, wantChecked)
	}
}

// A changed template is a refusal per file with the diff from the expected output; a file the
// example no longer gives, or a new one, is named; an expected directory of no example is stale.
func TestStc_Expected_DifferenceRefused(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := expectedFixture(test)
	fixture.run("check", "-update")
	fixture.write(".stc/recipes/k/{{.name}}.txt.tmpl", "hi {{.name}}\n")
	fixture.write(".stc/expected/k/1/gone.txt", "x\n")
	fixture.write(".stc/expected/k/3/a.txt", "x\n")
	fixture.write(".stc/expected/other/1/a.txt", "x\n")

	// Act
	result := fixture.run("check")

	// Assert
	advice := ": if the change is meant, run stc check -update\n"
	wantStderr := "stc: k example 1: gives \"a.txt\" other than .stc/expected/k/1/a.txt" + advice +
		"  --- .stc/expected/k/1/a.txt\n  +++ a.txt\n  @@ -1 +1 @@\n  -hello a\n  +hi a\n" +
		"stc: k example 1: does not give \"gone.txt\", which .stc/expected/k/1 has" + advice +
		"stc: k example 2: gives \"b.txt\" other than .stc/expected/k/2/b.txt" + advice +
		"  --- .stc/expected/k/2/b.txt\n  +++ b.txt\n  @@ -1 +1 @@\n  -hello b\n  +hi b\n" +
		"stc: .stc/expected/k/3 is the expected output of no example: run stc check -update\n" +
		"stc: .stc/expected/other is the expected output of no example: run stc check -update\n"
	if want := (outcome{stderr: wantStderr, code: 1}); result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
}

// -update with a refused example writes nothing.
func TestStc_Expected_UpdateRefusedWritesNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := expectedFixture(test)
	fixture.write("a.txt", "taken\n")
	before := fixture.snapshot()

	// Act
	result := fixture.run("check", "-update")

	// Assert
	if result.code != 1 || !strings.Contains(result.stderr, "stc: k example 1: ") {
		test.Errorf("check -update = %+v, want the refusal of example 1", result)
	}
	fixture.assertUnchanged(before)
}

// A file where the directory of an example should be is told once, as what it is.
func TestStc_Expected_FileForDirectoryRefused(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := expectedFixture(test)
	fixture.run("check", "-update")
	if err := os.RemoveAll(filepath.Join(fixture.root, ".stc/expected/k/1")); err != nil {
		test.Fatal(err)
	}
	fixture.write(".stc/expected/k/1", "x")

	// Act
	result := fixture.run("check")

	// Assert
	want := outcome{stderr: "stc: .stc/expected/k/1 cannot be read: it is a file, not a directory\n", code: 1}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
}
