# Contributing

Issues and pull requests are welcome. For a change to behavior, open an issue first: the command
line, template naming, template functions, output lines and exit codes are bop's public interface.

## Development

bop needs only the Go toolchain named in `go.mod` and has no dependencies.

```sh
make check   # vet, gofmt, tests with -race, go mod tidy: run it before sending a change
make test    # quick tests, without the example test
go test -run TestBop_Run_Insert_InsertsAboveMarker .   # one test
```

The tests build the bop binary and run it, as a user would: each test writes templates to `t/` and
checks stdout, stderr, the exit code and the files in `o/`. A new behavior comes with such a test,
and a new user-facing line is a `msg*` constant in `main.go` tested literally.

Two rules hold for every change:

- A refusal (exit code 1) changes nothing on disk, so every check belongs to the plan, before the
  first write.
- bop never prints a value given on the command line in an error line.

Add your change to `CHANGELOG.md` under Unreleased.
