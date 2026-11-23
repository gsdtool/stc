package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// New files and directories get the permissions the go command and editors give files in a
// repository.
const (
	filePermission      os.FileMode = 0o644
	directoryPermission os.FileMode = 0o755
)

// errChangedSincePlan is the failure of an update whose file changed after bop read it.
var errChangedSincePlan = errors.New("the file changed while bop was running")

// writeFailure is a write that failed: the path and error of the failure, and what the undo
// could not restore or remove.
type writeFailure struct {
	path      string
	err       error
	leftovers []string
}

// writeFiles creates the missing directories of the planned files under outputDirectory, then the
// files, then replaces the files the plan updates. On a failure it restores the updated files and
// removes what this run created, newest first, and gives the failure.
func writeFiles(outputDirectory string, plan writePlan) *writeFailure {
	var created []string
	var updated []plannedUpdate
	failure := createAll(outputDirectory, plan.files, &created)
	if failure == nil {
		failure = updateAll(outputDirectory, plan.updates, &updated)
	}
	if failure == nil {
		return nil
	}

	for _, update := range slices.Backward(updated) {
		if err := replaceFile(filepath.Join(outputDirectory, filepath.FromSlash(update.path)), update.original, update.mode); err != nil {
			failure.leftovers = append(failure.leftovers, update.path)
		}
	}
	for _, createdPath := range slices.Backward(created) {
		if err := os.Remove(filepath.Join(outputDirectory, filepath.FromSlash(createdPath))); err != nil {
			failure.leftovers = append(failure.leftovers, createdPath)
		}
	}
	return failure
}

// createAll creates the directories and files of the plan, adding each created path to created
// before writing into it.
func createAll(outputDirectory string, files []plannedFile, created *[]string) *writeFailure {
	for _, directory := range missingDirectories(outputDirectory, files) {
		if err := os.Mkdir(filepath.Join(outputDirectory, filepath.FromSlash(directory)), directoryPermission); err != nil {
			return &writeFailure{path: directory, err: err}
		}
		*created = append(*created, directory)
	}

	for _, file := range files {
		// O_EXCL keeps a file that appeared after the plan untouched.
		output, err := os.OpenFile(filepath.Join(outputDirectory, filepath.FromSlash(file.path)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePermission)
		if err != nil {
			return &writeFailure{path: file.path, err: err}
		}
		*created = append(*created, file.path)

		_, err = output.Write(file.content)
		if closeErr := output.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return &writeFailure{path: file.path, err: err}
		}
	}
	return nil
}

// updateAll replaces the content of each planned update, adding each replaced file to updated. A
// file whose content is no longer the one planned is left untouched, so a change made by hand
// while bop was running is never lost.
func updateAll(outputDirectory string, updates []plannedUpdate, updated *[]plannedUpdate) *writeFailure {
	for _, update := range updates {
		fullPath := filepath.Join(outputDirectory, filepath.FromSlash(update.path))
		current, err := os.ReadFile(fullPath)
		if err != nil {
			return &writeFailure{path: update.path, err: err}
		}
		if !bytes.Equal(current, update.original) {
			return &writeFailure{path: update.path, err: errChangedSincePlan}
		}
		if err := replaceFile(fullPath, update.content, update.mode); err != nil {
			return &writeFailure{path: update.path, err: err}
		}
		*updated = append(*updated, update)
	}
	return nil
}

// replaceFile gives the file at fullPath content and mode at once: it writes a temporary file
// beside it and renames it over the file, so a failure leaves either the old file or the new one.
func replaceFile(fullPath string, content []byte, mode fs.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(fullPath), "."+filepath.Base(fullPath)+".bop-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	_, err = temporary.Write(content)
	if err == nil {
		err = temporary.Chmod(mode)
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary.Name(), fullPath)
	}
	if err != nil {
		_ = os.Remove(temporary.Name())
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}

// missingDirectories gives the parent directories of files that do not exist yet, parents before
// children.
func missingDirectories(outputDirectory string, files []plannedFile) []string {
	var missing []string
	for _, file := range files {
		for directory := path.Dir(file.path); directory != "."; directory = path.Dir(directory) {
			_, err := os.Lstat(filepath.Join(outputDirectory, filepath.FromSlash(directory)))
			if err == nil || slices.Contains(missing, directory) {
				break
			}
			missing = append(missing, directory)
		}
	}

	slices.Sort(missing)
	return missing
}

// String gives the stderr line of the failure.
func (failure *writeFailure) String() string {
	if len(failure.leftovers) == 0 {
		return fmt.Sprintf(msgWriteFailed, failure.path, failure.err.Error())
	}
	return fmt.Sprintf(msgWriteFailedLeftovers, failure.path, failure.err.Error(), quotedList(failure.leftovers))
}
