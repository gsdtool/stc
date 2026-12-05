# Examples

Two projects with their recipes in `.stc/`, each ready to try on a copy. Both are tested: the tests
in `tests/example_test.go` run these commands and build what they add.

## greeter: the basics

`greeter/` is a small Go program with one command and two recipes:

- `command` adds a command: `{{snake .name}}.go.tmpl` creates its file, and
  `commands.go@commands.tmpl` registers it above the `// stc:commands` line of `commands.go`. After
  writing it runs `go vet .`.
- `commands` adds several at once: it includes `command` for each name of its list, and `go vet .`
  still runs once.

```sh
cp -r examples/greeter /tmp/greeter && cd /tmp/greeter
stc new command name=say_goodbye
stc new commands names=wave,shrug
go run . wave
```

## shop: a service built from recipes

`shop/` is an HTTP service whose modules, entities and routes all come from three recipes:

```text
shop/
  main.go                      // stc:imports and // stc:mounts, where modules plug in
  internal/web/                the router
  schemas/<entity>.yaml        the fields of each entity
  .stc/
    config.yaml                module_path and owner, {{.project.*}} in every template
    partials/go/copyright.tmpl the header of every generated Go file
    recipes/
      module/                  a package; includes http if http, and entity for each entity
      http/                    the module's http.go with Mount and // stc:routes
      entity/                  a struct from its schema, a handler, its route in http.go
```

What each part shows:

| Feature | Where |
|---|---|
| typed parameters: `words`, `list`, `bool` with defaults | `module/recipe.yaml` |
| `include` with `if`, `each`, `at`, `with` | `module` includes `http` and `entity` |
| inserts into a file the same run creates | `entity` adds its route to the `http.go` that `http` just created |
| conditional files and inserts | `{{if .http}}main.go{{end}}@mounts.tmpl`, `{{if .http}}{{snake .name}}_http.go{{end}}.tmpl` |
| `data` from a file | `entity` reads `schemas/{{snake .name}}.yaml` and ranges over the fields |
| partials and project values | `{{template "go/copyright" .}}` with `{{.project.owner}}` |
| `after` commands | `module` runs `go vet ./...` once the files are written |
| `examples`, `at` in an example | every recipe; `stc check` plans them all |
| expected output | `.stc/expected/`: `stc check` compares every example with it |
| check commands | `config.yaml`: `stc check` builds the project with each example applied |

Try it:

```sh
cp -r examples/shop /tmp/shop && cd /tmp/shop
stc check
stc show module
stc new module name=billing entities=invoice,payment -dry-run
stc new module name=billing entities=invoice,payment
go run . routes
```

```text
created internal/billing/doc.go
created internal/billing/http.go
created internal/billing/invoice.go
created internal/billing/invoice_http.go
created internal/billing/payment.go
created internal/billing/payment_http.go
updated main.go

run go vet ./...

module:
  Try it: go run . routes

module > entity (1 of 2):
  Invoice has 3 fields from schemas/invoice.yaml. Fill in listInvoices in invoice_http.go.

module > entity (2 of 2):
  Payment has 2 fields from schemas/payment.yaml. Fill in listPayments in payment_http.go.
```

`go run . routes` then prints `GET /billing/invoices` and `GET /billing/payments`, and
`internal/billing/invoice.go` has the fields of `schemas/invoice.yaml`:

```go
// Invoice is the invoice entity of the billing module.
type Invoice struct {
	Number     string `json:"number"`
	TotalCents int64  `json:"total_cents"`
	Paid       bool   `json:"paid"`
}
```

Later, the same `entity` recipe adds one more entity to the module on its own, its route included:

```sh
stc new entity -at internal/billing name=refund module=billing http=true
```

And what stc refuses, changing nothing:

```sh
stc new module name=billing          # the files exist and main.go already mounts billing
stc new entity -at internal/billing name=coupon module=billing   # no schemas/coupon.yaml
```
