package main_test

// Tests of insert templates: <file>@<anchor>.tmpl puts its text into an existing file just above
// the line with the marker bop:<anchor>, or refuses and leaves every file as it was.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// write puts content into the file at slash path under the fixture directory, creating its
// directories.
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

const routesGo = `package app

var routes = map[string]string{
	"home": "home",
	// bop:routes
}
`

// Success: the text goes above the marker with its indentation, the marker stays last, so a second
// run lands below the first; a Go file in go/format form is formatted again; created and updated
// files are printed together in path order.
func TestBop_Run_Insert_InsertsAboveMarker(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/app/routes.go@routes.tmpl": templateFile(`"{{snake .name}}": "{{.name}}",` + "\n"),
		"k/{{snake .name}}.txt.tmpl":  templateFile("{{.name}}"),
		"k/NEXT.md.tmpl":              templateFile("Done.\n"),
	})
	fixture.write("o/app/routes.go", routesGo)

	// Act
	first := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME=OpenAppeal")
	second := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME=close")

	// Assert
	if want := (outcome{stdout: "updated app/routes.go\ncreated open_appeal.txt\n\nDone.\n"}); first != want {
		test.Errorf("first run = %+v, want %+v", first, want)
	}
	if want := (outcome{stdout: "updated app/routes.go\ncreated close.txt\n\nDone.\n"}); second != want {
		test.Errorf("second run = %+v, want %+v", second, want)
	}
	want := `package app

var routes = map[string]string{
	"home":        "home",
	"open_appeal": "OpenAppeal",
	"close":       "close",
	// bop:routes
}
`
	if got := fixture.read("o/app/routes.go"); got != want {
		test.Errorf("routes.go = %q, want %q", got, want)
	}
}

// The text fits the file: blank lines stay blank, lines end as the marker line does, a marker
// is matched in any comment syntax but not inside a longer anchor, and the file keeps its
// permissions.
func TestBop_Run_Insert_FitsIndentationAndLineEnds(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/config.yaml@services.tmpl": templateFile("{{.name}}:\n\n  image: {{.name}}\n"),
	})
	fixture.write("o/config.yaml", "services:\r\n  # bop:services-old\r\n  # bop:services\r\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(fixture.root, "o", "config.yaml"), 0o600); err != nil {
			test.Fatal(err)
		}
	}

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME=db")

	// Assert
	if want := (outcome{stdout: "updated config.yaml\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	want := "services:\r\n  # bop:services-old\r\n  db:\r\n\r\n    image: db\r\n  # bop:services\r\n"
	if got := fixture.read("o/config.yaml"); got != want {
		test.Errorf("config.yaml = %q, want %q", got, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(fixture.root, "o", "config.yaml"))
		if err != nil {
			test.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			test.Errorf("config.yaml mode = %v, want %v", info.Mode().Perm(), os.FileMode(0o600))
		}
	}
}

// A template that gives only blank text, as with {{if}}, changes nothing and prints nothing.
func TestBop_Run_Insert_BlankTextChangesNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/list.txt@items.tmpl": templateFile("{{if .name}}- {{.name}}{{end}}\n"),
		"k/new.txt.tmpl":        templateFile("new"),
	})
	fixture.write("o/list.txt", "bop:items\n")

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME=")

	// Assert
	if want := (outcome{stdout: "created new.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("o/list.txt"); got != "bop:items\n" {
		test.Errorf("list.txt = %q, want it unchanged", got)
	}
}

// A Go file in go/format form stays in it after the insert; a Go file that is not in that form
// gets only the inserted lines, so formatting written by hand is not changed.
func TestBop_Run_Insert_GoFormKeptAsFound(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, original, want string }{
		{
			name:     "formatted file is formatted",
			original: "package p\n\nvar x = []int{\n\t// bop:items\n}\n",
			want:     "package p\n\nvar x = []int{\n\t1,\n\t// bop:items\n}\n",
		},
		{
			name:     "file written by hand stays as written",
			original: "package p\nvar  x = []int{\n  // bop:items\n}\n",
			want:     "package p\nvar  x = []int{\n  1 ,\n  // bop:items\n}\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, fstest.MapFS{"k/p.go@items.tmpl": templateFile("1 ,\n")})
			fixture.write("o/p.go", testCase.original)

			// Act
			result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

			// Assert
			if want := (outcome{stdout: "updated p.go\n"}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			if got := fixture.read("o/p.go"); got != testCase.want {
				test.Errorf("p.go = %q, want %q", got, testCase.want)
			}
		})
	}
}

// Only <file>@<anchor>.tmpl with an anchor of letters, digits, _ and -, a letter first, is an
// insert template; any other name with @ is a template that creates a file.
func TestBop_Run_AtWithoutAnchor_CreatesFile(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/user@host.txt.tmpl": templateFile("a"),
		"k/@lead.tmpl":         templateFile("b"),
		"k/a@1.tmpl":           templateFile("c"),
	})

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

	// Assert
	if want := (outcome{stdout: "created @lead\ncreated a@1\ncreated user@host.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// Each refusal of an insert, literally; with it no file is created and the target is unchanged.
func TestBop_Run_InsertRefusal_ChangesNothing(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name     string
		template string // inserts into o/list.txt unless the case says otherwise
		text     string
		target   string // content of o/list.txt, absent when empty
		want     string
	}{
		{
			name:     "target does not exist",
			template: "list.txt@items.tmpl",
			text:     "a",
			want:     `bop: template "list.txt@items.tmpl" inserts into "list.txt", which does not exist: create the file first or fix the template path` + "\n",
		},
		{
			name:     "target is a directory",
			template: "d@items.tmpl",
			text:     "a",
			want:     `bop: template "d@items.tmpl" inserts into "d", which is not a regular file` + "\n",
		},
		{
			name:     "no marker",
			template: "list.txt@items.tmpl",
			text:     "a",
			target:   "bop:item\nbop:items2\n",
			want:     `bop: template "list.txt@items.tmpl" inserts at bop:items, but "list.txt" has no line with it: add a line with bop:items where the text goes` + "\n",
		},
		{
			name:     "two markers",
			template: "list.txt@items.tmpl",
			text:     "a",
			target:   "# bop:items\n// bop:items\n",
			want:     `bop: template "list.txt@items.tmpl" inserts at bop:items, but "list.txt" has 2 lines with it: keep one` + "\n",
		},
		{
			name:     "marker in text",
			template: "list.txt@items.tmpl",
			text:     "a // bop:items",
			target:   "bop:items\n",
			want:     `bop: template "list.txt@items.tmpl" gives text with its own marker bop:items: remove the marker from the template` + "\n",
		},
		{
			name:     "text already inserted",
			template: "list.txt@items.tmpl",
			text:     "- {{.name}}\n",
			target:   "list:\n  - a\n  # bop:items\n",
			want:     `bop: "list.txt" already has the text template "list.txt@items.tmpl" inserts: bop does not insert it twice` + "\n",
		},
		{
			name:     "invalid Go",
			template: "p.go@items.tmpl",
			text:     ")",
			want:     `bop: template "p.go@items.tmpl" gives invalid Go in "p.go": 3:1: expected declaration, found ')'` + "\n",
		},
		{
			name:     "target outside the output directory",
			template: "{{.up}}list.txt@items.tmpl",
			text:     "a",
			want:     `bop: template "{{.up}}list.txt@items.tmpl" gives path "../list.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, fstest.MapFS{
				"k/" + testCase.template: templateFile(testCase.text),
				"k/new.txt.tmpl":         templateFile("new"),
			})
			if testCase.target != "" {
				fixture.write("o/list.txt", testCase.target)
			}
			if strings.HasPrefix(testCase.template, "d@") {
				if err := os.Mkdir(filepath.Join(fixture.root, "o", "d"), 0o755); err != nil {
					test.Fatal(err)
				}
			}
			if strings.HasPrefix(testCase.template, "p.go") {
				fixture.write("o/p.go", "package p\n\n// bop:items\n")
			}

			// Act
			result := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME=a", "UP=../")

			// Assert
			if want := (outcome{stderr: testCase.want, code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			if got := fixture.read("o/new.txt"); got != "" {
				test.Errorf("o/new.txt is written: %q", got)
			}
			if got := fixture.read("o/list.txt"); got != testCase.target {
				test.Errorf("o/list.txt = %q, want it unchanged %q", got, testCase.target)
			}
		})
	}
}

// Failed write of an update: the second file cannot be replaced, so the run restores the first,
// removes the file it created and exits 2.
func TestBop_Run_UpdateFails_UndoesRun(test *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		test.Skip("needs a directory the test cannot write into")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{
		"k/a/list.txt@items.tmpl": templateFile("a"),
		"k/b/list.txt@items.tmpl": templateFile("b"),
		"k/c/new.txt.tmpl":        templateFile("new"),
	})
	fixture.write("o/a/list.txt", "bop:items\n")
	fixture.write("o/b/list.txt", "bop:items\n")
	readOnly := filepath.Join(fixture.root, "o", "b")
	if err := os.Chmod(readOnly, 0o555); err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() { _ = os.Chmod(readOnly, 0o755) })

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

	// Assert
	prefix, suffix := `bop: writing "b/list.txt" failed: `, "; the changes of this run are undone\n"
	if !strings.HasPrefix(result.stderr, prefix) || !strings.HasSuffix(result.stderr, suffix) || strings.Count(result.stderr, "\n") != 1 {
		test.Errorf("stderr = %q, want one line %q<OS error>%q", result.stderr, prefix, suffix)
	}
	if result.code != 2 || result.stdout != "" {
		test.Errorf("exit code %d, stdout %q; want 2 and nothing", result.code, result.stdout)
	}
	for _, listPath := range []string{"o/a/list.txt", "o/b/list.txt"} {
		if got := fixture.read(listPath); got != "bop:items\n" {
			test.Errorf("%s = %q, want it restored", listPath, got)
		}
	}
	if _, err := os.Lstat(filepath.Join(fixture.root, "o", "c")); !os.IsNotExist(err) {
		test.Errorf("o/c is left after the failed write: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(fixture.root, "o", "a"))
	if err != nil {
		test.Fatal(err)
	}
	if len(entries) != 1 {
		test.Errorf("o/a has %d entries, want only list.txt: a temporary file is left", len(entries))
	}
}
