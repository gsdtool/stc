package main_test

// Tests of the write: a failed write undoes what the run changed.

import (
	"strings"
	"testing"
)

// Failed write: the parent of the last file is an existing file, so the plan passes and the write
// fails; the run removes the file and directory it created and exits 2.
func TestStc_WriteFails_RemovesWhatRunCreated(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, failingTemplate, failingPath string }{
		{name: "file fails", failingTemplate: "z/b.txt.tmpl", failingPath: "z/b.txt"},
		{name: "directory fails", failingTemplate: "z/y/b.txt.tmpl", failingPath: "z/y"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, kindK("description: d\n", map[string]string{
				"a/new.txt.tmpl":         "new",
				testCase.failingTemplate: "new",
			}))
			fixture.write("z", "mine")
			before := fixture.snapshot()

			// Act
			result := fixture.run("new", "k")

			// Assert
			prefix, suffix := `stc: writing "`+testCase.failingPath+`" failed: `, "; the changes of this run are undone\n"
			if !strings.HasPrefix(result.stderr, prefix) || !strings.HasSuffix(result.stderr, suffix) || strings.Count(result.stderr, "\n") != 1 {
				test.Errorf("stderr = %q, want one line %q<OS error>%q", result.stderr, prefix, suffix)
			}
			if result.code != 2 || result.stdout != "" {
				test.Errorf("exit code %d, stdout %q; want 2 and nothing", result.code, result.stdout)
			}
			fixture.assertUnchanged(before)
		})
	}
}
