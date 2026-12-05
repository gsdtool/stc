package stc_test

// Tests of list, show, check and schema.

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

// list prints each recipe with the first line of its description, in name order, the built-in recipes
// last; -json as data.
func TestStc_List_PrintsRecipes(test *testing.T) {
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
	var recipes []struct{ Name, Description string }
	if err := json.Unmarshal([]byte(data.stdout), &recipes); err != nil || len(recipes) != 12 || recipes[1].Name != "module" || recipes[3].Name != "stc/config" {
		test.Errorf("list -json = %+v (%v), want the three recipes and the built-in ones", data, err)
	}
}

// show prints the description, the parameters in the order recipe.yaml declares them, the includes
// and the examples as commands.
func TestStc_Show_PrintsRecipe(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(`description: |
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
  - recipe: k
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

// check checks every recipe and plans every example: success says how much it checked; a recipe
// without examples is a warning.
func TestStc_Check_PlansExamples(test *testing.T) {
	test.Parallel()
	// Arrange
	files := moduleProject()
	files[".stc/recipes/module/recipe.yaml"] = templateFile(string(files[".stc/recipes/module/recipe.yaml"].Data) + "examples:\n  - name: billing\n    domains: invoice\n    db: postgres\n")
	fixture := newFixture(test, files)
	before := fixture.snapshot()

	// Act
	result := fixture.run("check")

	// Assert
	want := outcome{
		stdout: "checked 3 recipes and 1 example\n",
		stderr: `stc: recipe "domain" has no examples: add examples to .stc/recipes/domain/recipe.yaml so that stc check plans it` + "\n" +
			`stc: recipe "store" has no examples: add examples to .stc/recipes/store/recipe.yaml so that stc check plans it` + "\n",
	}
	if result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
	fixture.assertUnchanged(before)
}

// check refuses what any recipe gets wrong, at once: templates that do not parse, includes of recipes
// that do not exist, cycles, recipe.yaml problems, and examples whose plan is refused, applied where
// their at says.
func TestStc_Check_RefusesProblemsOfEveryRecipe(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name  string
		files fstest.MapFS
		want  string
	}{
		{
			name: "template and its path parse, recipes exist, no cycle",
			files: withRecipe(withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n  - recipe: zz\n", map[string]string{"x.txt.tmpl": "{{"}),
				"b", "include:\n  - recipe: a\n", map[string]string{"{{.y.txt.tmpl": "y"}), "c", "params: [x]\n", nil),
			want: `stc: a: template "x.txt.tmpl" does not parse: x.txt.tmpl:1: unclosed action` + "\n" +
				`stc: a: include 2: recipe "zz" does not exist; recipes: a, b, c` + "\n" +
				`stc: b: template "{{.y.txt.tmpl" does not parse: {{.y.txt.tmpl:1: unclosed action` + "\n" +
				`stc: .stc/recipes/c/recipe.yaml:1: expected a mapping, found a list` + "\n" +
				`stc: a: recipe "a" includes itself: a > b > a`,
		},
		{
			name:  "examples planned where at says",
			files: withRecipe(fstest.MapFS{}, "a", "params:\n  name:\n    type: words\nexamples:\n  - name: ok\n  - name: not ok\n  - name: x\n    at: ../up\n", map[string]string{"{{.name}}.txt.tmpl": "a"}),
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

// schema prints the JSON Schema of recipe.yaml by default, and of config.yaml when asked.
func TestStc_Schema_PrintsJSONSchema(test *testing.T) {
	test.Parallel()
	fixture := newFixture(test, fstest.MapFS{})
	for _, check := range []struct {
		args  []string
		title string
	}{{[]string{"schema"}, "stc recipe.yaml"}, {[]string{"schema", "recipe"}, "stc recipe.yaml"}, {[]string{"schema", "config"}, "stc config.yaml"}} {
		result := fixture.run(check.args...)
		var schema struct{ Title string }
		if err := json.Unmarshal([]byte(result.stdout), &schema); err != nil || schema.Title != check.title || result.code != 0 {
			test.Errorf("stc %v = %+v (%v), want a JSON Schema titled %q", check.args, result, err, check.title)
		}
	}
	if result := fixture.run("schema", "zz"); result != (outcome{stderr: "stc: no schema \"zz\": write stc schema recipe or stc schema config\n", code: 1}) {
		test.Errorf("schema zz = %+v", result)
	}
}

// list lists the recipes that load and gives the refusals of the others after them, exit 1.
func TestStc_List_BrokenRecipeListsTheOthers(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"})
	withRecipe(files, "bad", "params: [\n", map[string]string{"a.txt.tmpl": "a"})
	fixture := newFixture(test, files)

	// Act
	result := fixture.run("list")

	// Assert
	want := outcome{stdout: "k\n" + builtinList, stderr: "stc: .stc/recipes/bad/recipe.yaml:1: did not find expected node content\n", code: 1}
	if result != want {
		test.Errorf("list = %+v, want %+v", result, want)
	}
}
