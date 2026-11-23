package main_test

// The example in examples/ works as examples/README.md shows: bop adds a command to the example
// project, and the project builds and runs it.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBop_Run_Example_AddsCommand(test *testing.T) {
	if testing.Short() {
		test.Skip("builds and runs the example project")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, os.DirFS(filepath.Join("examples", "templates")))
	if err := os.CopyFS(filepath.Join(fixture.root, "o", "greeter"), os.DirFS(filepath.Join("examples", "project"))); err != nil {
		test.Fatal(err)
	}

	// Act
	result := fixture.run("-templates", "t", "-out", "o/greeter", "KIND=command", "NAME=say_goodbye")
	again := fixture.run("-templates", "t", "-out", "o/greeter", "KIND=command", "NAME=say_goodbye")

	// Assert
	want := outcome{stdout: "updated commands.go\ncreated say_goodbye.go\n\n" +
		"Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye\n"}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	if again.code != 1 || !strings.Contains(again.stderr, `"say_goodbye.go" already exists`) ||
		!strings.Contains(again.stderr, `"commands.go" already has the text`) {
		test.Errorf("second run = %+v, want both refusals and exit code 1", again)
	}
	command := exec.CommandContext(test.Context(), "go", "run", ".", "say_goodbye")
	command.Dir = filepath.Join(fixture.root, "o", "greeter")
	output, err := command.CombinedOutput()
	if err != nil || string(output) != "say goodbye\n" {
		test.Errorf("go run . say_goodbye = %q, %v; want %q", output, err, "say goodbye\n")
	}
}
