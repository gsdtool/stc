package stc_test

import (
	"strings"
	"testing"
	"testing/fstest"
)

// builtinList is what stc list prints of the built-in recipes, after the recipes of the project.
const builtinList = `stc/config    the config.yaml of the project, with places for stc/value and stc/source
stc/guide     .stc/AGENTS.md, how to work with stc in the project, and .stc/CLAUDE.md that imports it
stc/init      starts stc in a project: stc/config and stc/guide
stc/insert    a new insert template of a recipe, which adds text above a stc:<anchor> line
stc/partial   a new partial, a template every recipe of the project can use
stc/recipe    a new recipe: its recipe.yaml and its first template
stc/source    a new source of config.yaml, a git repository of recipes to use as <source>/<recipe>
stc/template  a new template of a recipe, which creates one more file
stc/value     a new value of config.yaml, which every template sees as {{.project.<key>}}
`

// Without .stc/, the built-in recipes work in the current directory: stc/recipe starts the project
// with a recipe that stc check plans and stc new applies once its template has text.
func TestStc_Builtin_RecipeStartsProject(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{})

	// Act
	listed := fixture.run("list")
	created := fixture.run("new", "stc/recipe", "name=Handler", "file=notes/{{snake .name}}.md")
	checked := fixture.run("check")
	fixture.write(".stc/recipes/handler/notes/{{snake .name}}.md.tmpl", "# {{Camel .name}}\n")
	applied := fixture.run("new", "handler", "name=create_order")
	again := fixture.run("new", "stc/recipe", "name=handler")

	// Assert
	if want := (outcome{stdout: builtinList}); listed != want {
		test.Errorf("list = %+v, want %+v", listed, want)
	}
	want := outcome{stdout: "created .stc/recipes/handler/notes/{{snake .name}}.md.tmpl\ncreated .stc/recipes/handler/recipe.yaml\n\n" +
		"stc/recipe:\n  Write the text of .stc/recipes/handler/notes/{{snake .name}}.md.tmpl, then try it:\n" +
		"    stc new handler name=example -dry-run -diff\n  stc check plans the example of .stc/recipes/handler/recipe.yaml.\n"}
	if created != want {
		test.Errorf("new stc/recipe = %+v, want %+v", created, want)
	}
	wantManifest := "# The recipe of stc new handler; stc schema recipe gives every field.\ndescription: TODO what handler makes\n" +
		"params:\n  name:\n    help: the name of the new handler\n    type: words\nexamples:\n  - name: example\n"
	if got := fixture.read(".stc/recipes/handler/recipe.yaml"); got != wantManifest {
		test.Errorf("recipe.yaml = %q, want %q", got, wantManifest)
	}
	if want := (outcome{stdout: "checked 1 recipe and 1 example\n"}); checked != want {
		test.Errorf("check = %+v, want %+v", checked, want)
	}
	if want := (outcome{stdout: "created notes/create_order.md\n"}); applied != want {
		test.Errorf("new handler = %+v, want %+v", applied, want)
	}
	if got := fixture.read("notes/create_order.md"); got != "# CreateOrder\n" {
		test.Errorf("create_order.md = %q, want %q", got, "# CreateOrder\n")
	}
	if again.code != 1 || !strings.Contains(again.stderr, `gives ".stc/recipes/handler/recipe.yaml", which already exists`) {
		test.Errorf("second new stc/recipe = %+v, want the refusal of the existing recipe.yaml", again)
	}
}

// stc/config writes config.yaml with markers, where stc/value and stc/source insert; the values
// reach the templates, and a source of stc/source waits for stc fetch.
func TestStc_Builtin_ConfigTakesValuesAndSources(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"out.txt.tmpl": "{{.project.module_path}}\n"}))

	// Act
	configured := fixture.run("new", "stc/config")
	valued := fixture.run("new", "stc/value", "key=module_path", "value=example.com/shop")
	sourced := fixture.run("new", "stc/source", "name=acme", "git=https://example.com/recipes", "ref=v1", "trust=true")
	applied := fixture.run("new", "k", "name=a")
	used := fixture.run("new", "acme/module", "name=a")

	// Assert
	if want := (outcome{stdout: "created .stc/config.yaml\n\nstc/config:\n  Add values with stc new stc/value key=<key> value=<value>, sources with stc new stc/source.\n"}); configured != want {
		test.Errorf("new stc/config = %+v, want %+v", configured, want)
	}
	if want := (outcome{stdout: "updated .stc/config.yaml\n\nstc/value:\n  Templates now have {{.project.module_path}}.\n"}); valued != want {
		test.Errorf("new stc/value = %+v, want %+v", valued, want)
	}
	if want := (outcome{stdout: "updated .stc/config.yaml\n\nstc/source:\n  Run stc fetch, then stc list shows the recipes of acme.\n"}); sourced != want {
		test.Errorf("new stc/source = %+v, want %+v", sourced, want)
	}
	wantConfig := `# The configuration of stc in this project; stc schema config gives every field.

# Values every template sees as {{.project.<key>}}: stc new stc/value adds one.
values:
  module_path: "example.com/shop"
  # stc:values

# Repositories of recipes shared by projects: stc new stc/source adds one, stc fetch fetches them.
sources:
  acme:
    git: "https://example.com/recipes"
    ref: "v1"
    trust: true
  # stc:sources
`
	if got := fixture.read(".stc/config.yaml"); got != wantConfig {
		test.Errorf("config.yaml = %q, want %q", got, wantConfig)
	}
	if want := (outcome{stdout: "created out.txt\n"}); applied != want {
		test.Errorf("new k = %+v, want %+v", applied, want)
	}
	if got := fixture.read("out.txt"); got != "example.com/shop\n" {
		test.Errorf("out.txt = %q, want the value of config.yaml", got)
	}
	if want := (outcome{stderr: "stc: source \"acme\" is not fetched: run stc fetch\n", code: 1}); used != want {
		test.Errorf("new acme/module = %+v, want %+v", used, want)
	}
}

// stc/init starts a project with config.yaml and the guide, AGENTS.md and the CLAUDE.md that
// imports it.
func TestStc_Builtin_InitWritesConfigAndGuide(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{})

	// Act
	started := fixture.run("new", "stc/init")
	again := fixture.run("new", "stc/init")

	// Assert
	if !strings.HasPrefix(started.stdout, "created .stc/AGENTS.md\ncreated .stc/CLAUDE.md\ncreated .stc/config.yaml\n\nstc/init:\n  Start a recipe with stc new stc/recipe name=<recipe>.\n\nstc/init > stc/config:\n") || started.code != 0 {
		test.Errorf("new stc/init = %+v, want the three files and the next texts", started)
	}
	if got := fixture.read(".stc/CLAUDE.md"); got != "@AGENTS.md\n" {
		test.Errorf("CLAUDE.md = %q, want the import of AGENTS.md", got)
	}
	if got := fixture.read(".stc/AGENTS.md"); !strings.Contains(got, "stc new <recipe> key=value ... -dry-run -diff") || !strings.Contains(got, "internal/{{snake .name}}.go.tmpl") ||
		!strings.Contains(got, `delims: ["[[", "]]"]`) || !strings.Contains(got, "uses `[[.name]]`") {
		test.Errorf("AGENTS.md = %q, want the guide with its templates kept", got)
	}
	if again.code != 1 || strings.Count(again.stderr, "already exists") != 3 {
		test.Errorf("second new stc/init = %+v, want the three existing files refused", again)
	}
}

// stc/template, stc/insert and stc/partial add templates to a recipe and partials to the project, each
// named as stc reads it.
func TestStc_Builtin_TemplatesInsertsAndPartials(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"}))

	// Act
	templated := fixture.run("new", "stc/template", "recipe=k", "file=b/{{snake .name}}.txt")
	inserted := fixture.run("new", "stc/insert", "recipe=k", "file=routes.go", "anchor=routes")
	partial := fixture.run("new", "stc/partial", "name=go/header")

	// Assert
	if want := (outcome{stdout: "created .stc/recipes/k/b/{{snake .name}}.txt.tmpl\n\nstc/template:\n  Write the text of .stc/recipes/k/b/{{snake .name}}.txt.tmpl.\n"}); templated != want {
		test.Errorf("new stc/template = %+v, want %+v", templated, want)
	}
	if want := (outcome{stdout: "created .stc/recipes/k/routes.go@routes.tmpl\n\nstc/insert:\n" +
		"  Write the text of .stc/recipes/k/routes.go@routes.tmpl, and put a line with\n" +
		"  stc:routes into routes.go where the text goes, such as // stc:routes.\n"}); inserted != want {
		test.Errorf("new stc/insert = %+v, want %+v", inserted, want)
	}
	if want := (outcome{stdout: "created .stc/partials/go/header.tmpl\n\nstc/partial:\n" +
		"  Write the text of .stc/partials/go/header.tmpl; a template uses it as\n    {{template \"go/header\" .}}\n"}); partial != want {
		test.Errorf("new stc/partial = %+v, want %+v", partial, want)
	}
	if got, want := fixture.read(".stc/partials/go/header.tmpl"), "{{/* TODO the text of the partial go/header */}}\n"; got != want {
		test.Errorf("header.tmpl = %q, want %q", got, want)
	}
}

// The built-in recipes are no source of config.yaml: a source cannot take their name, stc fetch has
// nothing to fetch for them, and without .stc/ the recipes of a project are refused.
func TestStc_Builtin_Refusals(test *testing.T) {
	test.Parallel()
	// Arrange
	named := newFixture(test, fstest.MapFS{".stc/config.yaml": templateFile("sources:\n  stc:\n    git: https://example.com/recipes\n    ref: v1\n")})
	plain := newFixture(test, recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"}))
	empty := newFixture(test, fstest.MapFS{})

	// Act
	listed := named.run("list")
	fetched := plain.run("fetch")
	show := empty.run("show", "k")

	// Assert
	if want := (outcome{stderr: "stc: .stc/config.yaml: source \"stc\" is the name of the recipes built into stc: choose another name\n", code: 1}); listed != want {
		test.Errorf("list = %+v, want %+v", listed, want)
	}
	if want := (outcome{stdout: "no sources in .stc/config.yaml\n"}); fetched != want {
		test.Errorf("fetch = %+v, want %+v", fetched, want)
	}
	if want := (outcome{stderr: "stc: no .stc directory in \"" + empty.resolvedRoot() + "\" or its parents: in the project root, start one with stc new stc/init\n", code: 1}); show != want {
		test.Errorf("show = %+v, want %+v", show, want)
	}
}

// The built-in recipes refuse what would leave .stc/ in a state stc refuses: a value or source that
// config.yaml cannot have, a template of a recipe without recipe.yaml, an anchor or path stc cannot use.
func TestStc_Builtin_RefusesBrokenStcFiles(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "value twice", args: []string{"stc/value", "key=owner", "value=B"},
			want: `stc: as this run would write it, .stc/config.yaml:6: mapping key "owner" already defined at line 5`,
		},
		{
			name: "value key invalid", args: []string{"stc/value", "key=Owner", "value=B"},
			want: `stc: stc/value: parameter "key": does not match the pattern [a-z][a-z0-9_]*`,
		},
		{
			name: "source named stc", args: []string{"stc/source", "name=stc", "git=x", "ref=y"},
			want: `stc: as this run would write it, .stc/config.yaml: source "stc" is the name of the recipes built into stc: choose another name`,
		},
		{
			name: "source git as an option", args: []string{"stc/source", "name=e", "git=--upload-pack=x", "ref=y"},
			want: `stc: stc/source: parameter "git": does not match the pattern [^-].*`,
		},
		{
			name: "template of no recipe", args: []string{"stc/template", "recipe=norecipe", "file=x.txt"},
			want: `stc: stc/template template ".stc/recipes/{{snake .recipe}}/{{.file}}.tmpl.tmpl" gives ".stc/recipes/norecipe/x.txt.tmpl" in .stc/recipes/norecipe, which has no recipe.yaml: start the recipe with stc new stc/recipe name=norecipe`,
		},
		{
			name: "anchor invalid", args: []string{"stc/insert", "recipe=k", "file=a.go", "anchor=9bad"},
			want: `stc: stc/insert: parameter "anchor": does not match the pattern [A-Za-z][A-Za-z0-9_-]*`,
		},
		{
			name: "partial outside partials", args: []string{"stc/partial", "name=../evil"},
			want: `stc: stc/partial: parameter "name": does not match the pattern [^/.][^/]*(/[^/.][^/]*)*`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"}))
			fixture.run("new", "stc/config")
			fixture.run("new", "stc/value", "key=owner", "value=A")
			config := fixture.read(".stc/config.yaml")
			before := fixture.snapshot()

			// Act
			result := fixture.run(append([]string{"new"}, testCase.args...)...)

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
			if got := fixture.read(".stc/config.yaml"); got != config {
				test.Errorf("config.yaml = %q, want it unchanged", got)
			}
		})
	}
}
