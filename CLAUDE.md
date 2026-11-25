# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What stc is

A scaffolding CLI (Go, standard library only, single `main` package): from `<templates>/<kind>/*.tmpl`
and `KEY=VALUE` arguments it creates new files (`<path>.tmpl`), inserts text into existing files above
a `stc:<anchor>` marker line (`<path>@<anchor>.tmpl`), then prints the executed `NEXT.md.tmpl`. It must
stay project-agnostic: no paths, names or kinds hard-coded. README.md is the spec of user-facing
behavior (flags, template naming, functions, output lines, exit codes) — keep it in sync with any
behavior change. No CHANGELOG or CONTRIBUTING files: the user removed them.

GitHub is only a code host: do not add CI workflows or release automation.

## Commands

```sh
make check    # go vet, gofmt check, go test -race -count=1 -shuffle=on, go mod tidy -diff
make test     # go test -short: skips the example test, which builds and runs examples/project
make build    # bin/stc
go test -run TestStc_Run_Insert_InsertsAboveMarker .   # one test
```

## Architecture

`run` in `main.go` is a pipeline of stages, each returning refusal lines; a stage with refusals prints
**all** of its lines and stops the run before the next stage:

1. `readCommandLine` (main.go) — flags, `KEY=VALUE` syntax, duplicate keys, control chars, `-out` exists.
2. `checkKind` (main.go) — the kind directory exists.
3. `buildPlan` (plan.go) — executes every template **and its path** (`text/template`, `missingkey=error`,
   values under lower-case keys). Create templates go through `planFile` (existing-file and collision
   checks, `.go` parsed and `go/format`ted); insert templates through `planInsert` in insert.go (target
   must exist, exactly one marker, text not already present, `.go` result must parse). Produces a complete
   `writePlan` (`files` + `updates` holding original and new content) before anything touches disk.
4. `writeFiles` (write.go) — creates directories and files (`O_EXCL`), then replaces updated files via
   temp file + rename after checking they still hold the planned original. On failure restores updates
   and removes created paths, newest first.

Exit codes: `0` success, `1` refusal (disk unchanged — this invariant is why every check lives in the
plan stage), `2` failed write (undone). `names.go` implements the template functions on `splitWords`.

## Conventions

- Every line stc prints is a `msg*` constant in `main.go`. Human-typed input (args, keys, kinds, paths)
  is formatted with `%q`; **values are never printed** in error lines.
- Tests are black-box (`package main_test`): `newFixture` in `stc_test.go` builds the binary, copies a
  templates `fs.FS` into `t/`, and runs stc with `o/` as output. Assert on stdout/stderr/exit code and
  disk state. Test names follow `TestStc_Run_<Situation>_<Outcome>`; refusal lines are asserted literally.
- `examples/project` is a separate Go module (own `go.mod`), so `./...` excludes it; `example_test.go`
  runs the example kind on a copy and `go run`s the result.
- `.gitattributes` forces LF: tests compare bytes.
