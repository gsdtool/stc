# AGENTS.md

Guidance for coding agents working in this repository.

## What stc is

A scaffolding CLI in Go (module `github.com/gsdtool/stc`; one dependency, `go.yaml.in/yaml/v3`). A
project keeps recipes in `.stc/recipes/<recipe>/` — a `recipe.yaml` (typed params, `data`, `include` of
other recipes with `at`/`each`/`with`/`if`, `after`, `next`, `examples`) plus `*.tmpl` templates that
create files (`<path>.tmpl`) or insert above a `stc:<anchor>` marker (`<path>@<anchor>.tmpl`).
`stc new <recipe> key=value` applies a recipe and its includes as one atomic plan. It must stay
project-agnostic: no paths, names or recipes hard-coded. README.md is the spec of user-facing behavior —
keep it in sync with any behavior change; docs/design.md keeps the reasoning. No CHANGELOG or
CONTRIBUTING files: the user removed them.

GitHub (github.com/gsdtool/stc) is only a code host: do not add CI workflows or release automation.

## Layout

```text
main.go            thin: os.Exit(app.Run(...)); keeps `go install github.com/gsdtool/stc@latest`
internal/app/      the whole tool, one package (its parts depend on each other)
internal/names/    name forms for templates: Words, Snake, UpperCamel, LowerCamel, Base, Split
tests/             end-to-end tests that build and run the binary; tests/testdata/datahelper
examples/          greeter (basics) and shop (every feature): separate Go modules with .stc/ recipes,
                   exercised by tests/example_test.go
docs/design.md     design reasoning and phases
researches/        research notes (comparisons with other tools); new research goes here
```

## Commands

```sh
make check    # go vet, gofmt check, go test -race -count=1 -shuffle=on, go mod tidy -diff
make test     # go test -short: skips the example tests, which build and run examples/*
make build    # bin/stc
go test -run TestStc_Insert_InsertsAboveMarker ./tests   # one test
```

## Architecture (internal/app)

`Run` in `app.go` dispatches subcommands (`new`, `list`, `show`, `check`, `fetch`, `schema`). `new` is a
pipeline of stages, each returning refusal lines; a stage with refusals prints **all** of its lines and
stops the run before the next:

1. `openProject` (project.go) — finds `.stc/` walking up from the working directory, reads `config.yaml`
   and the partials, and checks `sources` against `.stc/sources.lock` and the cache (sources.go).
2. `readNewCommand` (app.go) — recipe argument, `key=value` syntax, `-at` inside the project, `-values`.
3. `loadRecipe` (project.go) — strict YAML decode (unknown fields refused, decoder errors reworded with
   line numbers), then `validate` of params, data, includes and after. `source/recipe` names load from the
   cached source (`sourceRecipePlace`); `qualify` makes a bare include name inside a source a recipe of it.
4. `resolve` (resolve.go) — builds the `node` tree depth-first: params checked against each recipe's
   manifest, then `data` loaded in order (data.go: command output or file, JSON/YAML), then
   `if`/`at`/`each`/`with` executed, cycles refused. Each node has its `chain`
   (`module > domain (1 of 2)`) that prefixes its refusals.
5. `buildPlan` (plan.go) — `planner` walks the tree: a node's templates in path order, its `after`
   commands (after.go), then its children. Each template sees what was planned before it
   (`planner.files`/`updates`), so an insert (insert.go) can target a file created earlier in the same
   run. Nothing touches disk.
6. `writeFiles` (write.go) — creates directories and files (`O_EXCL`), then replaces updated files via
   temp file + rename after checking they still hold the planned original; undoes all on failure.
7. `reporter.finish` (output.go) — prints the files, runs the `after` commands (deduplicated in plan
   order by `commandsOf`), prints the `next` texts.

Exit codes: `0` success, `1` refusal (disk unchanged — this invariant is why every check lives before
the write), `2` failed write (undone), `3` failed `after` command (files kept).

builtin.go embeds `internal/app/builtin/`, a source of its own named `stc` (`stc/init`, `stc/recipe`,
`stc/guide`, …) that writes `.stc/` itself; it works without `.stc/`, the working directory as the root. Recipes
are read through `fs.FS` (`recipe.files`), so the embedded source and directories on disk share the
code.

check.go runs static checks plus each recipe's examples through resolve and plan. `stc fetch` (sources.go)
is the only network use: git fetch by ref or locked commit into the cache, then writes the lock; source
URLs, refs and commits are validated so they cannot reach git as options. Templates get each recipe's own
partials (`recipe.partials`) through `parseTemplate`/`execute`. schema.go holds the JSON Schemas.

## Conventions

- Every line stc prints is a `msg*` constant in `app.go`. Human-typed input (args, keys, recipes, paths)
  is formatted with `%q`; values given to a recipe are not printed in refusals.
- Tests are black-box (`package stc_test` in `tests/`): `TestMain` in `tests/stc_test.go` builds the
  binary from `..` once; `newFixture` copies an `fs.FS` (with `.stc/…`, see `recipeK`/`withRecipe`) into a
  project directory and runs stc there. Assert on stdout/stderr/exit code and
  `snapshot`/`assertUnchanged` for refusals. Test names follow `TestStc_<Command>_<Situation>_<Outcome>`;
  refusal lines are asserted literally. `tests/testdata/datahelper` is a data command built by
  `TestMain` (`helperBinary`), so data and after tests need no shell; source tests need git.
- `examples/greeter` and `examples/shop` are separate Go modules (own `go.mod`), so `./...` excludes
  them. A change to recipe behavior should keep both working; their tests assert the exact output.
  After changing their recipes, run `stc check -update` in the example to refresh `.stc/expected/`.
- `.gitattributes` forces LF: tests compare bytes.
