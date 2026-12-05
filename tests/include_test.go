package stc_test

// Tests of include: a recipe applies other recipes where at says, once per item of each, when if
// gives true, with the parameters with gives; the whole tree is one plan.

import (
	"strings"
	"testing"
	"testing/fstest"
)

// moduleProject is a project whose module recipe includes a domain per item of domains, and a store
// for postgres; each domain registers itself in the module file the same run creates.
func moduleProject() fstest.MapFS {
	files := withRecipe(fstest.MapFS{}, "module", `params:
  name:
    type: words
  db:
    choices: [postgres, none]
    default: none
  domains:
    type: list
    default: ""
include:
  - recipe: domain
    at: internal/{{snake .name}}
    each: domains
    with:
      name: "{{.item}}"
      position: "{{.index}}"
  - recipe: store
    if: '{{eq .db "postgres"}}'
    at: internal/{{snake .name}}
    with:
      name: "{{.name}}"
next: Register {{Camel .name}}.
`, map[string]string{
		"internal/{{snake .name}}/module.go.tmpl": "package {{snake .name}}\n\nvar Domains = []string{\n\t// stc:domains\n}\n",
	})
	withRecipe(files, "domain", `params:
  name:
    type: words
  position: {}
next: Fill {{Camel .name}}.
`, map[string]string{
		"{{snake .name}}/entity.go.tmpl": "package {{snake .name}}\n\n// {{Camel .name}} is domain {{.position}}.\ntype {{Camel .name}} struct{}\n",
		"module.go@domains.tmpl":         `"{{snake .name}}",` + "\n",
	})
	return withRecipe(files, "store", "params:\n  name: {}\n", map[string]string{"store.go.tmpl": "package {{snake .name}}\n"})
}

// Success: the module's own templates, then each include in order; inserts go into the file the
// same run creates; next texts print under their place in the tree.
func TestStc_Include_AppliesTreeInOneRun(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())

	// Act
	result := fixture.run("new", "module", "name=billing", "db=postgres", "domains=invoice, payment")

	// Assert
	want := outcome{stdout: `created internal/billing/invoice/entity.go
created internal/billing/module.go
created internal/billing/payment/entity.go
created internal/billing/store.go

module:
  Register Billing.

module > domain (1 of 2):
  Fill Invoice.

module > domain (2 of 2):
  Fill Payment.
`}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	wantModule := "package billing\n\nvar Domains = []string{\n\t\"invoice\",\n\t\"payment\",\n\t// stc:domains\n}\n"
	if got := fixture.read("internal/billing/module.go"); got != wantModule {
		test.Errorf("module.go = %q, want %q", got, wantModule)
	}
	if got := fixture.read("internal/billing/payment/entity.go"); !strings.Contains(got, "is domain 2.") {
		test.Errorf("payment/entity.go = %q, want index 2 in it", got)
	}
}

// if false leaves the include out; an empty list for each applies it to nothing.
func TestStc_Include_IfFalseAndEmptyEach_ApplyNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())

	// Act
	result := fixture.run("new", "module", "name=audit")

	// Assert
	if want := (outcome{stdout: "created internal/audit/module.go\n\nmodule:\n  Register Audit.\n"}); result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// The included recipe is a recipe of its own: applied alone with -at, it inserts into the module file
// on disk.
func TestStc_Include_IncludedRecipeAppliedAlone(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())
	if result := fixture.run("new", "module", "name=billing", "domains=invoice"); result.code != 0 {
		test.Fatalf("new module = %+v", result)
	}

	// Act
	result := fixture.runIn("internal", "new", "domain", "-at", "billing", "name=refund", "position=9")

	// Assert
	want := outcome{stdout: "updated internal/billing/module.go\ncreated internal/billing/refund/entity.go\n\ndomain:\n  Fill Refund.\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got := fixture.read("internal/billing/module.go"); !strings.Contains(got, "\"invoice\",\n\t\"refund\",\n\t// stc:domains") {
		test.Errorf("module.go = %q, want refund after invoice", got)
	}
}

// -dry-run prints the tree of the plan and writes nothing; -json gives the same as data.
func TestStc_Include_DryRun_PrintsTreeWritesNothing(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())
	before := fixture.snapshot()

	// Act
	text := fixture.run("new", "module", "-dry-run", "name=billing", "db=postgres", "domains=invoice,payment")
	data := fixture.run("new", "module", "-dry-run", "-json", "name=billing", "domains=invoice")

	// Assert
	want := outcome{stdout: `module
  create internal/billing/module.go
  domain (1 of 2)
    create internal/billing/invoice/entity.go
    update internal/billing/module.go
  domain (2 of 2)
    create internal/billing/payment/entity.go
    update internal/billing/module.go
  store
    create internal/billing/store.go
`}
	if text != want {
		test.Errorf("dry run = %+v, want %+v", text, want)
	}
	wantJSON := `{
  "plan": {
    "recipe": "module",
    "at": ".",
    "create": [
      "internal/billing/module.go"
    ],
    "update": [],
    "after": [],
    "next": "Register Billing.",
    "include": [
      {
        "recipe": "domain (1 of 1)",
        "at": "internal/billing",
        "create": [
          "internal/billing/invoice/entity.go"
        ],
        "update": [
          "internal/billing/module.go"
        ],
        "after": [],
        "next": "Fill Invoice.",
        "include": []
      }
    ]
  }
}
`
	if data != (outcome{stdout: wantJSON}) {
		test.Errorf("dry run -json = %+v, want %+v", data, outcome{stdout: wantJSON})
	}
	fixture.assertUnchanged(before)
}

// -json gives the result, or the refusals, as data on stdout.
func TestStc_New_JSON_GivesResultOrRefusals(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, moduleProject())

	// Act
	refused := fixture.run("new", "module", "-json", "db=mysql")
	created := fixture.run("new", "module", "-json", "name=audit")

	// Assert
	wantRefused := `{
  "refusals": [
    "stc: module: parameter \"name\" is required: add name=<value>",
    "stc: module: parameter \"db\": the value is not one of postgres, none"
  ]
}
`
	if refused != (outcome{stdout: wantRefused, code: 1}) {
		test.Errorf("refused = %+v, want %+v", refused, outcome{stdout: wantRefused, code: 1})
	}
	wantCreated := `{
  "created": [
    "internal/audit/module.go"
  ],
  "next": [
    {
      "recipe": "module",
      "text": "Register Audit."
    }
  ],
  "ran": [],
  "updated": []
}
`
	if created != (outcome{stdout: wantCreated}) {
		test.Errorf("created = %+v, want %+v", created, outcome{stdout: wantCreated})
	}
}

// Each refusal of the tree, literally, naming where in the tree it happened; nothing is written,
// not even by the parts of the tree that had no refusal.
func TestStc_Include_Refusal_NamesPlaceInTree(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name  string
		files fstest.MapFS
		args  []string
		want  string
	}{
		{
			name: "included recipe refuses a value", files: moduleProject(),
			args: []string{"new", "module", "name=billing", "domains=invoice,open appeal"},
			want: `stc: module > domain (2 of 2): parameter "name": the value is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal`,
		},
		{
			name:  "included recipe misses a parameter",
			files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n", nil), "b", nameParam, map[string]string{"b.txt.tmpl": "b"}),
			args:  []string{"new", "a"},
			want:  `stc: a > b: parameter "name" is required: add it to with of the include in recipe "a"`,
		},
		{
			name:  "included recipe does not exist",
			files: withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: zz\n", nil),
			args:  []string{"new", "a"},
			want:  `stc: a: include 1: recipe "zz" does not exist; recipes: a`,
		},
		{
			name:  "recipe includes itself",
			files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n", nil), "b", "include:\n  - recipe: a\n", nil),
			args:  []string{"new", "a"},
			want:  `stc: a > b: recipe "a" includes itself: a > b > a`,
		},
		{
			name:  "if gives neither true nor false",
			files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n    if: maybe\n", nil), "b", "description: b\n", map[string]string{"b.txt.tmpl": "b"}),
			args:  []string{"new", "a"},
			want:  `stc: a: include 1: if gives neither true nor false`,
		},
		{
			name:  "at outside",
			files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n    at: ../x\n", nil), "b", "description: b\n", map[string]string{"b.txt.tmpl": "b"}),
			args:  []string{"new", "a"},
			want:  `stc: a: include 1: at gives a path outside the project: a path is relative to where the recipe is applied, or from the project root after /, without .. and empty parts`,
		},
		{
			name: "two recipes give one file", files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n", map[string]string{"x.txt.tmpl": "a"}), "b", "description: b\n", map[string]string{"x.txt.tmpl": "b"}),
			args: []string{"new", "a"},
			want: `stc: a > b: template "x.txt.tmpl" gives the file "x.txt", which a template "x.txt.tmpl" gives too: fix the template paths`,
		},
		{
			name:  "insert before the file is created",
			files: withRecipe(withRecipe(fstest.MapFS{}, "a", "include:\n  - recipe: b\n", map[string]string{"x.txt@m.tmpl": "a"}), "b", "description: b\n", map[string]string{"x.txt.tmpl": "stc:m\n"}),
			args:  []string{"new", "a"},
			want:  `stc: a: template "x.txt@m.tmpl" inserts into "x.txt", which does not exist and is not created before it: create the file first or fix the template path`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, testCase.files)
			before := fixture.snapshot()

			// Act
			result := fixture.run(testCase.args...)

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertUnchanged(before)
		})
	}
}

// A next text that several recipes of the tree give prints once, under the first of them.
func TestStc_Include_SameNextText_PrintsOnce(test *testing.T) {
	test.Parallel()
	// Arrange
	files := withRecipe(fstest.MapFS{}, "top", `params:
  items:
    type: list
include:
  - recipe: part
    each: items
    with:
      name: "{{.item}}"
next: Run make generate.
`, nil)
	withRecipe(files, "part", "params:\n  name: {}\nnext: Run make generate.\n", map[string]string{"{{.name}}.txt.tmpl": "x\n"})
	fixture := newFixture(test, files)

	// Act
	result := fixture.run("new", "top", "items=a, b, c")

	// Assert
	want := outcome{stdout: "created a.txt\ncreated b.txt\ncreated c.txt\n\ntop:\n  Run make generate.\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
}

// at that starts with / is from the project root: a recipe applied deep in the project includes a
// recipe that inserts into a file of the root, and one at a directory under the root.
func TestStc_Include_AtFromRoot_WritesUnderRoot(test *testing.T) {
	test.Parallel()
	// Arrange
	files := withRecipe(fstest.MapFS{}, "handler", `params:
  name: {}
include:
  - recipe: rule
    at: /
    with:
      name: "{{.name}}"
  - recipe: doc
    at: /docs/{{.name}}
`, map[string]string{"{{.name}}.txt.tmpl": "handler\n"})
	withRecipe(files, "rule", "params:\n  name: {}\n", map[string]string{"lint.yml@rules.tmpl": "- {{.name}}\n"})
	withRecipe(files, "doc", "description: doc\n", map[string]string{"README.md.tmpl": "doc\n"})
	fixture := newFixture(test, files)
	fixture.write("lint.yml", "rules:\n  # stc:rules\n")
	fixture.write("internal/app/.keep", "")

	// Act
	result := fixture.runIn("internal", "new", "handler", "-at", "app", "name=pay")

	// Assert
	want := outcome{stdout: "created docs/pay/README.md\ncreated internal/app/pay.txt\nupdated lint.yml\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if got, want := fixture.read("lint.yml"), "rules:\n  - pay\n  # stc:rules\n"; got != want {
		test.Errorf("lint.yml = %q, want %q", got, want)
	}
}
