package stc_test

// The example in examples/ works as examples/README.md shows: stc adds commands to the example
// project, and the project builds and runs them.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStc_Example_AddsCommands(test *testing.T) {
	if testing.Short() {
		test.Skip("builds and runs the example project")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, os.DirFS(filepath.Join("..", "examples", "project")))

	// Act
	checked := fixture.run("check")
	one := fixture.run("new", "command", "name=say_goodbye")
	again := fixture.run("new", "command", "name=say_goodbye")
	many := fixture.run("new", "commands", "names=wave,shrug")

	// Assert
	if want := (outcome{stdout: "checked 2 kinds and 3 examples\n"}); checked != want {
		test.Errorf("check = %+v, want %+v", checked, want)
	}
	want := outcome{stdout: "updated commands.go\ncreated say_goodbye.go\n\nrun go vet .\n\ncommand:\n" +
		"  Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye\n"}
	if one != want {
		test.Errorf("new command = %+v, want %+v", one, want)
	}
	if again.code != 1 || !strings.Contains(again.stderr, `"say_goodbye.go", which already exists`) ||
		!strings.Contains(again.stderr, `"commands.go" already has the text`) {
		test.Errorf("second run = %+v, want both refusals and exit code 1", again)
	}
	if !strings.HasPrefix(many.stdout, "updated commands.go\ncreated shrug.go\ncreated wave.go\n\nrun go vet .\n\n") || many.code != 0 {
		test.Errorf("new commands = %+v, want commands.go updated, both files created and go vet run once", many)
	}
	for command, output := range map[string]string{"say_goodbye": "say goodbye\n", "wave": "wave\n", "shrug": "shrug\n"} {
		run := exec.CommandContext(test.Context(), "go", "run", ".", command)
		run.Dir = fixture.root
		got, err := run.CombinedOutput()
		if err != nil || string(got) != output {
			test.Errorf("go run . %s = %q, %v; want %q", command, got, err, output)
		}
	}
}
