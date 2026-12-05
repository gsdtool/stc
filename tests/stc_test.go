package stc_test

// Package stc_test tests stc end to end, as README.md describes it: stc is built from the module
// root and run as a program, in a project directory of its own with the recipes of the test in
// .stc/.

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// stcBinary is stc built once for all tests, and helperBinary the data command of
// testdata/datahelper.
var stcBinary, helperBinary string

func TestMain(main *testing.M) {
	directory, err := os.MkdirTemp("", "stc-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	stcBinary, helperBinary = filepath.Join(directory, "stc"+suffix), filepath.Join(directory, "datahelper"+suffix)
	for _, build := range [][]string{{stcBinary, ".."}, {helperBinary, "./testdata/datahelper"}} {
		if output, err := exec.Command("go", "build", "-o", build[0], build[1]).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "build %s: %v\n%s", build[1], err, output)
			os.Exit(1)
		}
	}
	code := main.Run()
	_ = os.RemoveAll(directory)
	os.Exit(code)
}

// fixture is a project directory for runs of stc.
type fixture struct {
	test *testing.T
	root string
}

// outcome is what one run of stc printed and its exit code.
type outcome struct {
	stdout string
	stderr string
	code   int
}

// newFixture puts files, .stc/ among them, in a new project directory.
func newFixture(test *testing.T, files fs.FS) fixture {
	test.Helper()
	root := test.TempDir()
	if err := os.CopyFS(root, files); err != nil {
		test.Fatal(err)
	}
	return fixture{test: test, root: root}
}

// run runs stc with args in the project root.
func (fixture fixture) run(args ...string) outcome {
	fixture.test.Helper()
	return fixture.runIn(".", args...)
}

// runIn runs stc with args in the directory at slash path under the project root.
func (fixture fixture) runIn(directory string, args ...string) outcome {
	fixture.test.Helper()
	return fixture.runWith(directory, "", args...)
}

// runWith runs stc with args and stdin in the directory at slash path under the project root.
func (fixture fixture) runWith(directory, stdin string, args ...string) outcome {
	fixture.test.Helper()
	command := exec.CommandContext(fixture.test.Context(), stcBinary, args...)
	command.Dir = filepath.Join(fixture.root, filepath.FromSlash(directory))
	command.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		fixture.test.Fatalf("run stc: %v", err)
	}
	return outcome{stdout: stdout.String(), stderr: stderr.String(), code: command.ProcessState.ExitCode()}
}

// read gives the content of the file at slash path under the project root, "" when it is absent.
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

// resolvedRoot gives the project root as stc sees it, with symbolic links resolved.
func (fixture fixture) resolvedRoot() string {
	fixture.test.Helper()
	root, err := filepath.EvalSymlinks(fixture.root)
	if err != nil {
		fixture.test.Fatal(err)
	}
	return root
}

// write puts content into the file at slash path under the project root, creating its directories.
func (fixture fixture) write(slashPath, content string) {
	fixture.test.Helper()
	fullPath := filepath.Join(fixture.root, filepath.FromSlash(slashPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		fixture.test.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		fixture.test.Fatal(err)
	}
}

// snapshot gives every file and directory of the project outside .stc/, with the files' content.
func (fixture fixture) snapshot() map[string]string {
	fixture.test.Helper()
	entries := map[string]string{}
	err := filepath.WalkDir(fixture.root, func(fullPath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(fixture.root, fullPath)
		if err != nil || relative == "." {
			return err
		}
		relative = filepath.ToSlash(relative)
		switch {
		case relative == ".stc":
			return fs.SkipDir
		case entry.IsDir():
			entries[relative+"/"] = ""
		default:
			content, err := os.ReadFile(fullPath)
			if err != nil {
				return err
			}
			entries[relative] = string(content)
		}
		return nil
	})
	if err != nil {
		fixture.test.Fatal(err)
	}
	return entries
}

// assertUnchanged fails the test when the project outside .stc/ is not as before.
func (fixture fixture) assertUnchanged(before map[string]string) {
	fixture.test.Helper()
	after := fixture.snapshot()
	for _, entry := range slices.Sorted(maps.Keys(after)) {
		if content, existed := before[entry]; !existed {
			fixture.test.Errorf("%s is written", entry)
		} else if content != after[entry] {
			fixture.test.Errorf("%s is changed: %q, was %q", entry, after[entry], content)
		}
	}
	for _, entry := range slices.Sorted(maps.Keys(before)) {
		if _, exists := after[entry]; !exists {
			fixture.test.Errorf("%s is removed", entry)
		}
	}
}

// templateFile is a MapFS file with text.
func templateFile(text string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(text)}
}

// recipeK gives a project with the one recipe k: its recipe.yaml and its templates by path.
func recipeK(manifest string, templates map[string]string) fstest.MapFS {
	return withRecipe(fstest.MapFS{}, "k", manifest, templates)
}

// withRecipe adds the recipe name with its recipe.yaml and templates to files and gives files.
func withRecipe(files fstest.MapFS, name, manifest string, templates map[string]string) fstest.MapFS {
	files[".stc/recipes/"+name+"/recipe.yaml"] = templateFile(manifest)
	for templatePath, text := range templates {
		files[".stc/recipes/"+name+"/"+templatePath] = templateFile(text)
	}
	return files
}

// nameParam is recipe.yaml with one required parameter, name.
const nameParam = "params:\n  name: {}\n"

// Success: a line per file in path order, then each next text under its recipe; a parameter is
// {{.<name>}} and a project value {{.project.<key>}}; a directory that exists is kept; Go output is
// in go/format form.
func TestStc_New_Recipe_CreatesFilesAndPrintsNext(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK("params:\n  module: {}\n  name: {}\nnext: |\n  Register {{Camel .name}}.\n", map[string]string{
		"internal/{{snake .module}}/{{snake .name}}.go.tmpl": "package {{snake .module}}\nvar  x={{printf \"%q\" .project.org}}\n",
		"{{.module}}.txt.tmpl":                               "{{.name}}",
	})
	files[".stc/config.yaml"] = templateFile("values:\n  org: acme\n")
	fixture := newFixture(test, files)
	fixture.write("internal/keep.txt", "mine")

	// Act
	result := fixture.run("new", "k", "module=human_interaction", "name=OpenAppeal")

	// Assert
	want := outcome{stdout: "created human_interaction.txt\ncreated internal/human_interaction/open_appeal.go\n\nk:\n  Register OpenAppeal.\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("human_interaction.txt"); got != "OpenAppeal" {
		test.Errorf("human_interaction.txt = %q, want %q", got, "OpenAppeal")
	}
	if got, want := fixture.read("internal/human_interaction/open_appeal.go"), "package human_interaction\n\nvar x = \"acme\"\n"; got != want {
		test.Errorf("open_appeal.go = %q, want %q", got, want)
	}
}

// stc finds the project from any directory under it, and paths are from the project root wherever
// stc runs; -at, from the current directory, applies the recipe elsewhere in the project.
func TestStc_New_FromSubdirectory_WritesFromProjectRoot(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"{{.name}}.txt.tmpl": "a"}))
	fixture.write("deep/er/keep.txt", "mine")

	// Act
	fromRoot := fixture.runIn("deep/er", "new", "k", "name=a")
	atHere := fixture.runIn("deep/er", "new", "k", "-at", ".", "name=b")
	atRelative := fixture.runIn("deep", "new", "k", "name=c", "-at", "er/new")

	// Assert
	for _, check := range []struct {
		result outcome
		want   string
	}{{fromRoot, "created a.txt\n"}, {atHere, "created deep/er/b.txt\n"}, {atRelative, "created deep/er/new/c.txt\n"}} {
		if want := (outcome{stdout: check.want}); check.result != want {
			test.Errorf("run = %+v, want %+v", check.result, want)
		}
	}
}

// help prints the usage to stdout and exits 0, as -h does.
func TestStc_Help_PrintsUsageAndExitsZero(test *testing.T) {
	test.Parallel()
	fixture := newFixture(test, fstest.MapFS{})
	for _, args := range [][]string{{"help"}, {"-h"}, {"new", "-h"}} {
		result := fixture.run(args...)
		if !strings.HasPrefix(result.stdout, "usage: stc <command> [arguments]\n") || result.stderr != "" || result.code != 0 {
			test.Errorf("stc %v = %+v, want the usage on stdout and exit code 0", args, result)
		}
	}
}

// version prints the version to stdout and exits 0, outside any project too.
func TestStc_Version_PrintsVersionAndExitsZero(test *testing.T) {
	test.Parallel()
	fixture := newFixture(test, fstest.MapFS{})
	for _, args := range [][]string{{"version"}, {"-version"}} {
		result := fixture.run(args...)
		if !strings.HasPrefix(result.stdout, "stc ") || strings.Count(result.stdout, "\n") != 1 || result.stderr != "" || result.code != 0 {
			test.Errorf("stc %v = %+v, want one line \"stc <version>\" and exit code 0", args, result)
		}
	}
}

// A partial named as a field of recipe.yaml does not stand in for the field when the recipe has none.
func TestStc_New_PartialNamedNext_NotPrinted(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK("description: d\n", map[string]string{"a.txt.tmpl": "a"})
	files[".stc/partials/next.tmpl"] = templateFile("NOT A NEXT")
	fixture := newFixture(test, files)

	// Act
	result := fixture.run("new", "k")

	// Assert
	if want := (outcome{stdout: "created a.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}
