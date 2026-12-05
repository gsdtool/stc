package stc_test

// Tests of phase 2: data from commands and files, -values, and partials.

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// helperRun gives a run of recipe.yaml that runs the data helper with args, as YAML.
func helperRun(args ...string) string {
	quoted := []string{"'" + helperBinary + "'"}
	for _, arg := range args {
		quoted = append(quoted, "'"+arg+"'")
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// A data command runs in the project root with its arguments executed as templates, and knows where
// the recipe is applied; its JSON output is a value of the templates, and each goes over a data list.
// A data file, JSON or YAML, is read from the project root; a later data uses an earlier one.
func TestStc_Data_FromCommandAndFile(test *testing.T) {
	test.Parallel()
	// Arrange
	manifest := fmt.Sprintf(`params:
  name: {}
data:
  info:
    run: %s
  schema:
    file: schemas/{{.name}}.yaml
  echo:
    run: %s
include:
  - recipe: field
    each: schema
    with:
      name: "{{.item.name}}"
      type: "{{.item.type}}"
`, helperRun("env", "{{.name}}"), helperRun("print", `{"count": {{len .schema}}}`))
	files := recipeK(manifest, map[string]string{
		"{{.name}}.txt.tmpl": "at={{.info.at}} arg={{index .info.args 0}} cwd={{eq .info.cwd .info.project}} count={{.echo.count}}\n",
	})
	withRecipe(files, "field", "params:\n  name: {}\n  type: {}\n", map[string]string{"{{.name}}.field.tmpl": "{{.type}}"})
	fixture := newFixture(test, files)
	fixture.write("schemas/invoice.yaml", "- name: total\n  type: money\n- name: due\n  type: date\n")
	fixture.write("internal/keep.txt", "mine")

	// Act
	result := fixture.runIn("internal", "new", "k", "-at", ".", "name=invoice")

	// Assert
	want := outcome{stdout: "created internal/due.field\ncreated internal/invoice.txt\ncreated internal/total.field\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got, want := fixture.read("internal/invoice.txt"), "at=internal arg=invoice cwd=true count=2\n"; got != want {
		test.Errorf("invoice.txt = %q, want %q", got, want)
	}
	if got := fixture.read("internal/due.field"); got != "date" {
		test.Errorf("due.field = %q, want %q", got, "date")
	}
}

// Each refusal of a data, literally; nothing is written.
func TestStc_Data_Refusal_ChangesNothing(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name     string
		manifest string
		want     string
	}{
		{
			name:     "command fails",
			manifest: "data:\n  info:\n    run: " + helperRun("fail") + "\n",
			want:     `stc: k: data "info": ` + helperBinary + ` failed: exit status 3: broken input`,
		},
		{
			name:     "command runs too long",
			manifest: "data:\n  info:\n    run: " + helperRun("sleep") + "\n    timeout: 200ms\n",
			want:     `stc: k: data "info": ` + helperBinary + ` did not finish in 200ms`,
		},
		{
			name:     "command prints nothing",
			manifest: "data:\n  info:\n    run: " + helperRun("silent") + "\n",
			want:     `stc: k: data "info": ` + helperBinary + ` gives no output: it must print JSON or YAML`,
		},
		{
			name:     "command prints no JSON",
			manifest: "data:\n  info:\n    run: " + helperRun("print", "[a") + "\n",
			want:     `stc: k: data "info": the output of ` + helperBinary + ` is not JSON or YAML: line 1: did not find expected ',' or ']'`,
		},
		{
			name:     "command does not exist",
			manifest: "data:\n  info:\n    run: [./scripts/none.sh]\n",
			want:     `stc: k: data "info": ./scripts/none.sh failed: fork/exec {root}/scripts/none.sh: no such file or directory`,
		},
		{
			name:     "file does not exist",
			manifest: "data:\n  info:\n    file: none.json\n",
			want:     `stc: k: data "info": file "none.json" cannot be read: no such file or directory`,
		},
		{
			name:     "file outside",
			manifest: "data:\n  info:\n    file: ../x.json\n",
			want:     `stc: k: data "info": file "../x.json" is outside the project: a path must be relative, without .. and empty parts`,
		},
		{
			name:     "each over data that is not a list",
			manifest: "data:\n  info:\n    run: " + helperRun("print", `{"a": 1}`) + "\ninclude:\n  - recipe: k\n    each: info\n",
			want:     `stc: k: include 1: each "info" is not a list`,
		},
		{
			name:     "data with both sources",
			manifest: "data:\n  info:\n    run: [a]\n    file: b\n",
			want:     `stc: ` + manifestK + `:2: data "info" needs either run or file`,
		},
		{
			name:     "data with the name of a parameter",
			manifest: "params:\n  info: {}\ndata:\n  info:\n    file: b\n",
			want:     `stc: ` + manifestK + `:4: data "info" has the name of a parameter or of project, item, index`,
		},
		{
			name:     "data timeout not a duration",
			manifest: "data:\n  info:\n    file: b\n    timeout: soon\n",
			want:     `stc: ` + manifestK + `:4: data "info": timeout "soon" is not a positive duration such as 30s`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK(testCase.manifest, map[string]string{"a.txt.tmpl": "a"}))
			before := fixture.snapshot()

			// Act
			result := fixture.run("new", "k")

			// Assert
			want := outcome{stderr: strings.ReplaceAll(testCase.want, "{root}", fixture.resolvedRoot()) + "\n", code: 1}
			if result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// -values reads parameters from a JSON or YAML file, or from stdin: numbers and booleans as text,
// lists as items joined by commas.
func TestStc_Values_FromFileAndStdin(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("params:\n  name: {}\n  size: {}\n  api:\n    type: bool\n  tags:\n    type: list\n",
		map[string]string{"{{.name}}.txt.tmpl": "{{.size}} {{.api}} {{join .tags \"+\"}}"}))
	fixture.write("values.json", `{"name": "a", "size": 3, "api": true, "tags": ["x", "y"]}`)

	// Act
	fromFile := fixture.run("new", "k", "-values", "values.json")
	fromStdin := fixture.runWith(".", "name: b\nsize: 4\napi: false\ntags: [z]\n", "new", "k", "-values", "-")

	// Assert
	if fromFile != (outcome{stdout: "created a.txt\n"}) || fromStdin != (outcome{stdout: "created b.txt\n"}) {
		test.Errorf("runs = %+v and %+v, want a.txt and b.txt created", fromFile, fromStdin)
	}
	if got := fixture.read("a.txt"); got != "3 true x+y" {
		test.Errorf("a.txt = %q, want %q", got, "3 true x+y")
	}
	if got := fixture.read("b.txt"); got != "4 false z" {
		test.Errorf("b.txt = %q, want %q", got, "4 false z")
	}
}

// Each refusal of -values, literally.
func TestStc_Values_Refusal_ChangesNothing(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, values, want string }{
		{name: "not a mapping", values: "[a]", want: `stc: -values "-" is not a mapping of parameters to values`},
		{name: "not YAML", values: "a: [", want: `stc: -values "-" is not JSON or YAML: line 1: did not find expected node content`},
		{name: "nested", values: "name: {a: b}", want: `stc: -values "-": value of "name" is neither text, a number, true or false, nor a list of them`},
		{name: "item with comma", values: "tags: [a, 'b,c']", want: `stc: -values "-": an item of "tags" is empty or has a comma, which a list item cannot have`},
		{name: "key invalid", values: "Name: a", want: `stc: key "Name" is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _`},
		{name: "also on the command line", values: "name: a", want: `stc: key "name" is given in -values and on the command line: keep one value`},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK("params:\n  name: {}\n  tags:\n    type: list\n    default: ''\n", map[string]string{"a.txt.tmpl": "a"}))
			before := fixture.snapshot()

			// Act
			result := fixture.runWith(".", testCase.values, "new", "k", "-values", "-", "name=b")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// A partial of .stc/partials/ is a template every template has by its name, its path without
// .tmpl; one that does not parse is a refusal of the project.
func TestStc_Partials_SharedByEveryRecipe(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK(nameParam+"next: '{{template \"go/header\" .}}'\n", map[string]string{"{{.name}}.go.tmpl": "{{template \"go/header\" .}}package {{.name}}\n"})
	files[".stc/partials/go/header.tmpl"] = templateFile("// Code of {{.project.org}}.\n")
	files[".stc/config.yaml"] = templateFile("values:\n  org: acme\n")
	fixture := newFixture(test, files)
	broken := newFixture(test, fstest.MapFS{
		".stc/recipes/k/recipe.yaml": templateFile(nameParam),
		".stc/recipes/k/a.txt.tmpl":  templateFile("a"),
		".stc/partials/broken.tmpl":  templateFile("{{"),
	})

	// Act
	result := fixture.run("new", "k", "name=billing")
	refused := broken.run("new", "k", "name=a")

	// Assert
	if want := (outcome{stdout: "created billing.go\n\nk:\n  // Code of acme.\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got, want := fixture.read("billing.go"), "// Code of acme.\npackage billing\n"; got != want {
		test.Errorf("billing.go = %q, want %q", got, want)
	}
	if want := (outcome{stderr: "stc: .stc/partials/broken.tmpl does not parse: broken:1: unclosed action\n", code: 1}); refused != want {
		test.Errorf("broken = %+v, want %+v", refused, want)
	}
}

// A data command killed at its timeout does not keep stc waiting for a process it started, which
// still holds its output open.
func TestStc_Data_TimeoutWithOrphan_RefusedInTime(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("data:\n  info:\n    run: "+helperRun("orphan")+"\n    timeout: 200ms\n", map[string]string{"a.txt.tmpl": "{{.info}}"}))

	// Act
	start := time.Now()
	result := fixture.run("new", "k")
	elapsed := time.Since(start)

	// Assert
	if result.code != 1 || !strings.Contains(result.stderr, "did not finish in 200ms") {
		test.Errorf("run = %+v, want the refusal of the timeout", result)
	}
	if elapsed > 4*time.Second {
		test.Errorf("run took %s, want it to stop soon after the timeout", elapsed)
	}
}

// -values gives each scalar as it is written, as the command line would: a number keeps its
// digits, and a date is text.
func TestStc_Values_ScalarsAsWritten(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK("params:\n  a: {}\n  b: {}\n  c: {}\n  d: {type: list}\n", map[string]string{"out.txt.tmpl": "{{.a}}|{{.b}}|{{.c}}|{{join .d \"+\"}}"}))
	fixture.write("values.yaml", "a: 1.10\nb: 0755\nc: 2024-01-01\nd: [1e3, x]\n")

	// Act
	result := fixture.run("new", "k", "-values", "values.yaml")

	// Assert
	if result.code != 0 {
		test.Errorf("run = %+v, want success", result)
	}
	if got, want := fixture.read("out.txt"), "1.10|0755|2024-01-01|1e3+x"; got != want {
		test.Errorf("out.txt = %q, want %q", got, want)
	}
}

// each goes over a list field of a data, spec.ops, as over a data that is a list.
func TestStc_Data_EachOverField(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK("data:\n  spec:\n    file: spec.yaml\ninclude:\n  - recipe: op\n    each: spec.ops\n    with:\n      name: '{{.item}}'\n", nil)
	withRecipe(files, "op", nameParam, map[string]string{"ops/{{.name}}.txt.tmpl": "{{.name}}"})
	fixture := newFixture(test, files)
	fixture.write("spec.yaml", "ops: [create, delete]\n")

	// Act
	result := fixture.run("new", "k")

	// Assert
	if want := (outcome{stdout: "created ops/create.txt\ncreated ops/delete.txt\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}
