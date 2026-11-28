package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
)

// New files and directories get the permissions the go command and editors give files in a
// repository.
const (
	filePermission      os.FileMode = 0o644
	directoryPermission os.FileMode = 0o755
)

// errChangedSincePlan is the failure of an update whose file changed after stc read it.
var errChangedSincePlan = errors.New("the file changed while stc was running")

// writeFailure is a write that failed: the path and error of the failure, and what the undo
// could not restore or remove.
type writeFailure struct {
	path      string
	err       error
	leftovers []string
}

// writeFiles creates the missing directories of the planned files in the project, then the files,
// then replaces the files the plan updates. On a failure it restores the updated files and
// removes what this run created, newest first, and gives the failure. Every path stays inside the
// project: os.Root refuses one that a symbolic link leads out of.
func writeFiles(disk *os.Root, plan writePlan) *writeFailure {
	var created []string
	var updated []plannedUpdate
	failure := createAll(disk, plan.files, &created)
	if failure == nil {
		failure = updateAll(disk, plan.updates, &updated)
	}
	if failure == nil {
		return nil
	}

	for _, update := range slices.Backward(updated) {
		if err := replaceFile(disk, update.path, update.original, update.mode); err != nil {
			failure.leftovers = append(failure.leftovers, update.path)
		}
	}
	for _, createdPath := range slices.Backward(created) {
		if err := disk.Remove(createdPath); err != nil {
			failure.leftovers = append(failure.leftovers, createdPath)
		}
	}
	return failure
}

// createAll creates the directories and files of the plan, adding each created path to created
// before writing into it.
func createAll(disk *os.Root, files []plannedFile, created *[]string) *writeFailure {
	for _, directory := range missingDirectories(disk, files) {
		if err := disk.Mkdir(directory, directoryPermission); err != nil {
			return &writeFailure{path: directory, err: err}
		}
		*created = append(*created, directory)
	}

	for _, file := range files {
		// O_EXCL keeps a file that appeared after the plan untouched.
		output, err := disk.OpenFile(file.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePermission)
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
// while stc was running is never lost.
func updateAll(disk *os.Root, updates []plannedUpdate, updated *[]plannedUpdate) *writeFailure {
	for _, update := range updates {
		current, err := disk.ReadFile(update.path)
		if err != nil {
			return &writeFailure{path: update.path, err: err}
		}
		if !bytes.Equal(current, update.original) {
			return &writeFailure{path: update.path, err: errChangedSincePlan}
		}
		if err := replaceFile(disk, update.path, update.content, update.mode); err != nil {
			return &writeFailure{path: update.path, err: err}
		}
		*updated = append(*updated, update)
	}
	return nil
}

// replaceFile gives the file at slash path filePath of disk content and mode at once: it writes a
// temporary file beside it and renames it over the file, so a failure leaves either the old file
// or the new one.
func replaceFile(disk *os.Root, filePath string, content []byte, mode fs.FileMode) error {
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix) // never fails
	temporaryPath := path.Join(path.Dir(filePath), "."+path.Base(filePath)+".stc-"+hex.EncodeToString(suffix))
	temporary, err := disk.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePermission)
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
		err = disk.Rename(temporaryPath, filePath)
	}
	if err != nil {
		_ = disk.Remove(temporaryPath)
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}

// missingDirectories gives the parent directories of files that do not exist yet, parents before
// children.
func missingDirectories(disk *os.Root, files []plannedFile) []string {
	var missing []string
	for _, file := range files {
		for directory := path.Dir(file.path); directory != "."; directory = path.Dir(directory) {
			_, err := disk.Lstat(directory)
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
