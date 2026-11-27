package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The expected output of the examples of a kind: stc check -update writes, for example n of kind
// k, .stc/expected/k/n/ with each file the example creates at its path and, for each existing file
// it inserts into, <path>@<anchor> with the text inserted there; stc check compares the plan of
// each example with its directory. An insert keeps only its text, so the expected output does not
// change as the file it goes into grows.
const expectedDirectory = "expected"

// expectedDisplay is the directory of the expected output of an example as lines name it, or of
// a kind for example 0.
func expectedDisplay(kindName string, example int) string {
	display := projectDirectory + "/" + expectedDirectory + "/" + kindName
	if example > 0 {
		display += "/" + strconv.Itoa(example)
	}
	return display
}

// expectedOutput gives what a plan is compared by: content by path from the project root, the
// files it creates and the text of its inserts into existing files.
func expectedOutput(plan writePlan) map[string][]byte {
	output := map[string][]byte{}
	for _, file := range plan.files {
		output[file.path] = file.content
	}
	for key, text := range plan.inserts {
		output[key] = []byte(text)
	}
	return output
}

// readExpected reads the directory of an example; found is false when it has none.
func readExpected(directory string) (output map[string][]byte, found bool, err error) {
	if info, statErr := os.Stat(directory); errors.Is(statErr, fs.ErrNotExist) {
		return nil, false, nil
	} else if statErr != nil || !info.IsDir() {
		return nil, true, fmt.Errorf("not a directory: %v", statErr)
	}
	output = map[string][]byte{}
	err = filepath.WalkDir(directory, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(directory, filePath)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(filePath)
		output[filepath.ToSlash(relative)] = content
		return err
	})
	return output, true, err
}

// compareExpected gives the lines of each difference between the output of an example and its
// expected output: a refusal line per file after prefix, with the diff of a changed file under it.
func compareExpected(prefix, display string, got, want map[string][]byte) []string {
	all := maps.Clone(got)
	maps.Copy(all, want)
	var lines []string
	for _, filePath := range slices.Sorted(maps.Keys(all)) {
		gotContent, gives := got[filePath]
		wantContent, expected := want[filePath]
		switch {
		case !expected:
			lines = append(lines, prefix+fmt.Sprintf(msgExpectedExtra, filePath, display))
		case !gives:
			lines = append(lines, prefix+fmt.Sprintf(msgExpectedMissing, filePath, display))
		case !bytes.Equal(gotContent, wantContent):
			expectedPath := display + "/" + filePath
			lines = append(lines, prefix+fmt.Sprintf(msgExpectedDiffers, filePath, expectedPath))
			diff := unifiedDiff(expectedPath, filePath, wantContent, gotContent)
			for line := range strings.SplitSeq(strings.TrimSuffix(diff, "\n"), "\n") {
				lines = append(lines, "  "+line)
			}
		}
	}
	return lines
}

// writeExpected replaces .stc/expected/ with the output of every example, by kind and number.
func writeExpected(root string, outputs map[string][]map[string][]byte) error {
	directory := filepath.Join(root, projectDirectory, expectedDirectory)
	if err := os.RemoveAll(directory); err != nil {
		return fmt.Errorf("remove %s: %w", expectedDirectory, err)
	}
	for kindName, examples := range outputs {
		for index, output := range examples {
			exampleDirectory := filepath.Join(directory, kindName, strconv.Itoa(index+1))
			if err := os.MkdirAll(exampleDirectory, 0o755); err != nil {
				return fmt.Errorf("create %s: %w", exampleDirectory, err)
			}
			for filePath, content := range output {
				full := filepath.Join(exampleDirectory, filepath.FromSlash(filePath))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					return fmt.Errorf("create %s: %w", path.Dir(filePath), err)
				}
				if err := os.WriteFile(full, content, 0o644); err != nil {
					return fmt.Errorf("write %s: %w", filePath, err)
				}
			}
		}
	}
	return nil
}

// staleExpected gives a line for each directory of .stc/expected/ that is no example of a kind.
func staleExpected(root string, examples map[string]int) []string {
	directory := filepath.Join(root, projectDirectory, expectedDirectory)
	kinds, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	var lines []string
	for _, kindEntry := range kinds {
		count, isKind := examples[kindEntry.Name()]
		if !isKind || !kindEntry.IsDir() {
			lines = append(lines, fmt.Sprintf(msgExpectedStale, expectedDisplay(kindEntry.Name(), 0)))
			continue
		}
		numbers, _ := os.ReadDir(filepath.Join(directory, kindEntry.Name()))
		for _, numberEntry := range numbers {
			if number, err := strconv.Atoi(numberEntry.Name()); err != nil || number < 1 || number > count || !numberEntry.IsDir() {
				lines = append(lines, fmt.Sprintf(msgExpectedStale, expectedDisplay(kindEntry.Name(), 0)+"/"+numberEntry.Name()))
			}
		}
	}
	return lines
}
