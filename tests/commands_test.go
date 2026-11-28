package stc_test

// Tests of list, show, check and schema.

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

// list prints each kind with the first line of its description, in name order, the built-in kinds
// last; -json as data.
func TestStc_List_PrintsKinds(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())

	// Act
	text := fixture.run("list")
	data := fixture.run("list", "-json")

	// Assert
	if want := (outcome{stdout: "domain\nmodule\nstore\n" + builtinList}); text != want {
		test.Errorf("list = %+v, want %+v", text, want)
	}
	var kinds []struct{ Name, Description string }
	if err := json.Unmarshal([]byte(data.stdout), &kinds); err != nil || len(kinds) != 12 || kinds[1].Name != "module" || kinds[3].Name != "stc/config" {
		test.Errorf("list -json = %+v (%v), want the three kinds and the built-in ones", data, err)
	}
}

// show prints the description, the parameters in the order kind.yaml declares them, the includes
// and the examples as commands.
func TestStc_Show_PrintsKind(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, kindK(`description: |
  A module.
  With domains.
params:
  name:
    help: module name
    type: words
  db:
    help: storage
    choices: [postgres, none]
    default: none
  title:
    default: "a b"
include:
  - kind: k
    at: x/{{.name}}
    if: '{{eq .db "none"}}'
examples:
  - name: billing
    db: postgres
  - title: it's
    name: audit
  - name: crm
    at: internal/x
`, map[string]string{"a.txt.tmpl": "a"}))

	// Act
	result := fixture.run("show", "k")

	// Assert
	wantLines := []string{
		"k", "  A module.", "  With domains.", "", "parameters:",
		"  name   words, required                        module name",
		"  db     string: postgres | none, default none  storage",
		"  title  string, default 'a b'",
		"", "includes:", `  k at x/{{.name}}, if {{eq .db "none"}}`,
		"", "examples:", "  stc new k name=billing db=postgres", `  stc new k name=audit 'title=it'\''s'`,
		"  stc new k -at internal/x name=crm",
	}
	if want := (outcome{stdout: strings.Join(wantLines, "\n") + "\n"}); result != want {
		test.Errorf("show = %+v, want %+v", result, want)
	}
}

// check checks every kind and plans every example: success says how much it checked; a kind
// without examples is a warning.
func TestStc_Check_PlansExamples(test *testing.T) {
	test.Parallel()
	// Arrange
	files := moduleProject()
	files[".stc/kinds/module/kind.yaml"] = templateFile(string(files[".stc/kinds/module/kind.yaml"].Data) + "examples:\n  - name: billing\n    domains: invoice\n    db: postgres\n")
	fixture := newFixture(test, files)
	before := fixture.snapshot()

	// Act
	result := fixture.run("check")

	// Assert
	want := outcome{
		stdout: "checked 3 kinds and 1 example\n",
		stderr: `stc: kind "domain" has no examples: add examples to .stc/kinds/domain/kind.yaml so that stc check plans it` + "\n" +
			`stc: kind "store" has no examples: add examples to .stc/kinds/store/kind.yaml so that stc check plans it` + "\n",
	}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
	fixture.assertUnchanged(before)
}

// check refuses what any kind gets wrong, at once: templates that do not parse, includes of kinds
// that do not exist, cycles, kind.yaml problems, and examples whose plan is refused, applied where
// their at says.
func TestStc_Check_RefusesProblemsOfEveryKind(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name  string
		files fstest.MapFS
		want  string
	}{
		{
			name: "template and its path parse, kinds exist, no cycle",
			files: withKind(withKind(withKind(fstest.MapFS{}, "a", "include:\n  - kind: b\n  - kind: zz\n", map[string]string{"x.txt.tmpl": "{{"}),
				"b", "include:\n  - kind: a\n", map[string]string{"{{.y.txt.tmpl": "y"}), "c", "params: [x]\n", nil),
			want: `stc: a: template "x.txt.tmpl" does not parse: x.txt.tmpl:1: unclosed action` + "\n" +
				`stc: a: include 2: kind "zz" does not exist; kinds: a, b, c` + "\n" +
				`stc: b: template "{{.y.txt.tmpl" does not parse: {{.y.txt.tmpl:1: unclosed action` + "\n" +
				`stc: .stc/kinds/c/kind.yaml:1: expected a mapping, found a list` + "\n" +
				`stc: a: kind "a" includes itself: a > b > a`,
		},
		{
			name:  "examples planned where at says",
			files: withKind(fstest.MapFS{}, "a", "params:\n  name:\n    type: words\nexamples:\n  - name: ok\n  - name: not ok\n  - name: x\n    at: ../up\n", map[string]string{"{{.name}}.txt.tmpl": "a"}),
			want: `stc: a example 2: a: parameter "name": the value is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal` + "\n" +
				`stc: a example 3: at "../up" is outside the project: a path must be relative, without .. and empty parts`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, testCase.files)

			// Act
			result := fixture.run("check")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("check = %+v, want %+v", result, want)
			}
		})
	}
}

// schema prints the JSON Schema of kind.yaml by default, and of config.yaml when asked.
func TestStc_Schema_PrintsJSONSchema(test *testing.T) {
	test.Parallel()
	fixture := newFixture(test, fstest.MapFS{})
	for _, check := range []struct {
		args  []string
		title string
	}{{[]string{"schema"}, "stc kind.yaml"}, {[]string{"schema", "kind"}, "stc kind.yaml"}, {[]string{"schema", "config"}, "stc config.yaml"}} {
		result := fixture.run(check.args...)
		var schema struct{ Title string }
		if err := json.Unmarshal([]byte(result.stdout), &schema); err != nil || schema.Title != check.title || result.code != 0 {
			test.Errorf("stc %v = %+v (%v), want a JSON Schema titled %q", check.args, result, err, check.title)
		}
	}
	if result := fixture.run("schema", "zz"); result != (outcome{stderr: "stc: no schema \"zz\": write stc schema kind or stc schema config\n", code: 1}) {
		test.Errorf("schema zz = %+v", result)
	}
}

// list lists the kinds that load and gives the refusals of the others after them, exit 1.
func TestStc_List_BrokenKindListsTheOthers(test *testing.T) {
	test.Parallel()
	// Arrange
	files := kindK(nameParam, map[string]string{"a.txt.tmpl": "a"})
	withKind(files, "bad", "params: [\n", map[string]string{"a.txt.tmpl": "a"})
	fixture := newFixture(test, files)

	// Act
	result := fixture.run("list")

	// Assert
	want := outcome{stdout: "k\n" + builtinList, stderr: "stc: .stc/kinds/bad/kind.yaml:1: did not find expected node content\n", code: 1}
	if result != want {
		test.Errorf("list = %+v, want %+v", result, want)
	}
}
