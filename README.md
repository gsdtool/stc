# stc

stc, the Standard Template Construct, is a scaffolding tool for any project. From a directory of
templates and a few `KEY=VALUE` values it creates new files, inserts text into existing files at
marker lines, and prints what is left to do by hand.

stc is safe to run on code written by hand:

- it never overwrites a file, and inserts only at a marker you put in the file;
- it checks everything first, so a refused run changes nothing on disk;
- a failed write undoes the changes of the run.

stc knows nothing about the project that calls it: every path, name and kind comes from the
templates directory and the command line. It is a single binary with no dependencies.

```console
$ stc -templates templates KIND=command NAME=say_goodbye
updated commands.go
created say_goodbye.go

Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye
```

[`examples/`](examples/) has this example with its templates, ready to try.

## Install

stc needs Go 1.26 or newer. Clone the repository, then, from its directory, either install stc into
`$(go env GOBIN)` (or `$(go env GOPATH)/bin`):

```sh
go install .
```

or build the binary into a directory of your choice:

```sh
go build -o <dir>/stc .
```

## Usage

```sh
stc -templates <dir> [-out <dir>] KIND=<kind> [KEY=VALUE ...]
```

- `-templates <dir>`: the templates directory, one subdirectory per kind. Required.
- `-out <dir>`: the directory output paths start from; `.` by default. It must exist.
- `-version`: print the version and exit. `-h` prints the help.
- `KIND=<kind>` selects `<templates>/<kind>/`. stc treats every other key alike.
- A key is an uppercase Latin letter followed by uppercase letters, digits and `_`. A key is given
  once; a value has no control characters and is valid UTF-8.

## Templates

A kind is a directory of `*.tmpl` files, each a Go [`text/template`](https://pkg.go.dev/text/template).
The values are available by key in lower case: `MODULE=billing` is `{{.module}}`. A template that
uses a key not given on the command line is a refusal that names the missing key.

```text
templates/
└── usecase/
    ├── internal/{{snake .module}}/usecase/{{snake .name}}.go.tmpl   creates a file
    ├── internal/{{snake .module}}/wire.go@usecases.tmpl            inserts into a file
    └── NEXT.md.tmpl                                                 printed at the end
```

The path of a template is a template too, executed with the same values. An output path is
relative to `-out`, without `..` and empty parts.

A `.go` output must parse as Go, otherwise the run is refused.

### Creating files

A template named `<path>.tmpl` creates the file `<path>`. With `MODULE=billing NAME=open_invoice`
the template `internal/{{snake .module}}/usecase/{{snake .name}}.go.tmpl` creates
`internal/billing/usecase/open_invoice.go`. A file that already exists is a refusal, and two
templates must not give the same file. A created `.go` file is written in `go/format` form.

### Inserting into existing files

A template named `<path>@<anchor>.tmpl` inserts its text into the existing file `<path>`, just
above the one line that has the marker `stc:<anchor>`. The marker can be in any comment syntax, so
stc works with any language:

```go
var usecases = []any{
	NewCloseInvoice,
	// stc:usecases
}
```

With `internal/{{snake .module}}/wire.go@usecases.tmpl` holding `New{{Camel .name}},`, the run
above gives:

```go
var usecases = []any{
	NewCloseInvoice,
	NewOpenInvoice,
	// stc:usecases
}
```

- The marker stays below everything inserted at it, so each run adds after the previous one.
- Write the text without the marker's indentation: every line that is not blank gets it. The lines
  end as the marker line does, LF or CRLF.
- A text that is blank, as from `{{if}}` that is false, inserts nothing.
- Several templates may insert into one file, at the same or different anchors, in template path
  order.
- An anchor is a Latin letter followed by letters, digits, `_` and `-`. A name with `@` that is not
  followed by an anchor, such as `user@host.txt.tmpl`, is a template that creates a file.
- A `.go` file that was in `go/format` form is formatted again; a Go file that was not keeps its
  formatting, with only the new lines added.
- The file keeps its permissions; it is replaced at once, so it is never left half-written.

The run is refused, and nothing changes, when the file does not exist or is not a regular file,
when it has no line or more than one line with the marker, when the text contains the marker
itself, or when the file already has the text as whole lines. The last one makes a repeated run
safe: it does not insert the same line twice.

### After the files: NEXT.md.tmpl

`<templates>/<kind>/NEXT.md.tmpl` is not written to disk: after the files are written it is
executed with the same values and printed to stdout. Use it to list what has to be done by hand.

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

- `0`, success: a `created <path>` or `updated <path>` line per file in path order, then an empty
  line and the executed `NEXT.md.tmpl`, if the kind has one.
- `1`, refusal: nothing on disk has changed. stderr has a line per reason. Checks go in stages
  (flags and values, then the kind, then the templates); all refusals of one stage are printed at
  once, and a refused stage stops the run.
- `2`, failed write: the files and directories created by this run are removed and the files it
  updated are restored. If some cannot be, stderr lists them. A file changed by someone else while
  stc runs is not overwritten: that is a failed write too.

Values are never printed in error lines.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## Name

stc is named after the Standard Template Constructs of the Warhammer 40,000 setting: ancient
blueprints from which anything can be built. stc is not affiliated with or endorsed by Games
Workshop; Warhammer 40,000 is a trademark of Games Workshop Limited.

## License

[MIT](LICENSE)
