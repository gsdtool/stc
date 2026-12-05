package stc_test

// Tests of the write: a failed write undoes what the run changed.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// Failed write: the last file goes into a directory without write permission, so the plan passes
// and the write fails; the run removes the file and directory it created and exits 2.
func TestStc_WriteFails_RemovesWhatRunCreated(test *testing.T) {
	test.Parallel()
	if os.Geteuid() == 0 {
		test.Skip("root writes into a directory without write permission")
	}
	cases := []struct{ name, failingTemplate, failingPath string }{
		{name: "file fails", failingTemplate: "z/b.txt.tmpl", failingPath: "z/b.txt"},
		{name: "directory fails", failingTemplate: "z/y/b.txt.tmpl", failingPath: "z/y"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK("description: d\n", map[string]string{
				"a/new.txt.tmpl":         "new",
				testCase.failingTemplate: "new",
			}))
			readOnly := filepath.Join(fixture.root, "z")
			if err := os.Mkdir(readOnly, 0o555); err != nil {
				test.Fatal(err)
			}
			test.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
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

// A path that cannot be created is a refusal of the plan, not a failed write: a parent that is a
// file on disk, a parent that the run creates as a file, and a file the run needs as a directory.
func TestStc_New_PathConflicts_Refused(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name      string
		templates map[string]string
		want      string
	}{
		{
			name: "parent is a file", templates: map[string]string{"README.md/x.tmpl": "x"},
			want: `stc: k: template "README.md/x.tmpl" gives "README.md/x", which stc cannot create there: not a directory`,
		},
		{
			name: "parent is a planned file", templates: map[string]string{"a.tmpl": "a", "a/b.tmpl": "b"},
			want: `stc: k: template "a/b.tmpl" gives "a/b" inside "a", which k template "a.tmpl" gives as a file: fix the template paths`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK("description: d\n", testCase.templates))
			fixture.write("README.md", "mine")
			before := fixture.snapshot()

			// Act
			planned := fixture.run("new", "k", "-dry-run")
			result := fixture.run("new", "k")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want || planned != want {
				test.Errorf("run = %+v, dry run = %+v, want %+v", result, planned, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// A symbolic link to a directory outside the project does not take a created file or an insert
// out of it: both are refused.
func TestStc_New_LinkOutOfProject_Refused(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("description: d\n", map[string]string{"link/evil.txt.tmpl": "x"}))
	other := newFixture(test, fstest.MapFS{"target.go": templateFile("package x\n// stc:a\n")})
	if err := os.Symlink(other.root, filepath.Join(fixture.root, "link")); err != nil {
		test.Fatal(err)
	}
	inserting := newFixture(test, recipeK("description: d\n", map[string]string{"link/target.go@a.tmpl": "var y int"}))
	if err := os.Symlink(other.root, filepath.Join(inserting.root, "link")); err != nil {
		test.Fatal(err)
	}

	// Act
	created := fixture.run("new", "k")
	inserted := inserting.run("new", "k")

	// Assert
	if created.code != 1 || !strings.HasPrefix(created.stderr, `stc: k: template "link/evil.txt.tmpl" gives "link/evil.txt", which stc cannot create there: `) {
		test.Errorf("create through a link = %+v, want a refusal", created)
	}
	if inserted.code != 1 || !strings.HasPrefix(inserted.stderr, `stc: k: template "link/target.go@a.tmpl" cannot read "link/target.go": `) {
		test.Errorf("insert through a link = %+v, want a refusal", inserted)
	}
	if got := other.read("evil.txt"); got != "" {
		test.Errorf("evil.txt outside the project = %q, want none", got)
	}
	if got := other.read("target.go"); got != "package x\n// stc:a\n" {
		test.Errorf("target.go outside the project = %q, want it unchanged", got)
	}
}
