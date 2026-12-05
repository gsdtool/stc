package stc_test

// Tests of insert templates: <file>@<anchor>.tmpl puts its text into a file just above the line
// with the marker stc:<anchor>, or refuses and leaves every file as it was.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const routesGo = `package app

var routes = map[string]string{
	"home": "home",
	// stc:routes
}
`

// Success: the text goes above the marker with its indentation, the marker stays last, so a second
// run lands below the first; a Go file in go/format form is formatted again; created and updated
// files are printed together in path order.
func TestStc_Insert_InsertsAboveMarker(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{
		"app/routes.go@routes.tmpl": `"{{snake .name}}": "{{.name}}",` + "\n",
		"{{snake .name}}.txt.tmpl":  "{{.name}}",
	}))
	fixture.write("app/routes.go", routesGo)

	// Act
	first := fixture.run("new", "k", "name=OpenAppeal")
	second := fixture.run("new", "k", "name=close")

	// Assert
	if want := (outcome{stdout: "updated app/routes.go\ncreated open_appeal.txt\n"}); first != want {
		test.Errorf("first run = %+v, want %+v", first, want)
	}
	if want := (outcome{stdout: "updated app/routes.go\ncreated close.txt\n"}); second != want {
		test.Errorf("second run = %+v, want %+v", second, want)
	}
	want := `package app

var routes = map[string]string{
	"home":        "home",
	"open_appeal": "OpenAppeal",
	"close":       "close",
	// stc:routes
}
`
	if got := fixture.read("app/routes.go"); got != want {
		test.Errorf("routes.go = %q, want %q", got, want)
	}
}

// The text fits the file: blank lines stay blank, lines end as the marker line does, a marker
// is matched in any comment syntax but not inside a longer anchor, and the file keeps its
// permissions.
func TestStc_Insert_FitsIndentationAndLineEnds(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{
		"config.yaml@services.tmpl": "{{.name}}:\n\n  image: {{.name}}\n",
	}))
	fixture.write("config.yaml", "services:\r\n  # stc:services-old\r\n  # stc:services\r\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(fixture.root, "config.yaml"), 0o600); err != nil {
			test.Fatal(err)
		}
	}

	// Act
	result := fixture.run("new", "k", "name=db")

	// Assert
	if want := (outcome{stdout: "updated config.yaml\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	want := "services:\r\n  # stc:services-old\r\n  db:\r\n\r\n    image: db\r\n  # stc:services\r\n"
	if got := fixture.read("config.yaml"); got != want {
		test.Errorf("config.yaml = %q, want %q", got, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(fixture.root, "config.yaml"))
		if err != nil {
			test.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			test.Errorf("config.yaml mode = %v, want %v", info.Mode().Perm(), os.FileMode(0o600))
		}
	}
}

// A template that gives only blank text, as with {{if}}, changes nothing and prints nothing; a
// template whose path gives no file name gives no file.
func TestStc_Insert_BlankTextOrNoPathChangesNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("params:\n  name:\n    default: ''\n  api:\n    type: bool\n    default: 'false'\n", map[string]string{
		"list.txt@items.tmpl":                   "{{if .name}}- {{.name}}{{end}}\n",
		"{{if .api}}api.txt@items{{end}}.tmpl":  "a",
		"{{if .api}}api/handler.go{{end}}.tmpl": "package api\n",
		"new.txt.tmpl":                          "new",
	}))
	fixture.write("list.txt", "stc:items\n")

	// Act
	result := fixture.run("new", "k")

	// Assert
	if want := (outcome{stdout: "created new.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("list.txt"); got != "stc:items\n" {
		test.Errorf("list.txt = %q, want it unchanged", got)
	}
}

// A Go file in go/format form stays in it after the insert; a Go file that is not in that form
// gets only the inserted lines, so formatting written by hand is not changed.
func TestStc_Insert_GoFormKeptAsFound(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, original, want string }{
		{
			name:     "formatted file is formatted",
			original: "package p\n\nvar x = []int{\n\t// stc:items\n}\n",
			want:     "package p\n\nvar x = []int{\n\t1,\n\t// stc:items\n}\n",
		},
		{
			name:     "file written by hand stays as written",
			original: "package p\nvar  x = []int{\n  // stc:items\n}\n",
			want:     "package p\nvar  x = []int{\n  1 ,\n  // stc:items\n}\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK("description: d\n", map[string]string{"p.go@items.tmpl": "1 ,\n"}))
			fixture.write("p.go", testCase.original)

			// Act
			result := fixture.run("new", "k")

			// Assert
			if want := (outcome{stdout: "updated p.go\n"}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			if got := fixture.read("p.go"); got != testCase.want {
				test.Errorf("p.go = %q, want %q", got, testCase.want)
			}
		})
	}
}

// Only <file>@<anchor>.tmpl with an anchor of letters, digits, _ and -, a letter first, is an
// insert template; any other name with @ is a template that creates a file.
func TestStc_Insert_AtWithoutAnchor_CreatesFile(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("description: d\n", map[string]string{
		"user@host.txt.tmpl": "a",
		"@lead.tmpl":         "b",
		"a@1.tmpl":           "c",
	}))

	// Act
	result := fixture.run("new", "k")

	// Assert
	if want := (outcome{stdout: "created @lead\ncreated a@1\ncreated user@host.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// Each refusal of an insert, literally; with it no file is created and the target is unchanged.
func TestStc_InsertRefusal_ChangesNothing(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name     string
		template string
		text     string
		files    map[string]string // files of the project before the run
		want     string
	}{
		{
			name: "target does not exist", template: "list.txt@items.tmpl", text: "a",
			want: `stc: k: template "list.txt@items.tmpl" inserts into "list.txt", which does not exist and is not created before it: create the file first or fix the template path`,
		},
		{
			name: "target is a directory", template: "d@items.tmpl", text: "a", files: map[string]string{"d/keep.txt": "mine"},
			want: `stc: k: template "d@items.tmpl" inserts into "d", which is not a regular file`,
		},
		{
			name: "no marker", template: "list.txt@items.tmpl", text: "a", files: map[string]string{"list.txt": "stc:item\nstc:items2\n"},
			want: `stc: k: template "list.txt@items.tmpl" inserts at stc:items, but "list.txt" has no line with it: add a line with stc:items where the text goes`,
		},
		{
			name: "two markers", template: "list.txt@items.tmpl", text: "a", files: map[string]string{"list.txt": "# stc:items\n// stc:items\n"},
			want: `stc: k: template "list.txt@items.tmpl" inserts at stc:items, but "list.txt" has 2 lines with it: keep one`,
		},
		{
			name: "marker in text", template: "list.txt@items.tmpl", text: "a // stc:items", files: map[string]string{"list.txt": "stc:items\n"},
			want: `stc: k: template "list.txt@items.tmpl" gives text with its own marker stc:items: remove the marker from the template`,
		},
		{
			name: "text already inserted", template: "list.txt@items.tmpl", text: "- {{.name}}\n", files: map[string]string{"list.txt": "list:\n  - a\n  # stc:items\n"},
			want: `stc: k: "list.txt" already has the text template "list.txt@items.tmpl" inserts: stc does not insert it twice`,
		},
		{
			name: "invalid Go", template: "p.go@items.tmpl", text: ")", files: map[string]string{"p.go": "package p\n\n// stc:items\n"},
			want: `stc: k: template "p.go@items.tmpl" gives invalid Go in "p.go": 3:1: expected declaration, found ')'`,
		},
		{
			name: "target outside", template: "{{.up}}list.txt@items.tmpl", text: "a",
			want: `stc: k: template "{{.up}}list.txt@items.tmpl" gives path "../list.txt" outside the place the recipe is applied: a path must be relative, without .. and empty parts`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK("params:\n  name: {}\n  up: {}\n", map[string]string{
				testCase.template: testCase.text,
				"new.txt.tmpl":    "new",
			}))
			for filePath, content := range testCase.files {
				fixture.write(filePath, content)
			}
			before := fixture.snapshot()

			// Act
			result := fixture.run("new", "k", "name=a", "up=../")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// Failed write of an update: the second file cannot be replaced, so the run restores the first,
// removes the file it created and exits 2.
func TestStc_UpdateFails_UndoesRun(test *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		test.Skip("needs a directory the test cannot write into")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("description: d\n", map[string]string{
		"a/list.txt@items.tmpl": "a",
		"b/list.txt@items.tmpl": "b",
		"c/new.txt.tmpl":        "new",
	}))
	fixture.write("a/list.txt", "stc:items\n")
	fixture.write("b/list.txt", "stc:items\n")
	readOnly := filepath.Join(fixture.root, "b")
	if err := os.Chmod(readOnly, 0o555); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })
	before := fixture.snapshot()

	// Act
	result := fixture.run("new", "k")

	// Assert
	prefix, suffix := `stc: writing "b/list.txt" failed: `, "; the changes of this run are undone\n"
	if !strings.HasPrefix(result.stderr, prefix) || !strings.HasSuffix(result.stderr, suffix) || strings.Count(result.stderr, "\n") != 1 {
		test.Errorf("stderr = %q, want one line %q<OS error>%q", result.stderr, prefix, suffix)
	}
	if result.code != 2 || result.stdout != "" {
		test.Errorf("exit code %d, stdout %q; want 2 and nothing", result.code, result.stdout)
	}
	fixture.assertUnchanged(before)
}

// A marker on the last line of a CRLF file, without a line end, gets the text in CRLF too.
func TestStc_Insert_CRLFMarkerOnLastLine(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"list.txt@names.tmpl": "{{.name}}\n"}))
	fixture.write("list.txt", "names:\r\n# stc:names")

	// Act
	result := fixture.run("new", "k", "name=a")

	// Assert
	if want := (outcome{stdout: "updated list.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got, want := fixture.read("list.txt"), "names:\r\na\r\n# stc:names"; got != want {
		test.Errorf("list.txt = %q, want %q", got, want)
	}
}

// inserts.<anchor>: lines puts in each line the file does not have yet, whatever its
// indentation, and each line once; a run whose lines are all there changes nothing.
func TestStc_Insert_LinesMode_AddsMissingLines(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam+"inserts:\n  imports: lines\n", map[string]string{
		"main.go@imports.tmpl": "\"fmt\"\n\"{{.name}}\"\n\"{{.name}}\"\n",
		"main.go@calls.tmpl":   "{{.name}}.Run()\n",
	}))
	fixture.write("main.go", "package main\n\nimport (\n\t\"fmt\"\n\t// stc:imports\n)\n\nfunc main() {\n\tfmt.Println()\n\t// stc:calls\n}\n")

	// Act
	first := fixture.run("new", "k", "name=os")
	second := fixture.run("new", "k", "name=os")
	third := fixture.run("new", "k", "name=io")

	// Assert
	if want := (outcome{stdout: "updated main.go\n"}); first != want || third != want {
		test.Errorf("first, third run = %+v, %+v, want %+v", first, third, want)
	}
	if want := `stc: k: "main.go" already has the text template "main.go@calls.tmpl" inserts: stc does not insert it twice`; second.code != 1 || strings.TrimSpace(second.stderr) != want {
		test.Errorf("second run = %+v, want the refusal of calls only: %s", second, want)
	}
	// go/format sorts the imports.
	want := "package main\n\nimport (\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n\t// stc:imports\n)\n\nfunc main() {\n\tfmt.Println()\n\tos.Run()\n\tio.Run()\n\t// stc:calls\n}\n"
	if got := fixture.read("main.go"); got != want {
		test.Errorf("main.go = %q, want %q", got, want)
	}
}

// inserts names an anchor with a mode: one stc does not know, or an anchor no template of the
// recipe inserts at, is refused.
func TestStc_Insert_InsertsInvalid_Refuses(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("inserts:\n  imports: each\n  calls: lines\n", map[string]string{"main.go@imports.tmpl": "x\n"}))

	// Act
	result := fixture.run("new", "k")

	// Assert
	want := outcome{stderr: `stc: .stc/recipes/k/recipe.yaml:3: inserts.calls names no template of the recipe: add <file>@calls.tmpl or remove it
stc: .stc/recipes/k/recipe.yaml:2: inserts.imports is "each": write block, the text once, or lines, each line the file does not have
`, code: 1}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}
