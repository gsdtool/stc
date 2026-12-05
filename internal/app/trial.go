package app

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// checkSpec is one command of check in config.yaml. stc check runs it in a copy of the project with
// an example applied, for each example: the files a recipe writes must build, not only plan.
type checkSpec struct {
	Run     []string `yaml:"run"`
	Timeout string   `yaml:"timeout"`
}

// validateChecks checks the check commands of config.yaml: a run, and a timeout that is a duration.
func validateChecks(displayPath string, specs []checkSpec) []string {
	var refusals []string
	for index, spec := range specs {
		if len(spec.Run) == 0 || spec.Run[0] == "" {
			refusals = append(refusals, fmt.Sprintf(msgCheckRunEmpty, displayPath, index+1))
		}
		if spec.Timeout != "" {
			if timeout, err := time.ParseDuration(spec.Timeout); err != nil || timeout <= 0 {
				refusals = append(refusals, fmt.Sprintf(msgCheckTimeoutInvalid, displayPath, index+1, spec.Timeout))
			}
		}
	}
	return refusals
}

// checkCommands gives the check commands of config.yaml, each run from the project root.
func checkCommands(specs []checkSpec) []plannedCommand {
	commands := make([]plannedCommand, 0, len(specs))
	for _, spec := range specs {
		command := plannedCommand{args: spec.Run, dir: ".", at: ".", timeout: defaultAfterTimeout}
		if spec.Timeout != "" {
			command.timeout, _ = time.ParseDuration(spec.Timeout) // checked by validateChecks
		}
		commands = append(commands, command)
	}
	return commands
}

// trial is one example to try: its plan and how refusals name it.
type trial struct {
	prefix string
	plan   writePlan
}

// tryExample writes the plan of an example into a copy of the project, runs its after commands
// and then the check commands there, and removes the copy. It gives the refusal of the first
// command that fails, with what the command printed, or "".
func (current *project) tryExample(tried trial, output io.Writer) string {
	copyRoot, err := makeCopyDirectory(current.root)
	if err != nil {
		return tried.prefix + fmt.Sprintf(msgCheckCopyFailed, err.Error())
	}
	defer os.RemoveAll(copyRoot)
	if err := copyProject(current.root, copyRoot); err != nil {
		return tried.prefix + fmt.Sprintf(msgCheckCopyFailed, err.Error())
	}
	disk, err := os.OpenRoot(copyRoot)
	if err != nil {
		return tried.prefix + fmt.Sprintf(msgCheckCopyFailed, err.Error())
	}
	defer disk.Close()
	if failure := writeFiles(disk, tried.plan); failure != nil {
		return tried.prefix + fmt.Sprintf(msgCheckCopyFailed, failure.err.Error())
	}

	for _, command := range append(append([]plannedCommand(nil), tried.plan.commands...), current.checks...) {
		var printed bytes.Buffer
		if err := runCommand(copyRoot, command, &printed); err != nil {
			_, _ = output.Write(printed.Bytes())
			return tried.prefix + fmt.Sprintf(msgCheckFailed, command, err.Error())
		}
	}
	return ""
}

// makeCopyDirectory makes an empty directory for a copy of the project at root: beside it, so a
// path out of the project, such as a replace ../lib in go.mod, leads where it does from the
// project; in the temporary directory when the parent cannot take it.
func makeCopyDirectory(root string) (string, error) {
	directory, err := os.MkdirTemp(filepath.Dir(root), "."+filepath.Base(root)+".stc-check-")
	if err == nil {
		return directory, nil
	}
	return os.MkdirTemp("", "stc-check-")
}

// copyProject copies the project at from into the empty directory to, without .git: directories,
// regular files with their permissions, and symbolic links as links.
func copyProject(from, to string) error {
	return filepath.WalkDir(from, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(from, filePath)
		if err != nil || relative == "." {
			return err
		}
		if relative == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(to, relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.Mkdir(target, info.Mode().Perm()|0o700)
		case entry.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(filePath)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case entry.Type().IsRegular():
			content, err := os.ReadFile(filePath)
			if err != nil {
				return err
			}
			return os.WriteFile(target, content, info.Mode().Perm())
		default:
			return nil
		}
	})
}
