# Example

`project/` is a small Go program, greeter, with one command and two kinds in `project/.stc/kinds/`:

- `command` adds a command: `{{snake .name}}.go.tmpl` creates its file, and
  `commands.go@commands.tmpl` registers it in `commands.go`, above the `// stc:commands` line;
- `commands` adds several at once: it includes `command` for each name of its list.

After writing, `command` runs `go vet .`: once, even when `commands` adds several.

Try it on a copy:

```sh
cp -r examples/project /tmp/greeter && cd /tmp/greeter
stc list
stc show command
stc new command name=say_goodbye
stc new commands names=wave,shrug -dry-run
stc new commands names=wave,shrug
go run . wave
```

```text
updated commands.go
created say_goodbye.go

run go vet .

command:
  Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye
```

Run `stc new command name=say_goodbye` again and stc refuses: `say_goodbye.go` exists and
`commands.go` already has the line. Nothing is changed.
