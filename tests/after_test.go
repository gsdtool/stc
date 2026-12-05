package stc_test

// Tests of phase 3: after commands run once each, in plan order, after a successful write.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

// afterProject is a project whose recipe a includes b for each of its names, all applied at the
// project root; a runs the data helper after the write, and each b what bAfter says.
func afterProject(bAfter string) fstest.MapFS {
	files := withRecipe(fstest.MapFS{}, "a", fmt.Sprintf(`params:
  names:
    type: list
include:
  - recipe: b
    each: names
    with:
      name: "{{.item}}"
after:
  - run: %s
next: Done.
`, helperRun("print", "a-ran ")), map[string]string{"a.txt.tmpl": "a"})
	return withRecipe(files, "b", nameParam+"after:\n"+bAfter, map[string]string{"{{.name}}.txt.tmpl": "b"})
}

// The commands run after the files are written, in plan order, each once — b's print, the same for
// both items, runs once — in the directory of the recipe or dir; their output goes to stderr, so
// stdout stays the report.
func TestStc_After_RunsOnceEachInPlanOrder(test *testing.T) {
	test.Parallel()
	// Arrange
	bAfter := "  - run: " + helperRun("print", "b-ran ") + "\n" +
		"  - run: " + helperRun("env", "{{.name}}") + "\n    dir: sub\n"
	fixture := newFixture(test, afterProject(bAfter))
	fixture.write("sub/keep.txt", "mine")

	// Act
	result := fixture.run("new", "a", "names=x,y")

	// Assert
	helper := helperBinary
	wantStdout := "created a.txt\ncreated x.txt\ncreated y.txt\n\n" +
		"run " + helper + " print 'a-ran '\n" +
		"run " + helper + " print 'b-ran '\n" +
		"run " + helper + " env x in sub\n" +
		"run " + helper + " env y in sub\n" +
		"\na:\n  Done.\n"
	if result.stdout != wantStdout || result.code != 0 {
		test.Errorf("run = %+v, want stdout %q and exit code 0", result, wantStdout)
	}
	root := fixture.resolvedRoot()
	for _, part := range []string{"a-ran b-ran {", `"args":["x"]`, `"cwd":"` + root + `/sub"`, `"args":["y"]`} {
		if !strings.Contains(result.stderr, part) {
			test.Errorf("stderr = %q, want %q in it", result.stderr, part)
		}
	}
}

// -no-run writes the files and lists the commands it skips.
func TestStc_After_NoRunSkips(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, afterProject("  - run: [zz]\n"))

	// Act
	result := fixture.run("new", "a", "-no-run", "names=x")

	// Assert
	want := outcome{stdout: "created a.txt\ncreated x.txt\n\nskip " + helperBinary + " print 'a-ran '\nskip zz\n\na:\n  Done.\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// A command that fails keeps the files, names the commands not run and exits 3.
func TestStc_After_FailureKeepsFilesExitsThree(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, afterProject("  - run: "+helperRun("fail")+"\n  - run: [zz, '{{.name}}']\n"))

	// Act
	result := fixture.run("new", "a", "names=x")

	// Assert
	failure := "stc: " + helperBinary + " fail failed: exit status 3; not run: zz x; the files of this run are kept\n"
	if !strings.HasSuffix(result.stderr, failure) || result.code != 3 {
		test.Errorf("run = %+v, want stderr ending %q and exit code 3", result, failure)
	}
	if fixture.read("x.txt") != "b" || !strings.Contains(result.stdout, "created x.txt") {
		test.Errorf("x.txt = %q, stdout %q; want the file kept and reported", fixture.read("x.txt"), result.stdout)
	}
}

// -dry-run shows the commands under their recipe, and runs none.
func TestStc_After_DryRunShowsCommands(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, afterProject("  - run: [zz, '{{.name}}']\n"))
	before := fixture.snapshot()

	// Act
	result := fixture.run("new", "a", "-dry-run", "names=x")

	// Assert
	want := outcome{stdout: "a\n  create a.txt\n  run " + helperBinary + " print 'a-ran '\n  b (1 of 1)\n    create x.txt\n    run zz x\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	fixture.assertUnchanged(before)
}

// Each refusal of after, literally.
func TestStc_After_Refusal(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, after, want string }{
		{name: "no run", after: "  - dir: x\n", want: `stc: .stc/recipes/k/recipe.yaml:4: after 1 has no run: add run: [<command>, <argument>...]`},
		{name: "timeout", after: "  - run: [a]\n    timeout: soon\n", want: `stc: .stc/recipes/k/recipe.yaml:5: after 1: timeout "soon" is not a positive duration such as 5m`},
		{name: "dir outside", after: "  - run: [a]\n    dir: ../x\n", want: `stc: k: after 1: dir gives a path outside the place the recipe is applied: a path must be relative, without .. and empty parts`},
		{name: "run uses a key without value", after: "  - run: ['{{.zzz}}']\n", want: `stc: k: after 1 run uses "zzz", which is neither a parameter of the recipe nor a value of config.yaml`},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK(nameParam+"after:\n"+testCase.after, map[string]string{"a.txt.tmpl": "a"}))
			before := fixture.snapshot()

			// Act
			result := fixture.run("new", "k", "name=a")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// -json of a failed after command names it and the commands not run, beside the files kept.
func TestStc_After_FailureJSONNamesCommand(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, afterProject("  - run: "+helperRun("fail")+"\n  - run: [zz, '{{.name}}']\n"))

	// Act
	result := fixture.run("new", "a", "names=x", "-json")

	// Assert
	var got struct {
		Created []string `json:"created"`
		Ran     []string `json:"ran"`
		Failed  string   `json:"failed"`
		NotRun  []string `json:"not_run"`
		Error   string   `json:"error"`
	}
	if err := json.Unmarshal([]byte(result.stdout), &got); err != nil || result.code != 3 {
		test.Fatalf("run = %+v (%v), want JSON and exit code 3", result, err)
	}
	if got.Failed != helperBinary+" fail" || len(got.NotRun) != 1 || got.NotRun[0] != "zz x" || len(got.Ran) != 1 || got.Error == "" || len(got.Created) == 0 {
		test.Errorf("JSON = %+v, want the failed command, the one not run and the files", got)
	}
}
