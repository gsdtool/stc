package main

import (
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"
)

// templateSuffix marks a template file; nextTemplate at the top of a kind is printed after
// writing instead of written.
const (
	templateSuffix = ".tmpl"
	nextTemplate   = "NEXT.md" + templateSuffix
)

// missingKeyText is how text/template reports a key absent under missingkey=error. It has no typed
// error for it, so the plan finds the key in the text.
const missingKeyText = "map has no entry for key "

// plannedFile is one file the run creates: where and with what content.
type plannedFile struct {
	path    string // output path from the output directory, slash-separated and clean
	content []byte
}

// plannedUpdate is one existing file the run changes: its content when planned, which the write
// checks is still there, and its new content.
type plannedUpdate struct {
	path     string // output path from the output directory, slash-separated and clean
	original []byte
	content  []byte
	mode     fs.FileMode // permissions of the file, kept by the write
}

// writePlan is everything a run writes and prints, built before the first write to disk.
type writePlan struct {
	files   []plannedFile   // in output path order
	updates []plannedUpdate // in output path order, each with a changed content
	next    string          // executed NEXT.md.tmpl, empty without it
}

// buildPlan executes every template of kind and its path with values and checks the results
// against outputDirectory. Refusals are lines in template path order, NEXT.md.tmpl first; with any
// of them nothing is to be written.
func buildPlan(templatesDirectory, kind, outputDirectory string, values map[string]string) (writePlan, []string) {
	kindDirectory := filepath.Join(templatesDirectory, kind)
	templatePaths, err := listTemplates(kindDirectory)
	if err != nil {
		return writePlan{}, []string{fmt.Sprintf(msgTemplateUnreadable, kindDirectory, err.Error())}
	}
	if len(templatePaths) == 0 {
		return writePlan{}, []string{fmt.Sprintf(msgKindWithoutTemplates, kind, kindDirectory)}
	}

	var plan writePlan
	var refusals []string
	next, refusal := planNext(kindDirectory, values)
	if refusal != "" {
		refusals = append(refusals, refusal)
	}
	plan.next = next

	templateByPath := map[string]string{}
	updateByPath := map[string]*plannedUpdate{}
	for _, templatePath := range templatePaths {
		if target, anchor, isInsert := insertTemplate(templatePath); isInsert {
			if refusal := planInsert(kindDirectory, templatePath, target, anchor, outputDirectory, values, updateByPath); refusal != "" {
				refusals = append(refusals, refusal)
			}
			continue
		}

		file, refusal := planFile(kindDirectory, templatePath, outputDirectory, values, templateByPath)
		if refusal != "" {
			refusals = append(refusals, refusal)
			continue
		}
		plan.files = append(plan.files, file)
		templateByPath[file.path] = templatePath
	}

	slices.SortFunc(plan.files, func(first, second plannedFile) int { return strings.Compare(first.path, second.path) })
	plan.updates = finishUpdates(updateByPath)
	return plan, refusals
}

// listTemplates gives the *.tmpl files under kindDirectory as slash paths from it, in path order,
// without NEXT.md.tmpl at its top: that one is printed, not written.
func listTemplates(kindDirectory string) ([]string, error) {
	var templatePaths []string
	err := filepath.WalkDir(kindDirectory, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(filePath, templateSuffix) {
			return err
		}

		relative, err := filepath.Rel(kindDirectory, filePath)
		if err != nil {
			return fmt.Errorf("template path: %w", err)
		}
		if relative != nextTemplate {
			templatePaths = append(templatePaths, filepath.ToSlash(relative))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}

	slices.Sort(templatePaths)
	return templatePaths, nil
}

// planNext gives NEXT.md.tmpl of the kind executed with values, or its refusal line; a kind
// without it prints nothing.
func planNext(kindDirectory string, values map[string]string) (string, string) {
	source, err := os.ReadFile(filepath.Join(kindDirectory, nextTemplate))
	if errors.Is(err, fs.ErrNotExist) {
		return "", ""
	}
	if err != nil {
		return "", fmt.Sprintf(msgTemplateUnreadable, nextTemplate, err.Error())
	}
	return execute(nextTemplate, string(source), values)
}

// planFile gives the file of the template at templatePath, or its refusal line: it executes the
// template and its path with values, then checks the output path and content. templateByPath holds the templates planned before by output path.
func planFile(kindDirectory, templatePath, outputDirectory string, values, templateByPath map[string]string) (plannedFile, string) {
	source, err := os.ReadFile(filepath.Join(kindDirectory, filepath.FromSlash(templatePath)))
	if err != nil {
		return plannedFile{}, fmt.Sprintf(msgTemplateUnreadable, templatePath, err.Error())
	}
	content, refusal := execute(templatePath, string(source), values)
	if refusal != "" {
		return plannedFile{}, refusal
	}
	outputPath, refusal := execute(templatePath, strings.TrimSuffix(templatePath, templateSuffix), values)
	if refusal != "" {
		return plannedFile{}, refusal
	}

	outputPath, refusal = checkOutputPath(templatePath, outputPath)
	if refusal != "" {
		return plannedFile{}, refusal
	}
	if other, taken := templateByPath[outputPath]; taken {
		return plannedFile{}, fmt.Sprintf(msgSamePath, other, templatePath, outputPath)
	}
	if _, err := os.Lstat(filepath.Join(outputDirectory, filepath.FromSlash(outputPath))); err == nil {
		return plannedFile{}, fmt.Sprintf(msgFileExists, outputPath)
	}

	if !strings.HasSuffix(outputPath, ".go") {
		return plannedFile{path: outputPath, content: []byte(content)}, ""
	}
	formatted, err := format.Source([]byte(content))
	if err != nil {
		return plannedFile{}, fmt.Sprintf(msgInvalidGo, templatePath, outputPath, firstError(err))
	}
	return plannedFile{path: outputPath, content: formatted}, ""
}

// execute gives text run as a template named templatePath with values under their lower-case
// keys, or the refusal line of its failure.
func execute(templatePath, text string, values map[string]string) (string, string) {
	parsed, err := template.New(templatePath).Option("missingkey=error").Funcs(template.FuncMap{
		"words": words,
		"snake": snake,
		"Camel": upperCamel,
		"camel": lowerCamel,
		"base":  base,
	}).Parse(text)
	if err != nil {
		return "", fmt.Sprintf(msgTemplateParse, templatePath, err.Error())
	}

	data := map[string]string{}
	for key, value := range values {
		data[strings.ToLower(key)] = value
	}
	var result strings.Builder
	if err := parsed.Execute(&result, data); err != nil {
		return "", executionRefusal(templatePath, err, values)
	}
	return result.String(), ""
}

// executionRefusal names what a failed template needed: a missing key, the key whose value is not
// words, or else the error of text/template.
func executionRefusal(templatePath string, err error, values map[string]string) string {
	if _, quotedKey, found := strings.Cut(err.Error(), missingKeyText); found {
		if key, unquoteErr := strconv.Unquote(quotedKey); unquoteErr == nil {
			return fmt.Sprintf(msgTemplateNeedsKey, templatePath, strings.ToUpper(key), strings.ToUpper(key))
		}
	}

	if notWords, isNotWords := errors.AsType[notWordsError](err); isNotWords {
		for _, key := range slices.Sorted(maps.Keys(values)) {
			if values[key] == notWords.value {
				return fmt.Sprintf(msgTemplateNotWords, templatePath, key)
			}
		}
	}
	return fmt.Sprintf(msgTemplateFailed, templatePath, err.Error())
}

// checkOutputPath gives outputPath cleaned, or the refusal line of a path outside the output
// directory.
func checkOutputPath(templatePath, outputPath string) (string, string) {
	if !validOutputPath(outputPath) {
		return "", fmt.Sprintf(msgPathOutside, templatePath, outputPath)
	}
	return path.Clean(outputPath), ""
}

// validOutputPath says outputPath is a relative slash path that stays under the output directory,
// without empty elements, in UTF-8 and without control characters.
func validOutputPath(outputPath string) bool {
	return utf8.ValidString(outputPath) && !hasControl(outputPath) &&
		!slices.Contains(strings.Split(outputPath, "/"), "") && filepath.IsLocal(filepath.FromSlash(outputPath))
}

// firstError gives the first of the errors go/format found.
func firstError(err error) string {
	if list, isList := errors.AsType[scanner.ErrorList](err); isList && len(list) > 0 {
		return list[0].Error()
	}
	return err.Error()
}
