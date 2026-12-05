package stc_test

// Tests of the check commands of config.yaml: stc check runs them with each example applied in a
// copy of the project, after the after commands of the example.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// trialFixture gives a project whose recipe k writes out.txt, bad for the name b, and runs an
// after command that writes made; config.yaml checks that both say ok.
func trialFixture(test *testing.T, examples string) fixture {
	test.Helper()
	manifest := nameParam + "after:\n  - run: " + helperRun("touch", "made") + "\nexamples:\n" + examples
	files := recipeK(manifest, map[string]string{"out.txt.tmpl": `{{if eq .name "b"}}bad{{else}}ok {{.name}}{{end}}`})
	files[".stc/config.yaml"] = templateFile("check:\n  - run: " + helperRun("has", "ok", "out.txt", "made") + "\n")
	return newFixture(test, files)
}

// Each example is written into its own copy with its after commands run; the checks pass there,
// and the project and its parent are left as they were.
func TestStc_Check_CommandsPass_ReportsThem(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := trialFixture(test, "  - name: a\n  - name: c\n")
	before := fixture.snapshot()

	// Act
	result := fixture.run("check")

	// Assert
	want := outcome{stdout: "checked 1 recipe and 2 examples\nran " + helperBinary + " has ok out.txt made with each example applied in a copy of the project\n"}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
	fixture.assertUnchanged(before)
	entries, err := os.ReadDir(filepath.Dir(fixture.root))
	if err != nil {
		test.Fatal(err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".stc-check-") {
			test.Errorf("copy %s is left beside the project", entry.Name())
		}
	}
}

// A check that fails prints its output and is a refusal of its example; the other examples are
// still tried. -no-run and -update run no commands.
func TestStc_Check_CommandFails_RefusesExample(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := trialFixture(test, "  - name: a\n  - name: b\n")

	// Act
	result := fixture.run("check")
	noRun := fixture.run("check", "-no-run")

	// Assert
	want := outcome{
		stderr: "out.txt has no ok\nstc: k example 2: with the example applied in a copy of the project, " + helperBinary + " has ok out.txt made failed: exit status 1\n",
		code:   1,
	}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
	if want := (outcome{stdout: "checked 1 recipe and 2 examples\n"}); noRun != want {
		test.Errorf("check -no-run = %+v, want %+v", noRun, want)
	}
}

// A check without run, or with a timeout that is not a duration, is a refusal of config.yaml.
func TestStc_Check_CommandInvalid_Refuses(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"})
	files[".stc/config.yaml"] = templateFile("check:\n  - run: []\n  - run: [go]\n    timeout: soon\n")
	fixture := newFixture(test, files)

	// Act
	result := fixture.run("check")

	// Assert
	want := outcome{stderr: `stc: .stc/config.yaml: check 1 has no run: give the command and its arguments, such as run: [go, build, ./...]
stc: .stc/config.yaml: check 2 has timeout "soon", which is not a duration such as 5m
`, code: 1}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
}
