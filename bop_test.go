package main_test

// Tests of what bop does as README.md describes it: bop is run as a built program, because its
// package is main; a run gets templates in t/ and writes to o/ of its own directory.

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

const usageLine = `usage: bop -templates <dir> [-out <dir>] KIND=<kind> [KEY=VALUE ...]

Creates the files of one kind from templates and inserts text into existing files at
bop:<anchor> marker lines. bop never overwrites a file, and a refused run changes nothing.

  -templates <dir>  templates directory, one subdirectory per kind
  -out <dir>        directory the output paths start from (default ".")
  -version          print the version and exit
`

// fixture is a built bop and the directory its runs start in: templates in t/, output in o/.
type fixture struct {
	test *testing.T
	bop  string
	root string
}

// outcome is what one run of bop printed and its exit code.
type outcome struct {
	stdout string
	stderr string
	code   int
}

// newFixture builds bop and puts templates, one directory per kind, in t/ next to an empty o/.
func newFixture(test *testing.T, templates fs.FS) fixture {
	test.Helper()
	bop := filepath.Join(test.TempDir(), "bop")
	if runtime.GOOS == "windows" {
		bop += ".exe"
	}
	build := exec.CommandContext(test.Context(), "go", "build", "-o", bop, ".")
	if output, err := build.CombinedOutput(); err != nil {
		test.Fatalf("build bop: %v\n%s", err, output)
	}

	root := test.TempDir()
	if err := os.CopyFS(filepath.Join(root, "t"), templates); err != nil {
		test.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "o"), 0o755); err != nil {
		test.Fatal(err)
	}
	return fixture{test: test, bop: bop, root: root}
}

// run runs bop with args in the fixture directory.
func (fixture fixture) run(args ...string) outcome {
	fixture.test.Helper()
	command := exec.CommandContext(fixture.test.Context(), fixture.bop, args...)
	command.Dir = fixture.root
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		fixture.test.Fatalf("run bop: %v", err)
	}
	return outcome{stdout: stdout.String(), stderr: stderr.String(), code: command.ProcessState.ExitCode()}
}

// read gives the content of the file at slash path under the fixture directory, "" when it is absent.
func (fixture fixture) read(slashPath string) string {
	fixture.test.Helper()
	content, err := os.ReadFile(filepath.Join(fixture.root, filepath.FromSlash(slashPath)))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		fixture.test.Fatal(err)
	}
	return string(content)
}

// assertNothingWritten fails the test when o/ is not empty.
func (fixture fixture) assertNothingWritten() {
	fixture.test.Helper()
	entries, err := os.ReadDir(filepath.Join(fixture.root, "o"))
	if err != nil {
		fixture.test.Fatal(err)
	}
	for _, entry := range entries {
		fixture.test.Errorf("o/%s is written", entry.Name())
	}
}

// templateFile is a MapFS file with text.
func templateFile(text string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(text)}
}

// Success: a line per file in output path order, an empty
// line, the executed NEXT.md.tmpl; -out is the current directory by default; an existing directory
// is kept; Go output is go/format output.
func TestBop_Run_Kind_CreatesFilesAndPrintsNext(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/internal/{{snake .module}}/{{snake .name}}.go.tmpl": templateFile("package {{snake .module}}\nvar  x=1\n"),
		"k/{{.module}}.txt.tmpl":                               templateFile("{{.name}}"),
		"k/NEXT.md.tmpl":                                       templateFile("Вписать {{Camel .name}}.\n"),
	})
	if err := os.Mkdir(filepath.Join(fixture.root, "internal"), 0o755); err != nil {
		test.Fatal(err)
	}

	// Act
	result := fixture.run("-templates", "t", "KIND=k", "MODULE=human_interaction", "NAME=open_appeal")

	// Assert
	want := outcome{stdout: "created human_interaction.txt\ncreated internal/human_interaction/open_appeal.go\n\nВписать OpenAppeal.\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("human_interaction.txt"); got != "open_appeal" {
		test.Errorf("human_interaction.txt = %q, want %q", got, "open_appeal")
	}
	if got, want := fixture.read("internal/human_interaction/open_appeal.go"), "package human_interaction\n\nvar x = 1\n"; got != want {
		test.Errorf("open_appeal.go = %q, want %q", got, want)
	}
	if got := fixture.read("NEXT.md"); got != "" {
		test.Errorf("NEXT.md is written: %q", got)
	}
}

// -h prints the usage to stdout and exits 0.
func TestBop_Run_Help_PrintsUsageAndExitsZero(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{"k/a.txt.tmpl": templateFile("a")})

	// Act
	result := fixture.run("-h")

	// Assert
	if want := (outcome{stdout: usageLine}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// -version prints the version to stdout and exits 0, whatever else is given.
func TestBop_Run_Version_PrintsVersionAndExitsZero(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{"k/a.txt.tmpl": templateFile("a")})

	// Act
	result := fixture.run("-version", "KIND=none")

	// Assert
	if !strings.HasPrefix(result.stdout, "bop ") || strings.Count(result.stdout, "\n") != 1 || result.stderr != "" || result.code != 0 {
		test.Errorf("run = %+v, want one line \"bop <version>\" and exit code 0", result)
	}
	fixture.assertNothingWritten()
}
