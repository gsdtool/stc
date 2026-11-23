# bop

bop is a scaffolding tool. From the templates of one kind and `KEY=VALUE` values it creates new
files once, and prints what is left to add by hand. It never overwrites or appends to an existing
file, so a file written by hand is never spoiled.

bop knows nothing about the project that calls it: every path, name and kind comes from the
templates directory and the command line.

## Install

Clone the repository, then build the binary into a directory of your choice:

```sh
go build -o <dir>/bop .
```

or install it into `$(go env GOPATH)/bin` from the repository directory:

```sh
go install .
```

## Usage

```sh
bop -templates <dir> [-out <dir>] KIND=<kind> [KEY=VALUE ...]
```

- `-templates <dir>`: the templates directory, one subdirectory per kind. Required.
- `-out <dir>`: the directory output paths start from; `.` by default. It must exist.
- `KIND=<kind>` selects `<templates>/<kind>/`. bop treats every other key alike.
- A key is an uppercase Latin letter followed by uppercase letters, digits and `_`. A key is given
  once; a value has no control characters and is valid UTF-8.

Example:

```sh
bop -templates templates -out . KIND=usecase MODULE=billing NAME=open_invoice
```

## Templates

Every `*.tmpl` file under `<templates>/<kind>/` is a Go `text/template`. The values are available by
key in lower case: `MODULE=billing` is `{{.module}}`. A template that uses a key not given on the
command line is a refusal that names the missing key.

The path of a file is a template too: the template path relative to the kind directory, without
`.tmpl`, is executed with the same values. With `MODULE=billing NAME=open_invoice` the template
`internal/{{snake .module}}/usecase/{{snake .name}}.go.tmpl` gives
`internal/billing/usecase/open_invoice.go` under `-out`. An output path must be relative, without
`..` and empty parts, and two templates must not give the same file.

A `.go` output must parse as Go, otherwise the run is refused; it is written formatted by
`go/format`.

`<templates>/<kind>/NEXT.md.tmpl` is not written to disk: after the files are written it is
executed with the same values and printed to stdout. Use it to list what has to be added by hand to
files bop does not touch.

### Template functions

| Function | Gives | Example |
|---|---|---|
| `words` | the words of the value in lower case, joined by spaces | `OpenAppeal` → `open appeal` |
| `snake` | the words in lower case, joined by `_` | `open-appeal` → `open_appeal` |
| `Camel` | the words capitalized, common Go initialisms in upper case | `action_call_id` → `ActionCallID` |
| `camel` | as `Camel`, but the first word in lower case | `action_call_id` → `actionCallID` |
| `base` | the last element of a `/` path | `domain/journal` → `journal` |

`words`, `snake`, `Camel` and `camel` split a value on `_`, `-` and at a lower case letter or digit
followed by an upper case one; a run of capitals before a capital with a lower case letter is a
word of its own (`HTTPServer` → `http`, `server`). Only Latin letters and digits are allowed, and
the first word starts with a letter; any other value is a refusal.

## Output and exit codes

- `0`, success: a `created <path>` line per file in path order, then an empty line and the executed
  `NEXT.md.tmpl`, if the kind has one.
- `1`, refusal: nothing on disk has changed. stderr has a line per reason. Checks go in stages
  (flags and values, then the kind, then the templates); all refusals of one stage are printed at
  once, and a refused stage stops the run. A file that already exists is a refusal.
- `2`, failed write: the files and directories created by this run are removed. If some cannot be
  removed, stderr lists them.

Values are never printed in error lines.
