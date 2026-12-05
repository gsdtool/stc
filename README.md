# stc

stc, the Standard Template Construct, keeps the standard of a project as recipes, and applies one
with a single command, in any language. A recipe declares its parameters, chooses its files from
them, inserts into the files it must register in, and builds on other recipes, so every
part of the standard has one source.

```console
$ stc new module name=billing db=postgres domains=invoice,payment
created internal/billing/invoice/entity.go
created internal/billing/module.go
created internal/billing/payment/entity.go
created internal/billing/store.go

module:
  Register Billing in cmd/server/main.go.
```

stc is safe to run on code written by hand:

- it never overwrites a file, and inserts only at a marker you put in the file;
- it checks everything first, the whole tree of recipes, so a refused run changes nothing on disk;
- a run that writes `.stc/` itself — `config.yaml`, a `recipe.yaml`, a template — is refused when stc
  would then refuse what it wrote, so no run leaves the project in a state that stops the next;
- a failed write undoes the changes of the run;
- it reads and writes only inside the project: a symbolic link that leads out of it is a refusal.

stc knows nothing about the project that calls it: every path, name and recipe comes from the
project's `.stc/` directory and the command line.

## Install

stc needs Go 1.26 or newer:

```sh
go install github.com/gsdtool/stc@latest    # into $(go env GOBIN) or $(go env GOPATH)/bin
```

In scripts and CI, pin a release, such as `go install github.com/gsdtool/stc@v0.1.0`; `stc version`
prints the version a binary was built from. Releases are the tags of the repository.

or from a clone of the repository:

```sh
go install .                # the same, from the working tree
go build -o <dir>/stc .     # or a binary where you want it
```

## A project

Start one with the built-in recipes, in the project root:

```sh
stc new stc/init
stc new stc/recipe name=handler file='internal/handlers/{{snake .name}}.go'
```

They are described under [Built-in recipes](#built-in-recipes). What they write is plain files, the
same as written by hand:

```text
shop/
  .stc/
    config.yaml                 optional: project-wide values
    partials/                   optional: templates every recipe can use
      go/header.tmpl
    recipes/
      module/
        recipe.yaml             what the recipe takes and does
        internal/{{snake .name}}/module.go.tmpl
      domain/
        recipe.yaml
        {{snake .name}}/entity.go.tmpl
        module.go@domains.tmpl
```

stc finds the project by walking up from the current directory to the first directory with
`.stc/`. Output paths are relative to the project root, wherever stc runs, so the same command
gives the same files from any subdirectory. A recipe is a directory of `.stc/recipes/` with a
`recipe.yaml`; every `*.tmpl` under it is a template.

`config.yaml` holds values every template sees as `{{.project.<key>}}`:

```yaml
values:
  module_path: github.com/acme/shop
```

[`examples/`](examples/) has two projects ready to try: `greeter`, the basics in two recipes, and
`shop`, an HTTP service whose modules, entities and routes come from recipes that use includes,
data from schema files, partials and after commands.

## Commands

```text
stc new <recipe> [-at <dir>] [-values <file>] [-dry-run [-diff]] [-no-run] [-json] [key=value ...]
stc list [-json]
stc show <recipe> [-json]
stc check [-update] [-no-run]
stc fetch [-update]
stc schema [recipe|config]
stc version | stc help
```

- `new` applies a recipe at the project root, or at `-at <dir>`, resolved from the current
  directory. Keys are lower case, `[a-z][a-z0-9_]*`, the same on the command line, in `recipe.yaml`
  and in templates: `name=billing` is `{{.name}}`. A key the recipe does not declare is a refusal.
- `-values <file>` reads parameters from a JSON or YAML mapping, or from stdin with `-values -`:
  numbers and booleans as text, lists as lists. A key given both there and on the command line is
  a refusal.
- `-dry-run` plans everything and prints the plan as a tree of recipes with the files each creates
  and updates and the commands it runs after; nothing is written. With `-diff` it then prints a
  unified diff of every file in path order — a created file from `/dev/null`, an updated one with
  three lines of context — so the exact text can be read before anything is written; with `-json`
  the diffs are under `"diff"`, by path. `-diff` without `-dry-run` is a refusal.
- `-no-run` writes the files and skips the `after` commands, listing them.
- `-json` prints the result, the plan or the refusals as one JSON document on stdout; after a
  failed `after` command it has `error`, the command that `failed` and those `not_run`.
- `list` lists the recipes, the built-in `stc/` recipes last. A recipe that cannot be read is a refusal
  after the list (exit 1), and a source that is not fetched is told on stderr; `show` prints a recipe's parameters, includes, the commands it runs and its
  examples.
- `check` checks every recipe — `recipe.yaml`, templates that parse, includes of recipes that exist, no
  cycles — and plans each example against the project as it is, writing nothing. An example with
  expected output is compared with it; see [Expected output](#expected-output).
- `fetch` fetches the sources of `config.yaml` and pins them in `.stc/sources.lock`; see
  [Sources](#sources).
- `schema` prints the JSON Schema of `recipe.yaml` or `config.yaml`, for editors and validators.

## recipe.yaml

```yaml
description: A domain module with its domains and wiring

params:
  name:
    help: module name, e.g. billing
    type: words
  db:
    help: storage of the module
    choices: [postgres, none]
    default: none
  domains:
    help: domains to create with the module, comma-separated
    type: list
    default: ""

include:
  - recipe: domain
    at: internal/{{snake .name}}
    each: domains
    with:
      name: "{{.item}}"
  - recipe: store
    if: '{{eq .db "postgres"}}'
    at: internal/{{snake .name}}
    with:
      name: "{{.name}}"

next: |
  Register {{Camel .name}} in cmd/server/main.go.

examples:
  - name: billing
    db: postgres
    domains: invoice,payment
  - name: audit
```

Unknown fields are refusals, with the file and line.

### params

| Field | Meaning |
|---|---|
| `help` | one line shown by `stc show` |
| `type` | `string` (default): any text without control characters; `words`: words of Latin letters and digits, as for `snake` and `Camel`; `list`: comma-separated items, trimmed and not empty, a list in templates (`{{range .domains}}`); `bool`: `true` or `false`, a boolean in templates |
| `choices` | the allowed values of a `string` or `words` parameter |
| `pattern` | a regular expression ([RE2](https://github.com/google/re2/wiki/Syntax)) the whole value matches, or each item of a `list`; not for `bool`. A value that does not match is a refusal that names the pattern, not the value |
| `default` | the value when the parameter is not given; a parameter without a default is required |

`project`, `item`, `index` and `at` are not parameter names: templates and examples use them.

### data

Values read when the recipe is applied, for its templates and its include fields — from a schema, an
API, a database, another tool:

```yaml
data:
  schema:
    run: [./scripts/schema.sh, "{{.name}}"]
    timeout: 30s
  fields:
    file: schemas/{{snake .name}}.yaml
```

| Field | Meaning |
|---|---|
| `run` | templates: a command and its arguments. It runs in the project root, with `STC_PROJECT` (the project root) and `STC_AT` (where the recipe is applied) in its environment; a command with a `/` is from the project root, any other from `PATH`. Its output must be JSON or YAML. |
| `file` | template: a JSON or YAML file, from the project root |
| `timeout` | how long the command may run, `1m` by default |

A data is `{{.<name>}}` — `{{range .fields}}{{.name}} {{.type}}{{end}}` — and `each` of an include
can go over a data that is a list, with each item as `{{.item}}`. Data are read in order, after the
parameters, so a data's `run` and `file` can use the parameters and the data before it. A data
command only reads: it runs in `-dry-run` and `stc check` too. A command that fails, runs too long
or prints no JSON or YAML is a refusal with the first line of its stderr.

### include

Recipes applied with this one, after its own templates, in order.

| Field | Meaning |
|---|---|
| `recipe` | the included recipe |
| `at` | template: where it is applied, relative to where this recipe is applied; `.` by default. A path that starts with `/` is from the project root: `at: /` lets a recipe applied deep in the project insert into a file of the root |
| `with` | templates: the parameters the included recipe gets; nothing else is passed down but `.project` |
| `each` | a `list` parameter, a data that is a list, or a list field of a data (`spec.ops`): the include is applied once per item, with `{{.item}}` and `{{.index}}` (from 1) in `at`, `with` and `if` |
| `if` | template: the include is applied when it gives `true`, left out when `false` |

The included recipe checks its parameters as on the command line: its `params` are its contract,
whoever calls it. A recipe that includes itself, directly or through others, is a refusal. An
included recipe can be applied alone too: `stc new domain -at internal/billing name=refund`.

### after

Commands run after the files are written — `go mod tidy`, `npm install`, a code generator:

```yaml
after:
  - run: [go, mod, tidy]
  - run: [npm, install]
    dir: web
    timeout: 5m
```

| Field | Meaning |
|---|---|
| `run` | templates: the command and its arguments; a command with a `/` is from the project root, any other from `PATH` |
| `dir` | template: the directory it runs in, relative to where the recipe is applied, which is the default |
| `timeout` | how long it may run, `10m` by default |

The commands of the whole tree run in plan order, each once: the same command in the same
directory, from every domain of a module, runs one time. stc prints `run <command>` before each;
the command's output goes to stderr, with `STC_PROJECT` and `STC_AT` in its environment. When a
command fails, the files stay, the commands after it do not run, and stc exits 3 naming both.

### next and examples

`next` is a template printed after a successful run, under the place of its recipe in the tree.
A text that several recipes of the tree give, such as a recipe included for each item, prints once,
under the first of them.
`examples` are parameter sets that `stc check` plans and `stc show` prints as commands; `at:` in an
example says where it is applied.

### Expected output

`stc check -update` writes what each example gives to `.stc/expected/<recipe>/<n>/`, `n` counting
the examples from 1: each file it creates, at its path from the project root, and for each
existing file it inserts into, `<path>@<anchor>` with the text inserted there. Commit the
directory; from then on `stc check` compares every example with it, so a change to a template
shows as a diff before anyone applies the recipe:

```text
stc: http example 1: gives "internal/billing/http.go" other than .stc/expected/http/1/internal/billing/http.go: if the change is meant, run stc check -update
  --- .stc/expected/http/1/internal/billing/http.go
  +++ internal/billing/http.go
  @@ -4,7 +4,7 @@
  -// Mount registers the routes of the billing module.
  +// Mount adds the routes of the billing module.
```

An insert keeps only its text, so the expected output stays the same as the file it goes into
grows. A file the example no longer gives, a new one, and a directory of `.stc/expected/` that is
no example are refusals too. `-update` replaces the whole of `.stc/expected/`, and writes nothing
when an example is refused. Examples without a directory are only planned.

### Check commands

A plan says what a recipe writes, not that it works. `check` in config.yaml names commands that must
pass with every example applied:

```yaml
check:
  - run: [go, build, ./...]
  - run: [go, vet, ./...]
    timeout: 5m   # 10m by default
```

For each example, `stc check` copies the project, without `.git`, beside it (or into the
temporary directory when its parent cannot take it, so a relative path out of the project, such
as a `replace` in `go.mod`, leads where it does), writes the example there, runs its `after`
commands and then the check commands from the root of the copy, and removes the copy. A command
that fails prints its output and is a refusal of the example:

```text
stc: http example 1: with the example applied in a copy of the project, go build ./... failed: exit status 1
```

The commands run only when every example plans and matches its expected output, not with
`-update`, and not with `-no-run`.

## Templates

Every `*.tmpl` file of a recipe is a Go [`text/template`](https://pkg.go.dev/text/template), and so
is its path relative to the recipe directory, without `.tmpl`. Paths are relative to where the recipe
is applied, so a recipe does not know whether it runs alone or inside another. An output path must
be relative, without `..` and empty parts. A template that uses a value no parameter or project
value gives is a refusal.

A template whose path gives an empty file name is left out, so a file can depend on a parameter:
`{{if eq .db "postgres"}}store.go{{end}}.tmpl`.

Every template has the partials of `.stc/partials/` by name, their path without `.tmpl`:
`{{template "go/header" .}}` executes `.stc/partials/go/header.tmpl` with the values of the
template that calls it. A partial that does not parse is a refusal of every run.

For files that have `{{` of their own — GitHub Actions, Helm charts, Vue, Go templates — a recipe
can give other delimiters for the text of its templates:

```yaml
delims: ["[[", "]]"]
```

Then `[[.name]]` is a value and `${{ secrets.TOKEN }}` is text. Template paths, the fields of
recipe.yaml and the partials keep `{{` and `}}`; a partial is called as `[[template "go/header" .]]`.

### Creating files

A template named `<path>.tmpl` creates the file `<path>`. A file that already exists is a refusal,
and two templates, of any recipes in the tree, must not give the same file. A created `.go` file must
parse as Go and is written in `go/format` form.

### Inserting into files

A template named `<path>@<anchor>.tmpl` inserts its text into the file `<path>`, just above the one
line that has the marker `stc:<anchor>`. The marker can be in any comment syntax:

```go
var Domains = []string{
	"invoice",
	// stc:domains
}
```

- The file is one that exists, or one a template before it in the same run creates: a module can
  create `module.go` with the marker, and each of its domains insert into it.
- The marker stays below everything inserted at it, so each insert lands after the previous one.
- Write the text without the marker's indentation: every line that is not blank gets it. The lines
  end as the marker line does, LF or CRLF.
- A text that is blank, as from `{{if}}` that is false, inserts nothing.
- An anchor is a Latin letter followed by letters, digits, `_` and `-`. A name with `@` that is not
  followed by an anchor, such as `user@host.txt.tmpl`, creates a file.
- A `.go` file that was in `go/format` form is formatted again; one that was not keeps its
  formatting, with only the new lines added. The result must parse as Go.
- The file keeps its permissions; it is replaced at once, so it is never left half-written.

The run is refused when the file does not exist and is not created before, is not a regular file,
has no line or more than one line with the marker, when the text contains the marker itself, or
when the file already has the text as whole lines — so a repeated run does not insert twice.

For text where each line stands alone, such as imports or entries of a list that several recipes add
to, set the anchor to `lines` in recipe.yaml:

```yaml
inserts:
  imports: lines   # block, the default, inserts the text as one block
```

Each line that is not blank is then inserted only when the file does not have it yet, compared
without the spaces around it, and once in a run; when the file has every line, the template inserts
nothing and the run goes on.

### Template functions

| Function | Gives | Example |
|---|---|---|
| `words` | the words of the value in lower case, joined by spaces | `OpenAppeal` → `open appeal` |
| `snake` | the words in lower case, joined by `_` | `open-appeal` → `open_appeal` |
| `Camel` | the words capitalized, common Go initialisms in upper case | `action_call_id` → `ActionCallID` |
| `camel` | as `Camel`, but the first word in lower case | `action_call_id` → `actionCallID` |
| `base` | the last element of a `/` path | `domain/journal` → `journal` |
| `join` | the items of a list joined by a separator | `{{join .domains ","}}` → `invoice,payment` |
| `fail` | nothing: the run is refused with the text | `{{if eq .name "main"}}{{fail "main is the entry point"}}{{end}}` |

`fail` lets a recipe refuse values its parameters cannot express: in a template, its path, or a field
of recipe.yaml, it stops the run with `stc: <recipes>: <where>: <text>`, before any file is written.

`words`, `snake`, `Camel` and `camel` split a value on `_`, `-` and at a lower case letter or digit
followed by an upper case one; a run of capitals before a capital with a lower case letter is a
word of its own (`HTTPServer` → `http`, `server`). Only Latin letters and digits are allowed, and
the first word starts with a letter; any other value is a refusal.

## Built-in recipes

stc has recipes of its own, `stc/<recipe>`, that write `.stc/` itself, so a project needs no files to
start from. They work in a directory without `.stc/` too: there they write into the current
directory, which their files make a project. Like every recipe, they create only new files and insert
only at markers, and `-dry-run -diff` shows what they write.

| Recipe | Parameters | Writes |
|---|---|---|
| `stc/init` | none | `stc/config` and `stc/guide` |
| `stc/guide` | none | `.stc/AGENTS.md`, how to work with stc in the project, and `.stc/CLAUDE.md`, which imports it with `@AGENTS.md` |
| `stc/recipe` | `name`, `file` (default `{{snake .name}}.txt`) | `.stc/recipes/<name>/recipe.yaml` with a `name` parameter and an example, and the template `<file>.tmpl` |
| `stc/template` | `recipe`, `file` | `.stc/recipes/<recipe>/<file>.tmpl`, one more file of the recipe |
| `stc/insert` | `recipe`, `file`, `anchor` | `.stc/recipes/<recipe>/<file>@<anchor>.tmpl`; the file needs a line with `stc:<anchor>` |
| `stc/partial` | `name`, such as `go/header` | `.stc/partials/<name>.tmpl` |
| `stc/config` | none | `.stc/config.yaml` with the markers `stc:values` and `stc:sources` |
| `stc/value` | `key`, `value` | `key: "value"` above `# stc:values` of `config.yaml` |
| `stc/source` | `name`, `git`, `ref`, `trust` (default `false`) | the source above `# stc:sources` of `config.yaml` |

`file` is a path template of the recipe's own parameters, written as it is: `stc/recipe name=handler
file='internal/{{snake .name}}.go'` gives the template `internal/{{snake .name}}.go.tmpl`. A new
template holds only a comment to replace with its text. A `config.yaml` written by hand has no
markers: add `# stc:values` under `values:` or `# stc:sources` under `sources:` for `stc/value` and
`stc/source`. A source of `config.yaml` cannot be named `stc`.

The guide tells how to apply and change the recipes: `stc list`, `stc show`, `-dry-run -diff`, what
a refusal and the exit codes mean, markers, `stc check -update`, trust. It is read with the files
of `.stc/`; for it to be read from the start, point to it from the `AGENTS.md` or `CLAUDE.md` of
the project root.

```sh
mkdir shop && cd shop
stc new stc/init
stc new stc/value key=module_path value=example.com/shop
stc new stc/recipe name=module file='internal/{{snake .name}}/doc.go'
# write the template: package {{snake .name}} // of {{.project.module_path}}
stc check
stc new module name=billing
```

## Sources

A source is a git repository of recipes that several projects share — itself a project, with
`.stc/recipes/` and `.stc/partials/`. `config.yaml` names each source once:

```yaml
sources:
  acme:
    git: https://github.com/acme/stc-recipes
    ref: v1.2.0
```

Its recipes are `<source>/<recipe>`, on the command line and in `include`:

```sh
stc fetch
stc new acme/module name=billing
```

- `stc fetch` is the only command that uses the network. It resolves each `ref` — a tag, a branch
  or a commit — to a commit, keeps the files of the commit in the cache (`STC_CACHE`, or `stc` in
  the user cache directory), and writes the commits to `.stc/sources.lock`. Commit the lock: the
  project then gets the same recipes everywhere. A repository with a symbolic link is refused: a
  source has only files and directories, and its templates read nothing outside it.
- Once locked, a source stays at its commit, fetched again by that commit when the cache lacks it,
  even when its ref moves; `stc fetch -update` resolves every ref again. A lock stc cannot read
  is a refusal of the recipes of the sources only, and `stc fetch -update` writes it anew.
- Every other command uses the lock and the cache only. A source that is not fetched, or that
  changed in `config.yaml` since the fetch, is a refusal that says to run `stc fetch`.
- Inside a source, an include of a recipe without `/` is a recipe of the same source. The recipes of a
  source have the partials of the source, and `{{.project.<key>}}` the values of the project that
  uses them.
- A source is not trusted by default: its recipes may create files and insert text, but not under
  `.stc/` or `.git/`, and a recipe of it with a `data` command (`run`) or an `after` command is
  refused, naming each command, before anything runs. `stc show <source>/<recipe>` lists the commands under `commands:`; once you have read
  them, add `trust: true` to the source, and its recipes run their commands as the project's own do.
  Trust goes with the lock: `stc fetch -update` names the commit a source had, and for a trusted
  source lists the commands of its recipes that are new at the new commit, to read before using it.

  ```yaml
  sources:
    acme:
      git: https://github.com/acme/stc-recipes
      ref: v1.2.0
      trust: true
  ```

## Output and exit codes

- `0`, success: a `created <path>` or `updated <path>` line per file in path order, a `run
  <command>` line per `after` command, then each `next` text under the place of its recipe in the
  tree (`module > domain (1 of 2):`).
- `1`, refusal: nothing on disk has changed. stderr has a line per reason, naming the place in the
  tree it happened. Checks go in stages — the command line, the recipe, the parameters and includes
  of the whole tree, then the templates — and all refusals of one stage are printed at once; a
  refused stage stops the run.
- `2`, failed write: the files and directories created by this run are removed and the files it
  updated are restored. If some cannot be, stderr lists them. A file changed by someone else while
  stc runs is not overwritten: that is a failed write too.
- `3`, failed `after` command: the files are written and kept; stderr names the command that
  failed and the ones not run.

Values given to a recipe are not printed in refusals, apart from an output path they give.

## Name

stc is named after the Standard Template Constructs of the Warhammer 40,000 setting: ancient
blueprints from which anything can be built. stc is not affiliated with or endorsed by Games
Workshop; Warhammer 40,000 is a trademark of Games Workshop Limited.

## License

[MIT](LICENSE)
