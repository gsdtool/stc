package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// An insert template is named <file>@<anchor>.tmpl. Its text goes into the existing <file> just
// above the one line that has the marker bop:<anchor>, so the marker stays below everything
// inserted at it and the next insert lands after the last one.
const (
	anchorSeparator = "@"
	markerPrefix    = "bop:"
)

// anchorPattern is the grammar of an anchor. Its characters are also the ones that may not touch
// a marker, so bop:route never matches inside bop:routes.
var anchorPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// insertTemplate says whether templatePath is an insert template and gives the template path of
// its target file and its anchor.
func insertTemplate(templatePath string) (string, string, bool) {
	name := strings.TrimSuffix(templatePath, templateSuffix)
	directory, base := path.Split(name)
	at := strings.LastIndex(base, anchorSeparator)
	if at <= 0 || !anchorPattern.MatchString(base[at+len(anchorSeparator):]) {
		return "", "", false
	}
	return directory + base[:at], base[at+len(anchorSeparator):], true
}

// markerPattern matches a line that has the marker of anchor, in any comment syntax.
func markerPattern(anchor string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)(?:^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(markerPrefix+anchor) + `(?:[^A-Za-z0-9_-]|$)`)
}

// planInsert executes the insert template at templatePath and its target path with values, and
// inserts the text into the content of the target planned so far, reading the file the first time
// a template names it. It gives the refusal line of the template, or "".
func planInsert(kindDirectory, templatePath, target, anchor, outputDirectory string, values map[string]string, updateByPath map[string]*plannedUpdate) string {
	source, err := os.ReadFile(filepath.Join(kindDirectory, filepath.FromSlash(templatePath)))
	if err != nil {
		return fmt.Sprintf(msgTemplateUnreadable, templatePath, err.Error())
	}
	text, refusal := execute(templatePath, string(source), values)
	if refusal != "" {
		return refusal
	}
	outputPath, refusal := execute(templatePath, target, values)
	if refusal != "" {
		return refusal
	}
	outputPath, refusal = checkOutputPath(templatePath, outputPath)
	if refusal != "" {
		return refusal
	}

	update, known := updateByPath[outputPath]
	if !known {
		update, refusal = readTarget(templatePath, outputDirectory, outputPath)
		if refusal != "" {
			return refusal
		}
		updateByPath[outputPath] = update
	}
	if strings.TrimSpace(text) == "" {
		// A template may give nothing, as with {{if}}: there is nothing to insert.
		return ""
	}

	content, refusal := insertAtMarker(update, templatePath, anchor, text)
	if refusal != "" {
		return refusal
	}
	if strings.HasSuffix(outputPath, ".go") {
		if _, err := format.Source(content); err != nil {
			return fmt.Sprintf(msgInvalidGo, templatePath, outputPath, firstError(err))
		}
	}
	update.content = content
	return ""
}

// readTarget reads the existing regular file an insert template names.
func readTarget(templatePath, outputDirectory, outputPath string) (*plannedUpdate, string) {
	fullPath := filepath.Join(outputDirectory, filepath.FromSlash(outputPath))
	info, err := os.Lstat(fullPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Sprintf(msgTargetMissing, templatePath, outputPath)
	case err != nil:
		return nil, fmt.Sprintf(msgTargetUnreadable, templatePath, outputPath, err.Error())
	case !info.Mode().IsRegular():
		return nil, fmt.Sprintf(msgTargetNotFile, templatePath, outputPath)
	}

	original, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Sprintf(msgTargetUnreadable, templatePath, outputPath, err.Error())
	}
	return &plannedUpdate{path: outputPath, original: original, content: original, mode: info.Mode().Perm()}, ""
}

// insertAtMarker gives the planned content of update with text inserted above the marker line of
// anchor. Every line of text that is not blank gets the indentation of the marker line, and the
// lines end as the marker line does, so text in a nested block or a CRLF file fits in.
func insertAtMarker(update *plannedUpdate, templatePath, anchor, text string) ([]byte, string) {
	marker := markerPattern(anchor)
	if marker.MatchString(text) {
		return nil, fmt.Sprintf(msgMarkerInText, templatePath, anchor)
	}

	content := string(update.content)
	lines := strings.SplitAfter(content, "\n")
	var markerLines []int
	for index, line := range lines {
		if marker.MatchString(line) {
			markerLines = append(markerLines, index)
		}
	}
	switch len(markerLines) {
	case 0:
		return nil, fmt.Sprintf(msgNoMarker, templatePath, anchor, update.path, anchor)
	case 1:
	default:
		return nil, fmt.Sprintf(msgManyMarkers, templatePath, anchor, update.path, len(markerLines))
	}

	markerLine := lines[markerLines[0]]
	indentation := markerLine[:len(markerLine)-len(strings.TrimLeft(markerLine, " \t"))]
	lineEnd := "\n"
	if strings.HasSuffix(markerLine, "\r\n") {
		lineEnd = "\r\n"
	}
	block := textBlock(text, indentation, lineEnd)
	if strings.HasPrefix(content, block) || strings.Contains(content, "\n"+block) {
		return nil, fmt.Sprintf(msgAlreadyInserted, update.path, templatePath)
	}

	var result strings.Builder
	for index, line := range lines {
		if index == markerLines[0] {
			result.WriteString(block)
		}
		result.WriteString(line)
	}
	return []byte(result.String()), ""
}

// textBlock gives text as whole lines ended by lineEnd, the lines that are not blank indented.
func textBlock(text, indentation, lineEnd string) string {
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var block strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			block.WriteString(indentation)
			block.WriteString(line)
		}
		block.WriteString(lineEnd)
	}
	return block.String()
}

// finishUpdates gives the updates that change their file, in output path order. A Go file that
// was in go/format form stays in it; one that was not is left as written, apart from the insert.
func finishUpdates(updateByPath map[string]*plannedUpdate) []plannedUpdate {
	var updates []plannedUpdate
	for _, outputPath := range slices.Sorted(maps.Keys(updateByPath)) {
		update := *updateByPath[outputPath]
		if bytes.Equal(update.content, update.original) {
			continue
		}
		if strings.HasSuffix(outputPath, ".go") {
			if formattedOriginal, err := format.Source(update.original); err == nil && bytes.Equal(formattedOriginal, update.original) {
				if formatted, err := format.Source(update.content); err == nil {
					update.content = formatted
				}
			}
		}
		updates = append(updates, update)
	}
	return updates
}
