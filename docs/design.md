# stc design: recipes

Status: **phases 1 to 4 implemented**; README.md is their reference. This document keeps the reasoning
and the later phases, specified only far enough to show that phase 1 does not block them.

## Goal

A project keeps its standard in `.stc/`: one recipe per thing the project grows by — a module, a
domain, an endpoint, a migration. Adding one is a single command in any language:

```sh
stc new module name=billing domains=invoice,payment
```

A recipe is more than files to copy: it declares its inputs, chooses its files from them, edits the
files it must register in, and builds on other recipes, so each part of the standard has one
source. The promise stays: everything is planned and checked first, a refusal changes nothing, a
failed write is undone.

## Project

```text
<project>/
  .stc/
    config.yaml                 optional: project-wide values
    recipes/
      module/
        recipe.yaml             required: what the recipe takes and does
        module.go.tmpl          templates, any depth
        usecase/…
      domain/
        recipe.yaml
        …
```

- stc finds the project by walking up from the current directory to the first directory with
  `.stc/`. Without one, only the built-in recipes work (see Later phases), in the current directory;
  every other recipe is a refusal.
- Output paths are relative to the project root, wherever stc is run from, so the same command
  gives the same files from any subdirectory.
- A recipe is a direct subdirectory of `.stc/recipes/` with a `recipe.yaml`. Every `*.tmpl` under it is a
  template; there are no other special files.

`config.yaml`:

```yaml
values:
  org: acme
  module_path: github.com/acme/shop
```

Templates see these as `{{.project.org}}`, in every recipe, included or not. They cannot be given on
the command line.

## Command line

```text
stc new <recipe> [-at <dir>] [-dry-run [-diff]] [key=value ...]
stc list [-json]              recipes with their descriptions
stc show <recipe> [-json]       parameters, defaults, choices, includes, examples of a recipe
stc check [-update]           validate every recipe, dry-run its examples and compare them with
                              .stc/expected; -update writes it; exit 1 on a problem
stc schema [recipe|config]      JSON Schema of recipe.yaml or config.yaml
stc help | stc version
```

- Keys are lower case, `[a-z][a-z0-9_]*`, the same in `recipe.yaml`, on the command line and in
  templates (`name=billing` is `{{.name}}`). This replaces today's `NAME=` / `{{.name}}` pair.
- A key the recipe does not declare is a refusal that lists the parameters it has: a typo never
  silently produces a file without the value.
- `-at <dir>` is where the recipe is applied; the project root by default. It is resolved from the
  current directory, so shell completion works, and must be inside the project.
- `-dry-run` plans everything and prints the plan tree (see Output); nothing is written. Exit code
  0 when the plan has no refusal.
- `-json` on `new`, `list` and `show` prints the same as data: for `new`, the created and updated
  paths, the `next` texts and the refusals with their recipe chain.

## recipe.yaml

```yaml
description: A domain module with its use cases and wiring

params:
  name:
    help: module name
    type: words
  db:
    help: storage of the module
    choices: [postgres, none]
    default: none
  domains:
    help: domains of the module
    type: list
    default: ""

include:
  - recipe: domain
    at: internal/{{snake .name}}/domain
    each: domains
    with:
      name: "{{.item}}"
      module: "{{.name}}"
  - recipe: repo
    if: '{{eq .db "postgres"}}'
    at: internal/{{snake .name}}
    with:
      name: "{{.name}}"

next: |
  Register the module in cmd/server/main.go.

examples:
  - name: billing
    domains: invoice,payment
    db: postgres
  - name: audit
```

Unknown fields are refusals, with the file and line, so a misspelt `defualt` is found at once.

### params

| Field | Meaning |
|---|---|
| `help` | one line shown by `stc show` and in refusals |
| `type` | `string` (default): any text without control characters; `words`: must split into words, as for `snake` and `Camel`, checked before any template runs; `list`: comma-separated, items trimmed and not empty, a list in templates (`{{range .domains}}`); `bool`: `true` or `false`, a boolean in templates |
| `choices` | the allowed values of a `string` or `words` parameter |
| `default` | used when the parameter is not given; a parameter without a default is required |

All parameters are checked in the first stage, all refusals at once, as today.

### Templates

As today, with two changes:

- **Conditional files.** A template whose path renders to an empty file name is skipped:
  `{{if eq .db "postgres"}}repo.go{{end}}.tmpl` gives `repo.go` only for postgres. The same holds
  for insert templates: `{{if .x}}main.go{{end}}@routes.tmpl`.
- **Paths are relative to where the recipe is applied** — the project root, `-at`, or the `at` of the
  include — so a recipe does not know whether it runs alone or inside another.

### include

| Field | Meaning |
|---|---|
| `recipe` | the included recipe |
| `at` | template: where it is applied, relative to where this recipe is applied; `.` by default; must stay inside the project |
| `with` | templates: the parameters the included recipe gets. Nothing else is passed down, apart from `.project` |
| `each` | a `list` parameter: the include is applied once per item, with `{{.item}}` and `{{.index}}` (from 1) in `at`, `with` and `if` |
| `if` | template: the include is applied when it renders `true` |

The values from `with` are checked against the included recipe's own `params`, choices, types and
defaults, exactly as on the command line: a recipe's parameters are its contract, whoever calls it.

A recipe that includes itself, directly or through others, is a refusal naming the chain
(`module > domain > module`).

`next` is a template too: printed after a successful run, under the place of its recipe in the tree
(`module > domain (1 of 2):`).

### examples

Parameter sets that `stc check` plans against the project as it is, writing nothing. They are the
recipe's tests and its documentation: `stc show` prints them as ready commands. `at:` in an example
says where it is applied, as `-at` does, so no parameter is named `at`; a recipe that only works
inside another, inserting into a file its parent creates, is checked through the parent's
examples. A recipe without examples is a warning of `stc check`, the only warning stc has.

## One plan for the whole tree

1. **Resolve** — the command line, then each include, depth-first: parameters checked, defaults
   filled, `at`, `if`, `each`, `with` executed. Refusals of this stage are printed together.
2. **Plan** — templates in order: a recipe's own templates in path order, then its includes in
   order, depth-first. Each step sees the files planned before it: an include may insert into a
   file its parent creates in the same run (`module.go` with `// stc:domains`, filled by each
   domain). An insert target is a file planned before it or a file on disk.
3. **Write** — all files at once, as today: created with `O_EXCL`, updated by temporary file and
   rename after checking they still hold what was planned, undone on any failure.

Across the tree: two recipes creating the same file is a refusal naming both; an existing file is a
refusal; every rule of today's create and insert templates holds. A refusal anywhere in the tree
writes nothing anywhere.

Refusals name where in the tree they happened, without printing values:

```text
stc: module > domain (2 of 2): template "{{snake .name}}/entity.go.tmpl" gives invalid Go in "internal/billing/domain/payment/entity.go": 3:1: expected declaration, found ')'
```

## Output

Success, as today, path order with the recipe's `next` texts after:

```text
created internal/billing/domain/invoice/entity.go
created internal/billing/domain/payment/entity.go
created internal/billing/module.go

module:
  Register the module in cmd/server/main.go.
```

`-dry-run`, the plan as a tree, nothing written:

```text
module
  create internal/billing/module.go
  domain (1 of 2)
    create internal/billing/domain/invoice/entity.go
    update internal/billing/module.go
  domain (2 of 2)
    create internal/billing/domain/payment/entity.go
    update internal/billing/module.go
```

Exit codes stay: 0 success, 1 refusal, 2 failed write. 3 is reserved for phase 3.

## Later phases

- **Phase 2, data and partials** (implemented). `data:` in `recipe.yaml`: a command's JSON or YAML
  output, or a file, read in the resolve stage after the parameters, read-only by contract
  (`{{range .schema.fields}}`); `each` can go over a data list. `-values <file|->` gives the
  parameters themselves from JSON or YAML. `.stc/partials/**/*.tmpl`, usable in every template as
  `{{template "go/header" .}}`.
- **Phase 3, after steps** (implemented). `after:` in `recipe.yaml`: commands run once each — the same
  command in the same directory — in plan order, after a successful write (`go mod tidy`,
  `npm install`), printed before they run, their output on stderr, skipped with `-no-run`. `dir`
  is relative to where the recipe is applied. A failed command keeps the files and exits 3, naming
  the command that failed and the ones not run.
- **Phase 4, shared recipes** (implemented). One standard serves many projects. Instead of a URL in
  every include, as first proposed, `config.yaml` names each source once (`sources: {acme: {git,
  ref}}`), as `go.mod` names a module once, and its recipes are `acme/domain`. Only `stc fetch` uses
  the network: it resolves refs to commits, keeps each commit's files in the user cache, and writes
  `.stc/sources.lock`; every other command reads the lock and the cache, so `new` is the same
  offline and everywhere. A source is itself a project; inside it a bare recipe name is a recipe of the
  source, its partials are its own, and `.project` is the values of the project that uses it.
  Templates of a source only create and insert, which stc checks; commands run code stc cannot
  check, so a recipe of a source with a `data` run or an `after` is refused until the source has
  `trust: true` (as Copier asks for `--trust`), and `stc show` lists its commands to read first.
- **Built-in recipes** (implemented). Starting a project meant writing `.stc/recipes/<recipe>/recipe.yaml`
  and a template by hand, with the layout in mind. stc now carries a source of its own, `stc`,
  embedded in the binary: `stc/init` (which includes `stc/config` and `stc/guide`, the latter
  `.stc/AGENTS.md` with `.stc/CLAUDE.md` importing it), `stc/recipe`, `stc/template`, `stc/insert`, `stc/partial`, `stc/config`,
  `stc/value`, `stc/source`. They are ordinary recipes read through the same code as any source (the
  reading goes through `fs.FS`, a directory on disk or the embedded files), so they also show what
  recipes can do: `delims: ["[[", "]]"]` keeps the `{{` of the templates they write, and `stc/value`
  and `stc/source` insert at markers that `stc/config` puts into `config.yaml`. Not a `stc init`
  command: a recipe is already the way stc writes files, with dry run, diff and refusals for free.
  They run without `.stc/` (the current directory is the root), so the first one starts the
  project. `stc list` shows them after the project's recipes; refusals that list recipes leave them
  out.
- **Check commands** (implemented, was open question 1). Expected output catches every change to
  what a recipe gives, not output that is wrong from the start. `check:` in config.yaml names
  commands (`go build ./...`) that `stc check` runs with each example applied in a copy of the
  project, after the example's `after` commands. The copy is made beside the project, so relative
  paths out of it (`replace ../lib`) still lead where they do; one copy per example, since examples
  may give the same files. They run last, only when everything else passed, and `-no-run` skips
  them.
- **Feedback from a project's recipes** (implemented). `{{fail "text"}}` refuses values a recipe
  cannot take in its own words, instead of a data script that fails; `inserts: {<anchor>: lines}`
  adds only the lines a file lacks, so several recipes can add the same import; `at: /…` in an
  include is from the project root, so a recipe applied deep can insert into a root file; a `next`
  text the tree gives several times prints once; a template that fails at run time names the
  line, the action and the reason without Go types.

## Decisions of phase 1

1. `-at` is resolved from the current directory, for shell completion, and must be inside the
   project.
2. `stc new` does not ask for missing parameters; refusals list them, which also works in scripts.
3. stc has one dependency, the YAML parser `go.yaml.in/yaml/v3`.
4. The unit of the standard is called a recipe (`.stc/recipes/`, `recipe.yaml`): it was "kind" at
   first, a word that said less about what it is.
