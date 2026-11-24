# Example

`project/` is a small Go program with one command, and `templates/command/` is a kind that adds
another command to it:

- `{{snake .name}}.go.tmpl` creates the file of the command;
- `commands.go@commands.tmpl` registers it in `commands.go`, above the `// stc:commands` line;
- `NEXT.md.tmpl` prints what to do next.

Try it on a copy, from the repository root:

```sh
cp -r examples/project /tmp/greeter
go run . -templates examples/templates -out /tmp/greeter KIND=command NAME=say_goodbye
cd /tmp/greeter && go run . say_goodbye
```

```text
updated commands.go
created say_goodbye.go

Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye
```

Run it again with the same name and stc refuses: `say_goodbye.go` exists and `commands.go` already
has the line. Nothing is changed.
