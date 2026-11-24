# stc design: recipes

Status: **proposal**, for review before implementation. README.md describes what stc does today;
this document describes what it is to become. Phase 1 is specified in full; later phases only far
enough to show that phase 1 does not block them.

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

## Agents write recipes, people read them

Most recipes will be written by coding agents and most `stc new` runs will be made by them; people
review the result. So stc is built for a fast, exact loop — discover, write, check, fix — more
than for hand-writing comfort:

- **Discoverable.** `stc list -json` and `stc show <kind> -json` give the kinds and their
  parameters as data: an agent asked to "add a payment domain" finds the `domain` kind and its
  parameters instead of writing the files freely. A project's `AGENTS.md` or `CLAUDE.md` needs one
  line: "to add a module, domain or endpoint, use `stc list`".
- **Checkable without a run.** `stc check` validates every kind — `kind.yaml` fields, templates
  that do not parse, includes of unknown kinds, cycles, `with` that misses a required parameter —
  and runs each kind's `examples` as a dry run in a scratch copy of the project. An agent that
  writes a recipe proves it works before anyone uses it.
- **Exact errors.** Every refusal names the file, the line where it has one, and the fix, as today.
  An agent fixes from the message without guessing.
- **A schema.** `stc schema` prints the JSON Schema of `kind.yaml` and `config.yaml`, for editors
  and for agents to validate against.
- **Strict.** Unknown fields, undeclared parameters and ambiguous names are refusals, never
  warnings: an agent's mistake fails loudly instead of producing a plausible wrong file.
- **Readable.** YAML, one recipe per directory, templates as plain files: what a reviewer reads is
  what runs.

## Project

```text
<project>/
  .stc/
    config.yaml                 optional: project-wide values
    kinds/
      module/
        kind.yaml               the recipe: required
        module.go.tmpl          templates, any depth
        usecase/…
      domain/
        kind.yaml
        …
```

- stc finds the project by walking up from the current directory to the first directory with
  `.stc/`. Without one, every command except `help` and `version` is a refusal.
- Output paths are relative to the project root, wherever stc is run from, so the same command
  gives the same files from any subdirectory.
- A kind is a direct subdirectory of `.stc/kinds/` with a `kind.yaml`. Every `*.tmpl` under it is a
  template; there are no other special files.

`config.yaml`:

```yaml
values:
  org: acme
  module_path: github.com/acme/shop
```

Templates see these as `{{.project.org}}`, in every kind, included or not. They cannot be given on
the command line.

## Command line

```text
stc new <kind> [-at <dir>] [-dry-run] [key=value ...]
stc list [-json]              kinds with their descriptions
stc show <kind> [-json]       parameters, defaults, choices, includes, examples of a kind
stc check                     validate every kind and dry-run its examples; exit 1 on a problem
stc schema                    JSON Schema of kind.yaml and config.yaml
stc help | stc version
```

- Keys are lower case, `[a-z][a-z0-9_]*`, the same in `kind.yaml`, on the command line and in
  templates (`name=billing` is `{{.name}}`). This replaces today's `NAME=` / `{{.name}}` pair.
- A key the kind does not declare is a refusal that lists the parameters it has: a typo never
  silently produces a file without the value.
- `-at <dir>` is where the kind is applied; the project root by default. It is resolved from the
  current directory, so shell completion works, and must be inside the project.
- `-dry-run` plans everything and prints the plan tree (see Output); nothing is written. Exit code
  0 when the plan has no refusal.
- `-json` on `new`, `list` and `show` prints the same as data: for `new`, the created and updated
  paths, the `next` texts and the refusals with their kind chain.

## kind.yaml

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
  - kind: domain
    at: internal/{{snake .name}}/domain
    each: domains
    with:
      name: "{{.item}}"
      module: "{{.name}}"
  - kind: repo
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
- **Paths are relative to where the kind is applied** — the project root, `-at`, or the `at` of the
  include — so a kind does not know whether it runs alone or inside another.

### include

| Field | Meaning |
|---|---|
| `kind` | the included kind |
| `at` | template: where it is applied, relative to where this kind is applied; `.` by default; must stay inside the project |
| `with` | templates: the parameters the included kind gets. Nothing else is passed down, apart from `.project` |
| `each` | a `list` parameter: the include is applied once per item, with `{{.item}}` and `{{.index}}` (from 1) in `at`, `with` and `if` |
| `if` | template: the include is applied when it renders `true` |

The values from `with` are checked against the included kind's own `params`, choices, types and
defaults, exactly as on the command line: a kind's parameters are its contract, whoever calls it.

A kind that includes itself, directly or through others, is a refusal naming the chain
(`module > domain > module`).

`next` is a template too: printed after a successful run, under the name of its kind.

### examples

Parameter sets that `stc check` runs as dry runs against a scratch copy of the project. They are
the recipe's tests and its documentation: `stc show` prints them as ready commands. A kind
without examples is a warning of `stc check`, the only warning stc has.

## One plan for the whole tree

1. **Resolve** — the command line, then each include, depth-first: parameters checked, defaults
   filled, `at`, `if`, `each`, `with` executed. Refusals of this stage are printed together.
2. **Plan** — templates in order: a kind's own templates in path order, then its includes in
   order, depth-first. Each step sees the files planned before it: an include may insert into a
   file its parent creates in the same run (`module.go` with `// stc:domains`, filled by each
   domain). An insert target is a file planned before it or a file on disk.
3. **Write** — all files at once, as today: created with `O_EXCL`, updated by temporary file and
   rename after checking they still hold what was planned, undone on any failure.

Across the tree: two kinds creating the same file is a refusal naming both; an existing file is a
refusal; every rule of today's create and insert templates holds. A refusal anywhere in the tree
writes nothing anywhere.

Refusals name where in the tree they happened, without printing values:

```text
stc: module > domain (2 of 2): template "{{snake .name}}/entity.go.tmpl" gives invalid Go in "internal/billing/domain/payment/entity.go": 3:1: expected declaration, found ')'
```

## Output

Success, as today, path order with the kind's `next` texts after:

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

- **Phase 2, data and partials.** `data:` in `kind.yaml`: commands run in the resolve stage whose
  JSON stdout becomes values (`{{range .schema.fields}}`), read-only by contract; `-values <file>`
  for the same from a file or stdin. `.stc/partials/*.tmpl`, usable in every kind as
  `{{template "header" .}}`.
- **Phase 3, after steps.** `after:` in `kind.yaml`: commands run once each, in plan order, after a
  successful write (`go mod tidy`, `npm install`), printed before they run, skipped with
  `-no-run`. A failed command keeps the files and exits 3, naming the command that failed and the
  ones not run.
- **Phase 4, shared kinds.** `kind: github.com/acme/stc-kinds//domain@v1.2`, pinned in a lock
  file, so one standard serves many projects.

## Open questions

1. `-at` resolved from the current directory (shell completion) or from the project root (same
   command, same result anywhere)? Proposed: the current directory.
2. Should `stc new` without required parameters ask for them on a terminal? Proposed: not in phase
   1; refusals list what is missing, which also works in scripts.
3. `stc` keeps zero dependencies apart from the YAML parser `go.yaml.in/yaml/v3`.
4. Should `stc check` also run examples for real into the scratch copy and build it (`go build`,
   `tsc`)? That needs phase 3's commands; proposed: `check:` commands in phase 3.
