package main_test

// Tests of ADR-0708, «План до записи, запись без частичного итога»: an existing file is a refusal
// before any write, and a failed write removes what the run created.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// ADR-0708, «План до записи, запись без частичного итога»: bop does not overwrite an existing file
// and, refusing, writes none of the other files either.
func TestBop_Run_FileExists_KeepsFileAndWritesNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/a/new.txt.tmpl": templateFile("new"),
		"k/old.txt.tmpl":   templateFile("new"),
	})
	if err := os.WriteFile(filepath.Join(fixture.root, "o", "old.txt"), []byte("mine"), 0o644); err != nil {
		test.Fatal(err)
	}

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

	// Assert
	want := outcome{
		stderr: `bop: file "old.txt" already exists: bop does not overwrite files; choose another value or remove the file yourself` + "\n",
		code:   1,
	}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("o/old.txt"); got != "mine" {
		test.Errorf("o/old.txt = %q, want %q", got, "mine")
	}
	if got := fixture.read("o/a/new.txt"); got != "" {
		test.Errorf("o/a/new.txt is written: %q", got)
	}
}

// ADR-0708, «Что видит пользователь», failed write: the parent of the last file is an existing
// file, so the plan passes and the write fails; the run removes the file and directory it created
// and exits 2.
func TestBop_Run_WriteFails_RemovesWhatRunCreated(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, failingTemplate, failingPath string }{
		{name: "file fails", failingTemplate: "k/z/b.txt.tmpl", failingPath: "z/b.txt"},
		{name: "directory fails", failingTemplate: "k/z/y/b.txt.tmpl", failingPath: "z/y"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, fstest.MapFS{
				"k/a/new.txt.tmpl":       templateFile("new"),
				testCase.failingTemplate: templateFile("new"),
			})
			if err := os.WriteFile(filepath.Join(fixture.root, "o", "z"), []byte("mine"), 0o644); err != nil {
				test.Fatal(err)
			}

			// Act
			result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

			// Assert
			prefix, suffix := `bop: writing "`+testCase.failingPath+`" failed: `, "; files written by this run are removed\n"
			if !strings.HasPrefix(result.stderr, prefix) || !strings.HasSuffix(result.stderr, suffix) || strings.Count(result.stderr, "\n") != 1 {
				test.Errorf("stderr = %q, want one line %q<OS error>%q", result.stderr, prefix, suffix)
			}
			if result.code != 2 || result.stdout != "" {
				test.Errorf("exit code %d, stdout %q; want 2 and nothing", result.code, result.stdout)
			}
			if _, err := os.Lstat(filepath.Join(fixture.root, "o", "a")); !os.IsNotExist(err) {
				test.Errorf("o/a is left after the failed write: %v", err)
			}
			if got := fixture.read("o/z"); got != "mine" {
				test.Errorf("o/z = %q, want %q", got, "mine")
			}
		})
	}
}
