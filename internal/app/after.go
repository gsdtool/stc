package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// defaultAfterTimeout is how long an after command may run when recipe.yaml gives no timeout: long
// enough for installing packages.
const defaultAfterTimeout = 10 * time.Minute

// afterSpec is one command of after in recipe.yaml, run after a successful write.
type afterSpec struct {
	Run     []string `json:"run"               yaml:"run"`
	Dir     string   `json:"dir,omitempty"     yaml:"dir"`
	Timeout string   `json:"timeout,omitempty" yaml:"timeout"`
}

// plannedCommand is an after command with its arguments executed.
type plannedCommand struct {
	args    []string
	dir     string // slash path from the project root it runs in
	at      string // where its recipe is applied, for STC_AT
	timeout time.Duration
}

// String gives the command as a shell would take it, with the directory it runs in when that is
// not the project root.
func (command plannedCommand) String() string {
	words := make([]string, 0, len(command.args))
	for _, arg := range command.args {
		words = append(words, shellWord(arg))
	}
	if command.dir == "." {
		return strings.Join(words, " ")
	}
	return fmt.Sprintf(msgCommandIn, strings.Join(words, " "), command.dir)
}

// key gives what makes two commands the same, so each runs once.
func (command plannedCommand) key() string {
	return command.dir + "\x00" + strings.Join(command.args, "\x00")
}

// validateAfter checks the after commands of recipe.yaml: a run, templates that parse and a timeout
// that is a duration.
func (loaded *recipe) validateAfter() []string {
	var refusals []string
	for index, spec := range loaded.manifest.After {
		position := loaded.at("after", index)
		if len(spec.Run) == 0 {
			refusals = append(refusals, fmt.Sprintf(msgAfterRunEmpty, position, index+1))
			continue
		}
		if spec.Timeout != "" {
			if timeout, err := time.ParseDuration(spec.Timeout); err != nil || timeout <= 0 {
				refusals = append(refusals, fmt.Sprintf(msgAfterTimeoutInvalid, loaded.at("after", index, "timeout"), index+1, spec.Timeout))
			}
		}
		for _, text := range append(append([]string(nil), spec.Run...), spec.Dir) {
			if _, err := parseTemplate("after", text, nil); err != nil {
				refusals = append(refusals, fmt.Sprintf(msgFieldParse, position, fmt.Sprintf("after %d", index+1), err.Error()))
				break
			}
		}
	}
	return refusals
}

// planAfter executes the after commands of a node, or gives the refusal of each that fails.
func (current *planner) planAfter(planned *node) {
	for index, spec := range planned.recipe.manifest.After {
		number := index + 1
		command := plannedCommand{dir: planned.base, at: planned.base, timeout: defaultAfterTimeout}
		failed := false
		for _, text := range spec.Run {
			arg, problem := execute(fmt.Sprintf("after %d run", number), "after", text, planned.data, planned.recipe.partials)
			if problem != "" {
				current.refusals = append(current.refusals, planned.refusal("%s", problem))
				failed = true
				break
			}
			command.args = append(command.args, arg)
		}
		if failed {
			continue
		}
		if spec.Dir != "" {
			dir, problem := execute(fmt.Sprintf("after %d dir", number), "after", spec.Dir, planned.data, planned.recipe.partials)
			switch {
			case problem != "":
				current.refusals = append(current.refusals, planned.refusal("%s", problem))
				continue
			case dir != "." && !validOutputPath(dir):
				current.refusals = append(current.refusals, planned.refusal(msgAfterDirInvalid, number))
				continue
			}
			command.dir = path.Join(planned.base, dir)
		}
		if spec.Timeout != "" {
			command.timeout, _ = time.ParseDuration(spec.Timeout) // checked by validateAfter
		}
		planned.after = append(planned.after, command)
	}
}

// commandsOf gives the after commands of the tree in plan order, each the first time it comes.
func commandsOf(top *node) []plannedCommand {
	var commands []plannedCommand
	seen := map[string]bool{}
	var walk func(*node)
	walk = func(current *node) {
		for _, command := range current.after {
			if !seen[command.key()] {
				seen[command.key()] = true
				commands = append(commands, command)
			}
		}
		for _, child := range current.children {
			walk(child)
		}
	}
	walk(top)
	return commands
}

// waitDelay is how long a command killed at its timeout may keep its output open: a process it
// started, still running, does not keep stc waiting past it.
const waitDelay = 2 * time.Second

// runCommand runs one after command in the project at root; its output goes to output, so stdout
// stays the report of stc.
func runCommand(root string, command plannedCommand, output io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), command.timeout)
	defer cancel()
	program := command.args[0]
	if strings.ContainsAny(program, `/\`) && !filepath.IsAbs(program) {
		program = filepath.Join(root, filepath.FromSlash(program))
	}
	run := exec.CommandContext(ctx, program, command.args[1:]...)
	run.Dir = filepath.Join(root, filepath.FromSlash(command.dir))
	run.Env = append(os.Environ(), envProject+"="+root, envAt+"="+command.at)
	run.Stdout, run.Stderr = output, output
	run.WaitDelay = waitDelay
	err := run.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf(msgAfterTimeout, command.timeout)
	}
	return err
}
