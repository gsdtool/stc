package stc_test

// Tests of refusals: a line per reason in stderr, exit code 1, nothing written; the reasons of one
// stage at once, in order; a refused stage stops the next.

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// manifestK is the path of recipe.yaml of the recipe k, as refusals name it.
const manifestK = ".stc/recipes/k/recipe.yaml"

// Each refusal line, literally; {root} stands for the project root.
func TestStc_New_Refusal_PrintsReasonsAndExitsOne(test *testing.T) {
	test.Parallel()
	oneTemplate := func(manifest, templatePath, text string) fstest.MapFS {
		return recipeK(manifest, map[string]string{templatePath: text})
	}
	simple := oneTemplate(nameParam, "a.txt.tmpl", "a")
	cases := []struct {
		name  string
		files fstest.MapFS
		setup func(fixture)
		args  []string
		want  string
	}{
		// The command line.
		{
			name: "unknown command", files: simple, args: []string{"zzz"},
			want: `stc: unknown command "zzz": commands are new, list, show, check, fetch, schema, version and help`,
		},
		{
			name: "no project", files: fstest.MapFS{}, args: []string{"new", "k"},
			want: `stc: no .stc directory in "{root}" or its parents: in the project root, start one with stc new stc/init`,
		},
		{
			name: "no recipe", files: simple, args: []string{"new"},
			want: `stc: no recipe: write stc new <recipe>; recipes: k`,
		},
		{
			name: "values without recipe", files: simple, args: []string{"new", "name=a"},
			want: `stc: no recipe: write stc new <recipe>; recipes: k`,
		},
		{
			name: "argument after --", files: simple, args: []string{"new", "k", "--", "-x"},
			want: `stc: argument "-x" is not key=value: write, for example, name=open_appeal`,
		},
		{
			name: "recipe of a source not named", files: simple, args: []string{"new", "acme/k"},
			want: `stc: recipe "acme/k" is of the source "acme", which .stc/config.yaml does not name: add it with stc new stc/source`,
		},
		{
			name: "built-in recipe that does not exist", files: simple, args: []string{"new", "stc/zz"},
			want: `stc: the source "stc" has no recipe "zz"; its recipes: stc/config, stc/guide, stc/init, stc/insert, stc/partial, stc/recipe, stc/source, stc/template, stc/value`,
		},
		{
			name: "recipe named .", files: simple, args: []string{"new", "."},
			want: `stc: recipe "." does not exist; recipes: k`,
		},
		{
			name: "recipe with a leading /", files: simple, args: []string{"new", "/k"},
			want: `stc: recipe "/k" does not exist; recipes: k`,
		},
		{
			name: "unknown recipe", files: simple, args: []string{"new", "zz"},
			want: `stc: recipe "zz" does not exist; recipes: k`,
		},
		{
			name: "no recipes", files: fstest.MapFS{".stc/recipes": &fstest.MapFile{Mode: fs.ModeDir | 0o755}}, args: []string{"new", "zz"},
			want: `stc: .stc/recipes has no recipes: put a recipe in .stc/recipes/<recipe>/recipe.yaml, or start one with stc new stc/recipe name=<recipe>`,
		},
		{
			name: "recipe without recipe.yaml", files: fstest.MapFS{".stc/recipes/m/a.txt.tmpl": templateFile("a")}, args: []string{"new", "m"},
			want: `stc: recipe "m" has no recipe.yaml: add .stc/recipes/m/recipe.yaml`,
		},
		{
			name: "argument without equals sign", files: simple, args: []string{"new", "k", "open"},
			want: `stc: argument "open" is not key=value: write, for example, name=open_appeal`,
		},
		{
			name: "key in upper case", files: simple, args: []string{"new", "k", "NAME=a"},
			want: `stc: key "NAME" is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _`,
		},
		{
			name: "key twice", files: simple, args: []string{"new", "k", "name=a", "name=b"},
			want: `stc: key "name" is given twice: keep one value`,
		},
		{
			name: "control character in value", files: simple, args: []string{"new", "k", "name=a\tb"},
			want: `stc: value of "name" has a control character or is not UTF-8: remove it`,
		},
		{
			name: "-at outside the project", files: simple, args: []string{"new", "k", "-at", "..", "name=a"},
			want: `stc: -at ".." is outside the project "{root}"`,
		},
		{
			name: "two reasons of the command line at once", files: simple, args: []string{"new", "k", "open", "Name=a"},
			want: `stc: argument "open" is not key=value: write, for example, name=open_appeal` + "\n" +
				`stc: key "Name" is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _`,
		},

		// config.yaml and recipe.yaml.
		{
			name: "config.yaml field unknown", files: withConfig(simple, "value:\n  a: b\n"), args: []string{"new", "k", "name=a"},
			want: `stc: .stc/config.yaml:1: unknown field "value"`,
		},
		{
			name: "config.yaml key invalid", files: withConfig(simple, "values:\n  Org: acme\n"), args: []string{"new", "k", "name=a"},
			want: `stc: .stc/config.yaml: key "Org" is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _`,
		},
		{
			name: "recipe.yaml field misspelt", files: oneTemplate("params:\n  name:\n    defualt: x\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:3: unknown field "defualt"`,
		},
		{
			name: "recipe.yaml fields misspelt, each refused", files: oneTemplate("descripton: d\nparams:\n  name:\n    hlp: x\n    typ: words\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:1: unknown field "descripton"` + "\n" + `stc: ` + manifestK + `:4: unknown field "hlp"` + "\n" + `stc: ` + manifestK + `:5: unknown field "typ"`,
		},
		{
			name: "recipe.yaml text for a parameter", files: oneTemplate("params:\n  name: x\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: expected a mapping, found a single value`,
		},
		{
			name: "recipe.yaml list for mapping", files: oneTemplate("params: [name]\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:1: expected a mapping, found a list`,
		},
		{
			name: "recipe.yaml mapping for text", files: oneTemplate("description:\n  a: b\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: expected a single value, found a mapping`,
		},
		{
			name: "recipe.yaml not YAML", files: oneTemplate("params: [\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:1: did not find expected node content`,
		},
		{
			name: "parameter name invalid", files: oneTemplate("params:\n  Name: {}\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: parameter "Name" is invalid: a name is a lowercase Latin letter followed by lowercase letters, digits and _`,
		},
		{
			name: "parameter name reserved", files: oneTemplate("params:\n  project: {}\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: parameter "project" is reserved: templates already have project, item, index`,
		},
		{
			name: "parameter named at", files: oneTemplate("params:\n  at: {}\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: parameter "at" is reserved: examples give where they are applied with it`,
		},
		{
			name: "pattern invalid", files: oneTemplate("params:\n  name: {pattern: '('}\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: "stc: .stc/recipes/k/recipe.yaml:2: pattern of parameter \"name\" is not a regular expression: missing closing ): `(`",
		},
		{
			name: "pattern of a bool", files: oneTemplate("params:\n  name: {type: bool, pattern: x}\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: .stc/recipes/k/recipe.yaml:2: parameter "name" is bool, which takes no pattern`,
		},
		{
			name: "value does not match the pattern", files: oneTemplate("params:\n  name: {pattern: '[a-z]+'}\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "name=a1"},
			want: `stc: k: parameter "name": does not match the pattern [a-z]+`,
		},
		{
			name: "list item does not match the pattern", files: oneTemplate("params:\n  name: {type: list, pattern: '[a-z]+'}\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "name=a,B"},
			want: `stc: k: parameter "name": does not match the pattern [a-z]+`,
		},
		{
			name: "path with a backslash", files: oneTemplate(nameParam, "{{.name}}.txt.tmpl", "a"), args: []string{"new", "k", `name=a\b`},
			want: `stc: k: template "{{.name}}.txt.tmpl" gives path "a\\b.txt" with \, which Windows takes for a separator: write / between directories`,
		},
		{
			name: "path with ..", files: oneTemplate(nameParam, "{{.name}}.txt.tmpl", "a"), args: []string{"new", "k", "name=a/../b"},
			want: `stc: k: template "{{.name}}.txt.tmpl" gives path "a/../b.txt" outside the place the recipe is applied: a path must be relative, without .. and empty parts`,
		},
		{
			name: "parameter type unknown", files: oneTemplate("params:\n  name:\n    type: int\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:3: parameter "name" has unknown type "int": use string, words, list or bool`,
		},
		{
			name: "choices of a list", files: oneTemplate("params:\n  name:\n    type: list\n    choices: [a]\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:4: parameter "name" is a list and cannot have choices`,
		},
		{
			name: "choice not words", files: oneTemplate("params:\n  name:\n    type: words\n    choices: [a b]\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:4: parameter "name": choice "a b": the value is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal`,
		},
		{
			name: "default not a choice", files: oneTemplate("params:\n  name:\n    choices: [a, b]\n    default: c\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:4: parameter "name": default: the value is not one of a, b`,
		},
		{
			name: "include without recipe", files: oneTemplate("include:\n  - at: x\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:2: include has no recipe: add recipe: <recipe>`,
		},
		{
			name: "each not a list", files: oneTemplate(nameParam+"include:\n  - recipe: k\n    each: name\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:5: each "name" is neither a list parameter, a data, nor a field of a data such as spec.ops: declare a parameter with type: list, or a data`,
		},
		{
			name: "with key invalid", files: oneTemplate("include:\n  - recipe: k\n    with:\n      Name: a\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:4: with key "Name" is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _`,
		},
		{
			name: "at does not parse", files: oneTemplate("include:\n  - recipe: k\n    at: '{{'\n", "a.txt.tmpl", "a"), args: []string{"new", "k"},
			want: `stc: ` + manifestK + `:3: at does not parse: at:1: unclosed action`,
		},

		// Parameters.
		{
			name: "parameter not declared, and the one required missing", files: simple, args: []string{"new", "k", "nmae=a"},
			want: `stc: k: parameter "nmae" is not declared; parameters: name` + "\n" +
				`stc: k: parameter "name" is required: add name=<value>`,
		},
		{
			name: "parameter of a recipe without parameters", files: oneTemplate("description: d\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "a=b"},
			want: `stc: k: parameter "a" is not declared: the recipe has no parameters`,
		},
		{
			name: "value not a choice", files: oneTemplate("params:\n  db:\n    choices: [postgres, none]\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "db=mysql"},
			want: `stc: k: parameter "db": the value is not one of postgres, none`,
		},
		{
			name: "value not words", files: oneTemplate("params:\n  name:\n    type: words\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "name=open appeal"},
			want: `stc: k: parameter "name": the value is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal`,
		},
		{
			name: "value not bool", files: oneTemplate("params:\n  api:\n    type: bool\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "api=yes"},
			want: `stc: k: parameter "api": the value is not true or false`,
		},
		{
			name: "list with an empty item", files: oneTemplate("params:\n  items:\n    type: list\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "items=a,,b"},
			want: `stc: k: parameter "items": the value has an empty item: write items separated by commas, for example a,b`,
		},

		// Templates.
		{
			name: "recipe without templates", files: recipeK(nameParam, nil), args: []string{"new", "k", "name=a"},
			want: `stc: k: recipe has no templates and no includes: add *.tmpl files to .stc/recipes/k`,
		},
		{
			name: "template uses a key without value", files: oneTemplate(nameParam, "a.txt.tmpl", "{{.zzz}}"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" uses "zzz", which is neither a parameter of the recipe nor a value of config.yaml`,
		},
		{
			name: "template uses a project value without value", files: oneTemplate(nameParam, "a.txt.tmpl", "{{.project.org}}"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" uses ".project.org", which config.yaml has no value for: add it with stc new stc/value key=org value=<value>`,
		},
		{
			name: "template uses a field a data does not have", files: oneTemplate("data:\n  info: {file: d.json}\n", "a.txt.tmpl", "{{.info.nokey}}"), args: []string{"new", "k"},
			setup: func(fixture fixture) { fixture.write("d.json", `{"a": 1}`) },
			want:  `stc: k: template "a.txt.tmpl" uses ".info.nokey", but ".info" has no "nokey"`,
		},
		{
			name: "template uses a function stc does not have", files: oneTemplate(nameParam, "a.txt.tmpl", "{{Snake .name}}"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" does not parse: a.txt.tmpl:1: function "Snake" not defined; the functions of stc are words, snake, Camel, camel, base, join and fail, beside those of text/template`,
		},
		{
			name: "template with ${{ of its own", files: oneTemplate(nameParam, "a.yml.tmpl", "run: ${{ secrets.X }}"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.yml.tmpl" does not parse: a.yml.tmpl:1: function "secrets" not defined; for text with ${{ of its own, set delims: ["[[", "]]"] in recipe.yaml`,
		},
		{
			name: "template does not parse", files: oneTemplate(nameParam, "a.txt.tmpl", "{{"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" does not parse: a.txt.tmpl:1: unclosed action`,
		},
		{
			name: "template fails", files: oneTemplate(nameParam, "a.txt.tmpl", `{{if eq .name "main"}}{{fail "name main is taken by the entry point"}}{{end}}`), args: []string{"new", "k", "name=main"},
			want: `stc: k: template "a.txt.tmpl": name main is taken by the entry point`,
		},
		{
			name: "path of a template fails", files: oneTemplate(nameParam, `{{if eq .name "x"}}{{fail "no x"}}{{end}}a.txt.tmpl`, "a"), args: []string{"new", "k", "name=x"},
			want: `stc: k: template "{{if eq .name \"x\"}}{{fail \"no x\"}}{{end}}a.txt.tmpl": no x`,
		},
		{
			name: "include if fails", files: withRecipe(oneTemplate(nameParam, "a.txt.tmpl", "a"), "top", "include:\n  - recipe: k\n    if: '{{fail \"top cannot include k\"}}'\n", nil), args: []string{"new", "top"},
			want: `stc: top: include 1 if: top cannot include k`,
		},
		{
			name: "template fails at an index", files: oneTemplate("params:\n  ops:\n    type: list\n", "a.txt.tmpl", "{{index .ops 3}}"), args: []string{"new", "k", "ops=a"},
			want: `stc: k: template "a.txt.tmpl" failed at line 1, {{index .ops 3}}: index out of range: 3`,
		},
		{
			name: "template takes a field of a string", files: oneTemplate(nameParam, "a.txt.tmpl", "a\n{{.name.x}}"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" failed at line 2, {{.name.x}}: .name is not a mapping, so it has no field "x"`,
		},
		{
			name: "template takes a field of null", files: func() fstest.MapFS {
				files := oneTemplate("data:\n  spec:\n    file: spec.yaml\n", "a.txt.tmpl", "{{.spec.owner.name}}")
				files["spec.yaml"] = templateFile("owner: null\n")
				return files
			}(), args: []string{"new", "k"},
			want: `stc: k: template "a.txt.tmpl" failed at line 1, {{.spec.owner.name}}: .spec.owner is empty, so it has no field "name"`,
		},
		{
			name: "partial fails", files: func() fstest.MapFS {
				files := oneTemplate(nameParam, "a.txt.tmpl", `{{template "go/p" .}}`)
				files[".stc/partials/go/p.tmpl"] = templateFile("{{eq .name 1}}")
				return files
			}(), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" failed at partial "go/p", line 1, {{eq .name 1}}: incompatible types for comparison: string and int`,
		},
		{
			name: "next uses a key without value", files: oneTemplate(nameParam+"next: '{{.zzz}}'\n", "a.txt.tmpl", "a"), args: []string{"new", "k", "name=a"},
			want: `stc: k: next uses "zzz", which is neither a parameter of the recipe nor a value of config.yaml`,
		},
		{
			name: "string value not words in a template", files: oneTemplate(nameParam, "a.txt.tmpl", "{{snake .name}}"), args: []string{"new", "k", "name=open appeal"},
			want: `stc: k: template "a.txt.tmpl": value of "name" is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal`,
		},
		{
			name: "path outside", files: oneTemplate(nameParam, "{{.name}}/a.txt.tmpl", "a"), args: []string{"new", "k", "name=../x"},
			want: `stc: k: template "{{.name}}/a.txt.tmpl" gives path "../x/a.txt" outside the place the recipe is applied: a path must be relative, without .. and empty parts`,
		},
		{
			name: "path with empty element", files: oneTemplate(nameParam, "d/{{.name}}/a.txt.tmpl", "a"), args: []string{"new", "k", "name="},
			want: `stc: k: template "d/{{.name}}/a.txt.tmpl" gives path "d//a.txt" outside the place the recipe is applied: a path must be relative, without .. and empty parts`,
		},
		{
			name:  "two templates give one path",
			files: recipeK(nameParam, map[string]string{"a.txt.tmpl": "a", "{{.name}}.txt.tmpl": "b"}), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "{{.name}}.txt.tmpl" gives the file "a.txt", which k template "a.txt.tmpl" gives too: fix the template paths`,
		},
		{
			name: "file exists", files: simple, setup: func(fixture fixture) { fixture.write("a.txt", "mine") }, args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.txt.tmpl" gives "a.txt", which already exists: stc does not overwrite files; choose another value or remove the file yourself`,
		},
		{
			name: "Go without a package clause", files: oneTemplate(nameParam, "a.go.tmpl", "// only a comment\n"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.go.tmpl" gives invalid Go in "a.go": 1:19: expected 'package', found 'EOF'`,
		},
		{
			name: "invalid Go with two errors", files: oneTemplate(nameParam, "a.go.tmpl", "package p\nfunc f() { ) }\nfunc g() { ) }\n"), args: []string{"new", "k", "name=a"},
			want: `stc: k: template "a.go.tmpl" gives invalid Go in "a.go": 2:12: expected statement, found ')'`,
		},
		{
			name:  "two reasons of the template stage in order, next first",
			files: recipeK(nameParam+"next: '{{.third}}'\n", map[string]string{"b/a.txt.tmpl": "{{.first}}", "a.txt.tmpl": "{{.second}}"}), args: []string{"new", "k", "name=a"},
			want: `stc: k: next uses "third", which is neither a parameter of the recipe nor a value of config.yaml` + "\n" +
				`stc: k: template "a.txt.tmpl" uses "second", which is neither a parameter of the recipe nor a value of config.yaml` + "\n" +
				`stc: k: template "b/a.txt.tmpl" uses "first", which is neither a parameter of the recipe nor a value of config.yaml`,
		},
		{
			name: "refused parameters stop the template stage", files: oneTemplate(nameParam, "a.txt.tmpl", "{{.zzz}}"), args: []string{"new", "k"},
			want: `stc: k: parameter "name" is required: add name=<value>`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, testCase.files)
			if testCase.setup != nil {
				testCase.setup(fixture)
			}
			before := fixture.snapshot()
			root, err := filepath.EvalSymlinks(fixture.root)
			if err != nil {
				test.Fatal(err)
			}

			// Act
			result := fixture.run(testCase.args...)

			// Assert
			want := outcome{stderr: strings.ReplaceAll(testCase.want, "{root}", root) + "\n", code: 1}
			if result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// withConfig adds config.yaml with text to files and gives files.
func withConfig(files fstest.MapFS, text string) fstest.MapFS {
	result := fstest.MapFS{".stc/config.yaml": templateFile(text)}
	for filePath, file := range files {
		result[filePath] = file
	}
	return result
}

// A wrong flag is printed by the flag package with the usage after it; stc without a command
// prints the usage; both to stderr with exit code 1.
func TestStc_Run_WrongFlagOrNoCommand_PrintsUsage(test *testing.T) {
	test.Parallel()
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"}))
	for _, check := range []struct {
		args   []string
		prefix string
	}{
		{[]string{"new", "-zzz"}, "flag provided but not defined: -zzz\nstc: stc help gives the commands and their flags\n"},
		{[]string{"new", "k", "-at"}, "flag needs an argument: -at\nstc: stc help gives the commands and their flags\n"},
		{nil, "usage: stc <command> [arguments]\n"},
	} {
		result := fixture.run(check.args...)
		if !strings.HasPrefix(result.stderr, check.prefix) || result.stdout != "" || result.code != 1 {
			test.Errorf("stc %v = %+v, want stderr starting %q and exit code 1", check.args, result, check.prefix)
		}
	}
}

// A template that cannot be read is a refusal with the OS error.
func TestStc_New_TemplateUnreadable_RefusesWithOSError(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("a symbolic link needs a privilege on windows")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"}))
	if err := os.Symlink("none", filepath.Join(fixture.root, ".stc", "recipes", "k", "b.txt.tmpl")); err != nil {
		test.Fatal(err)
	}
	before := fixture.snapshot()

	// Act
	result := fixture.run("new", "k", "name=a")

	// Assert
	wantPrefix := `stc: k: template "b.txt.tmpl" cannot be read: open `
	if !strings.HasPrefix(result.stderr, wantPrefix) || !strings.HasSuffix(result.stderr, "b.txt.tmpl: no such file or directory\n") || result.code != 1 {
		test.Errorf("run = %+v, want one line %q<path>: no such file or directory", result, wantPrefix)
	}
	fixture.assertUnchanged(before)
}
