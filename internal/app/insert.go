package app

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// An insert template is named <file>@<anchor>.tmpl. Its text goes into <file> just above the one
// line that has the marker stc:<anchor>, so the marker stays below everything inserted at it and
// the next insert lands after the last one.
const (
	anchorSeparator = "@"
	markerPrefix    = "stc:"
)

// anchorPattern is the grammar of an anchor. Its characters are also the ones that may not touch
// a marker, so stc:route never matches inside stc:routes.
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

// planInsert inserts the text of an insert template into its target as planned so far: a file
// created earlier in the run, a file updated earlier in the run, or else the file on disk. It
// gives the refusal of the template, or "".
func (current *planner) planInsert(planned *node, templatePath, target, anchor string) string {
	subject := fmt.Sprintf("template %q", templatePath)
	text, filePath, skip, refusal := current.readTemplate(planned, templatePath, target)
	if skip || refusal != "" {
		return refusal
	}

	if refusal := current.checkPlace(planned, subject, filePath); refusal != "" {
		return refusal
	}
	created, isCreated := current.files[filePath]
	update, isUpdated := current.updates[filePath]
	var content []byte
	switch {
	case isCreated:
		content = created.content
	case isUpdated:
		content = update.content
	default:
		update, refusal = current.readTarget(subject, filePath)
		if refusal != "" {
			return refusal
		}
		current.updates[filePath] = update
		content = update.content
	}
	if planned.recipe.manifest.Inserts[anchor] == insertLines {
		text = missingLines(content, text)
	}
	if strings.TrimSpace(text) == "" {
		// A template may give nothing, as with {{if}}, or only lines the file has: there is
		// nothing to insert.
		return ""
	}

	inserted, refusal := insertAtMarker(content, filePath, subject, anchor, text)
	if refusal != "" {
		return refusal
	}
	if strings.HasSuffix(filePath, ".go") {
		formatted, err := format.Source(inserted)
		if err != nil {
			return fmt.Sprintf(msgInvalidGo, subject, filePath, firstError(err))
		}
		if isCreated {
			// A file stc creates is in go/format form, and stays in it.
			inserted = formatted
		}
	}
	if isCreated {
		created.content = inserted
	} else {
		update.content = inserted
		current.inserts[filePath+anchorSeparator+anchor] += textBlock(text, "", "\n")
	}
	if !slices.Contains(planned.updates, filePath) {
		planned.updates = append(planned.updates, filePath)
	}
	return ""
}

// readTarget reads the existing regular file an insert template names.
func (current *planner) readTarget(subject, filePath string) (*plannedUpdate, string) {
	disk := current.project.disk
	info, err := disk.Lstat(filePath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Sprintf(msgTargetMissing, subject, filePath)
	case err != nil:
		return nil, fmt.Sprintf(msgTargetUnreadable, subject, filePath, pathError(err))
	case !info.Mode().IsRegular():
		return nil, fmt.Sprintf(msgTargetNotFile, subject, filePath)
	}

	original, err := disk.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Sprintf(msgTargetUnreadable, subject, filePath, pathError(err))
	}
	return &plannedUpdate{path: filePath, original: original, content: original, mode: info.Mode().Perm()}, ""
}

// insertAtMarker gives content with text inserted above the marker line of anchor. Every line of
// text that is not blank gets the indentation of the marker line, and the lines end as the marker
// line does, so text in a nested block or a CRLF file fits in.
func insertAtMarker(content []byte, filePath, subject, anchor, text string) ([]byte, string) {
	marker := markerPattern(anchor)
	if marker.MatchString(text) {
		return nil, fmt.Sprintf(msgMarkerInText, subject, anchor)
	}

	lines := strings.SplitAfter(string(content), "\n")
	var markerLines []int
	for index, line := range lines {
		if marker.MatchString(line) {
			markerLines = append(markerLines, index)
		}
	}
	switch len(markerLines) {
	case 0:
		return nil, fmt.Sprintf(msgNoMarker, subject, anchor, filePath, anchor)
	case 1:
	default:
		return nil, fmt.Sprintf(msgManyMarkers, subject, anchor, filePath, len(markerLines))
	}

	markerLine := lines[markerLines[0]]
	indentation := markerLine[:len(markerLine)-len(strings.TrimLeft(markerLine, " \t"))]
	lineEnd := "\n"
	// A marker on the last line, without a line end, takes the line end of the file.
	if strings.HasSuffix(markerLine, "\r\n") || (!strings.HasSuffix(markerLine, "\n") && strings.Contains(string(content), "\r\n")) {
		lineEnd = "\r\n"
	}
	block := textBlock(text, indentation, lineEnd)
	if strings.HasPrefix(string(content), block) || strings.Contains(string(content), "\n"+block) {
		return nil, fmt.Sprintf(msgAlreadyInserted, filePath, subject)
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

// missingLines gives the lines of text that are not blank and that content does not have, each
// once; a line is compared without the spaces around it, so indentation does not matter.
func missingLines(content []byte, text string) string {
	present := map[string]bool{}
	for line := range strings.SplitSeq(string(content), "\n") {
		present[strings.TrimSpace(line)] = true
	}
	var missing strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || present[trimmed] {
			continue
		}
		present[trimmed] = true
		missing.WriteString(strings.TrimRight(line, "\r"))
		missing.WriteString("\n")
	}
	return missing.String()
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

// finishUpdates gives the updates that change their file, in path order. A Go file that was in
// go/format form stays in it; one that was not is left as written, apart from the insert.
func finishUpdates(updateByPath map[string]*plannedUpdate) []plannedUpdate {
	var updates []plannedUpdate
	for _, filePath := range slices.Sorted(maps.Keys(updateByPath)) {
		update := *updateByPath[filePath]
		if bytes.Equal(update.content, update.original) {
			continue
		}
		if strings.HasSuffix(filePath, ".go") {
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
