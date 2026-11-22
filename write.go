package main

import (
	"fmt"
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

// writeFailure is a write that failed: the path and error of the failure, and what the rollback
// could not remove.
type writeFailure struct {
	path      string
	err       error
	leftovers []string
}

// writeFiles creates the missing directories of files under outputDirectory, then the files. On a
// failure it removes what this run created, newest first, and gives the failure.
func writeFiles(outputDirectory string, files []plannedFile) *writeFailure {
	var created []string
	failure := createAll(outputDirectory, files, &created)
	if failure == nil {
		return nil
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
