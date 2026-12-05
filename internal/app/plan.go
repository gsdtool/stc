package app

import (
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/gsdtool/stc/internal/names"
)

// templateSuffix marks a template file.
const templateSuffix = ".tmpl"

// missingKeyText is how text/template reports a key absent under missingkey=error. It has no typed
// error for it, so the plan finds the key in the text.
const missingKeyText = "map has no entry for key "

// plannedFile is one file the run creates: where, with what content, and which template of which
// node gives it.
type plannedFile struct {
	path    string // from the project root, slash-separated and clean
	content []byte
	origin  string // the node chain and template, for a refusal of another template giving it too
}

// plannedUpdate is one existing file the run changes: its content when planned, which the write
// checks is still there, and its new content.
type plannedUpdate struct {
	path     string // from the project root, slash-separated and clean
	original []byte
	content  []byte
	mode     fs.FileMode // permissions of the file, kept by the write
}

// writePlan is everything a run writes and prints, built before the first write to disk.
type writePlan struct {
	files    []plannedFile     // in path order
	updates  []plannedUpdate   // in path order, each with a changed content
	commands []plannedCommand  // after commands in plan order, each once
	top      *node             // the tree, with what each node creates and updates and its next
	inserts  map[string]string // text inserted into files that exist, by <path>@<anchor>
}

// planner builds the plan of a node tree. Each template sees what the templates before it planned:
// an insert may go into a file created earlier in the same run.
type planner struct {
	project  *project
	files    map[string]*plannedFile
	updates  map[string]*plannedUpdate
	inserts  map[string]string
	refusals []string
}

// buildPlan plans the tree under top against the project at root. With any refusal nothing is to
// be written.
func buildPlan(current *project, top *node) (writePlan, []string) {
	planning := &planner{project: current, files: map[string]*plannedFile{}, updates: map[string]*plannedUpdate{}, inserts: map[string]string{}}
	return planning.plan(top)
}

// plan plans the tree under top.
func (current *planner) plan(top *node) (writePlan, []string) {
	current.planNode(top)
	current.refusals = append(current.refusals, current.checkStcFiles()...)

	plan := writePlan{top: top, inserts: current.inserts}
	for _, filePath := range slices.Sorted(maps.Keys(current.files)) {
		plan.files = append(plan.files, *current.files[filePath])
	}
	plan.updates = finishUpdates(current.updates)
	plan.commands = commandsOf(top)
	return plan, current.refusals
}

// planNode plans the templates of a node in path order, its next, then its includes in order.
func (current *planner) planNode(planned *node) {
	templatePaths, err := listTemplates(planned.recipe.files, planned.recipe.directory)
	if err != nil {
		current.refusals = append(current.refusals, planned.refusal(msgTemplatesUnreadable, err.Error()))
		return
	}
	if len(templatePaths) == 0 && len(planned.recipe.manifest.Include) == 0 {
		current.refusals = append(current.refusals, planned.refusal(msgRecipeEmpty, path.Dir(planned.recipe.displayPath)))
		return
	}

	next, problem := execute("next", "next", planned.recipe.manifest.Next, planned.data, planned.recipe.partials)
	if problem != "" {
		current.refusals = append(current.refusals, planned.refusal("%s", problem))
	}
	planned.next = next

	for _, templatePath := range templatePaths {
		var refusal string
		if target, anchor, isInsert := insertTemplate(templatePath); isInsert {
			refusal = current.planInsert(planned, templatePath, target, anchor)
		} else {
			refusal = current.planCreate(planned, templatePath)
		}
		if refusal != "" {
			current.refusals = append(current.refusals, planned.refusal("%s", refusal))
		}
	}
	current.planAfter(planned)
	for _, child := range planned.children {
		current.planNode(child)
	}
}

// listTemplates gives the *.tmpl files under the directory of files as slash paths from it, in
// path order.
func listTemplates(files fs.FS, directory string) ([]string, error) {
	var templatePaths []string
	err := fs.WalkDir(files, directory, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(filePath, templateSuffix) {
			return err
		}
		templatePaths = append(templatePaths, strings.TrimPrefix(filePath, directory+"/"))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}

	slices.Sort(templatePaths)
	return templatePaths, nil
}

// readTemplate gives the text of the template at templatePath of a node, and its executed path
// from the project root; skip says the path gives no file name, so the template gives no file.
func (current *planner) readTemplate(planned *node, templatePath, pathTemplate string) (text, filePath string, skip bool, refusal string) {
	subject := fmt.Sprintf("template %q", templatePath)
	source, err := fs.ReadFile(planned.recipe.files, planned.recipe.directory+"/"+templatePath)
	if err != nil {
		return "", "", false, fmt.Sprintf(msgTemplateUnreadable, templatePath, err.Error())
	}
	text, problem := executeDelimited(subject, templatePath, string(source), planned.data, planned.recipe.partials, planned.recipe.manifest.Delims)
	if problem != "" {
		return "", "", false, problem
	}
	relative, problem := execute(subject, templatePath, pathTemplate, planned.data, planned.recipe.partials)
	if problem != "" {
		return "", "", false, problem
	}

	if relative == "" || strings.HasSuffix(relative, "/") {
		return "", "", true, ""
	}
	if strings.Contains(relative, `\`) {
		// A separator on Windows only: the same recipe would give other files there.
		return "", "", false, fmt.Sprintf(msgPathBackslash, subject, relative)
	}
	if !validOutputPath(relative) {
		return "", "", false, fmt.Sprintf(msgPathOutside, subject, relative)
	}
	return text, path.Join(planned.base, path.Clean(relative)), false, ""
}

// planCreate plans the file a create template gives, or gives its refusal.
func (current *planner) planCreate(planned *node, templatePath string) string {
	subject := fmt.Sprintf("template %q", templatePath)
	content, filePath, skip, refusal := current.readTemplate(planned, templatePath, strings.TrimSuffix(templatePath, templateSuffix))
	if skip || refusal != "" {
		return refusal
	}

	if other, taken := current.files[filePath]; taken {
		return fmt.Sprintf(msgSamePath, subject, filePath, other.origin)
	}
	if refusal := current.checkPlace(planned, subject, filePath); refusal != "" {
		return refusal
	}
	for directory := path.Dir(filePath); directory != "."; directory = path.Dir(directory) {
		if other, taken := current.files[directory]; taken {
			return fmt.Sprintf(msgPathUnderFile, subject, filePath, directory, other.origin)
		}
	}
	for _, otherPath := range slices.Sorted(maps.Keys(current.files)) {
		if strings.HasPrefix(otherPath, filePath+"/") {
			return fmt.Sprintf(msgPathOverFile, subject, filePath, current.files[otherPath].origin)
		}
	}
	switch _, err := current.project.disk.Lstat(filePath); {
	case err == nil && len(planned.recipe.paramOrder) == 0:
		return fmt.Sprintf(msgFileExistsFixed, subject, filePath)
	case err == nil:
		return fmt.Sprintf(msgFileExists, subject, filePath)
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf(msgPathUnusable, subject, filePath, pathError(err))
	}

	file := &plannedFile{path: filePath, content: []byte(content), origin: planned.chain + " " + subject}
	if strings.HasSuffix(filePath, ".go") {
		// go/format takes a list of declarations too; a Go file starts with its package clause.
		if _, err := parser.ParseFile(token.NewFileSet(), "", file.content, parser.PackageClauseOnly); err != nil {
			return fmt.Sprintf(msgInvalidGo, subject, filePath, firstError(err))
		}
		formatted, err := format.Source(file.content)
		if err != nil {
			return fmt.Sprintf(msgInvalidGo, subject, filePath, firstError(err))
		}
		file.content = formatted
	}
	current.files[filePath] = file
	planned.creates = append(planned.creates, filePath)
	return ""
}

// checkStcFiles gives the refusals of the files of .stc/ the plan creates or updates that stc would
// then refuse to read: a config.yaml or recipe.yaml it refuses, and a template of a recipe without a
// recipe.yaml. A run never leaves the project in a state that stops the next one.
func (current *planner) checkStcFiles() []string {
	contents := map[string][]byte{}
	origins := map[string]string{}
	for filePath, file := range current.files {
		contents[filePath], origins[filePath] = file.content, file.origin
	}
	for filePath, update := range current.updates {
		contents[filePath] = update.content
	}
	configPath := projectDirectory + "/" + configFile
	recipesPrefix := recipesDisplay() + "/"
	var refusals []string
	for _, filePath := range slices.Sorted(maps.Keys(contents)) {
		var problems []string
		switch recipeName, rest, inRecipes := strings.Cut(strings.TrimPrefix(filePath, recipesPrefix), "/"); {
		case filePath == configPath:
			_, problems = checkConfig(configPath, contents[filePath])
		case !strings.HasPrefix(filePath, recipesPrefix) || !inRecipes:
		case rest == manifestFile:
			checked := &recipe{name: recipeName, displayPath: filePath}
			problems = checked.parse(contents[filePath])
		case origins[filePath] != "":
			manifestPath := recipesPrefix + recipeName + "/" + manifestFile
			if _, planned := contents[manifestPath]; planned {
				break
			}
			if _, err := fs.Stat(current.project.files, manifestPath); err != nil {
				refusals = append(refusals, fmt.Sprintf(msgPlannedOrphan, origins[filePath], filePath, recipeName, recipeName))
			}
		}
		for _, problem := range problems {
			refusals = append(refusals, fmt.Sprintf(msgPlannedRefused, strings.TrimPrefix(problem, "stc: ")))
		}
	}
	return refusals
}

// protectedDirectories are where a recipe of a source that is not trusted writes no file: stc's own
// files, where it could trust itself, and git's.
var protectedDirectories = []string{projectDirectory, ".git"}

// checkPlace gives the refusal of a recipe of a source that is not trusted writing into a protected
// directory, or "".
func (current *planner) checkPlace(planned *node, subject, filePath string) string {
	sourceName := planned.recipe.source
	if usable, known := current.project.sources[sourceName]; sourceName == "" || !known || usable.spec.Trust {
		return ""
	}
	top, _, _ := strings.Cut(filePath, "/")
	for _, protected := range protectedDirectories {
		if current.sameDirectory(top, protected) {
			return fmt.Sprintf(msgUntrustedPlace, subject, filePath, protected, sourceName)
		}
	}
	return ""
}

// sameDirectory says the first element of a path names the protected directory: the same name
// as a case-insensitive file system or Windows sees it, or the same directory on disk, which
// also catches a short name or a link.
func (current *planner) sameDirectory(top, protected string) bool {
	if strings.EqualFold(strings.TrimRight(top, ". "), protected) {
		return true
	}
	topInfo, topErr := current.project.disk.Stat(top)
	protectedInfo, protectedErr := current.project.disk.Stat(protected)
	return topErr == nil && protectedErr == nil && os.SameFile(topInfo, protectedInfo)
}

// pathError gives the reason of a failed file operation without the operation and path that
// os puts first, which the refusal already names.
func pathError(err error) string {
	if pathErr, isPathErr := errors.AsType[*fs.PathError](err); isPathErr {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// templateFunctions are the functions every template has.
var templateFunctions = template.FuncMap{
	"words": names.Words,
	"snake": names.Snake,
	"Camel": names.UpperCamel,
	"camel": names.LowerCamel,
	"base":  names.Base,
	"join":  strings.Join,
	"fail":  fail,
}

// failure is the error of {{fail}}: the text the recipe gives as the reason of its refusal.
type failure struct{ text string }

func (failed failure) Error() string { return failed.text }

// fail stops the template it is in: the run is refused with text, so a recipe refuses values it
// cannot take with its own words.
func fail(text string) (string, error) {
	return "", failure{text: text}
}

// parseTemplate parses text as a template with the functions of stc and the partials, which it
// can execute by name. Its error is told without the "template: " text/template puts first.
func parseTemplate(name, text string, partials map[string]string) (*template.Template, error) {
	return parseDelimited(name, text, partials, nil)
}

// parseDelimited is parseTemplate with the delimiters of recipe.yaml, nil for {{ and }}. Each partial
// keeps {{ and }}: it is parsed on its own and added to the template as a parsed tree.
func parseDelimited(name, text string, partials map[string]string, delims []string) (*template.Template, error) {
	parsed := template.New(name).Option("missingkey=error").Funcs(templateFunctions)
	for _, partial := range slices.Sorted(maps.Keys(partials)) {
		parsedPartial, err := template.New(partial).Funcs(templateFunctions).Parse(partials[partial])
		if err != nil {
			return nil, errors.New(strings.TrimPrefix(err.Error(), "template: "))
		}
		for _, defined := range parsedPartial.Templates() {
			if _, err := parsed.AddParseTree(defined.Name(), defined.Tree); err != nil {
				return nil, errors.New(strings.TrimPrefix(err.Error(), "template: "))
			}
		}
	}
	if len(delims) == 2 {
		parsed.Delims(delims[0], delims[1])
	}
	if _, err := parsed.Parse(text); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "template: "))
	}
	return parsed, nil
}

// execute gives text run as a template named name with data and the partials, or the problem of
// its failure, told of subject.
func execute(subject, name, text string, data map[string]any, partials map[string]string) (string, string) {
	return executeDelimited(subject, name, text, data, partials, nil)
}

// executeDelimited is execute with the delimiters of recipe.yaml, nil for {{ and }}.
func executeDelimited(subject, name, text string, data map[string]any, partials map[string]string, delims []string) (string, string) {
	if text == "" {
		// text/template would run a partial of the same name for an empty text.
		return "", ""
	}
	parsed, err := parseDelimited(name, text, partials, delims)
	if err != nil {
		return "", parseProblem(subject, err, text)
	}
	var result strings.Builder
	if err := parsed.Execute(&result, data); err != nil {
		return "", executionProblem(subject, name, err, data)
	}
	return result.String(), ""
}

// parseProblem gives the refusal of a template that does not parse, with a hint for a function
// that does not exist: the delims for text with ${{ of its own, else the functions of stc.
func parseProblem(subject string, err error, text string) string {
	problem := fmt.Sprintf(msgParse, subject, err.Error())
	if strings.Contains(err.Error(), "function ") && strings.HasSuffix(err.Error(), " not defined") {
		if strings.Contains(text, "${{") {
			return problem + hintDelims
		}
		return problem + hintFunctions
	}
	return problem
}

// fieldOfError is the field a failed template was at, as text/template tells it: <.info.name>.
var fieldOfError = regexp.MustCompile(` at <(\.[^>]*)>: `)

// executionProblem names what a failed template needed: the text of {{fail}}, a missing key, by
// its whole field when it is inside a value (a data or the project values), the parameter whose
// value is not words, or else the failure of text/template told by where it happened.
func executionProblem(subject, name string, err error, data map[string]any) string {
	if failed, isFailure := errors.AsType[failure](err); isFailure {
		return fmt.Sprintf(msgFailedByRecipe, subject, failed.text)
	}
	if _, quotedKey, found := strings.Cut(err.Error(), missingKeyText); found {
		if key, unquoteErr := strconv.Unquote(quotedKey); unquoteErr == nil {
			match := fieldOfError.FindStringSubmatch(err.Error())
			if match == nil || !strings.HasSuffix(match[1], "."+key) || strings.Count(match[1], ".") < 2 {
				return fmt.Sprintf(msgUsesMissing, subject, key)
			}
			field := match[1]
			if field == ".project."+key {
				return fmt.Sprintf(msgUsesMissingProject, subject, field, key)
			}
			return fmt.Sprintf(msgUsesMissingField, subject, field, strings.TrimSuffix(field, "."+key), key)
		}
	}

	if notWords, isNotWords := errors.AsType[names.NotWordsError](err); isNotWords {
		for _, key := range slices.Sorted(maps.Keys(data)) {
			if value, isString := data[key].(string); isString && value == notWords.Value {
				return fmt.Sprintf(msgNotWordsIn, subject, key)
			}
		}
	}
	return failedAt(subject, name, err)
}

// executionError is an error of text/template while it executes: the template, line and column,
// the action and the reason, as in
// template: a.tmpl:1:2: executing "a.tmpl" at <index .ops 3>: error calling index: index out of range: 3
var executionError = regexp.MustCompile(`^template: (.*):(\d+):\d+: executing "(?:[^"\\]|\\.)*" at <(.*?)>: (.*)$`)

// failedAt gives the refusal of a template that failed while it executed: the line and the action
// it failed at, in a partial when not in the template itself, and the reason in the words of the
// recipe's author, without the Go types text/template names.
func failedAt(subject, name string, err error) string {
	match := executionError.FindStringSubmatch(err.Error())
	if match == nil {
		return fmt.Sprintf(msgFailed, subject, strings.TrimPrefix(err.Error(), "template: "))
	}
	failedIn, line, action, reason := match[1], match[2], match[3], match[4]
	where := "line " + line
	if failedIn != name {
		where = fmt.Sprintf("partial %q, line %s", failedIn, line)
	}
	if !strings.HasPrefix(action, "{{") {
		action = "{{" + action + "}}"
	}
	return fmt.Sprintf(msgFailedAt, subject, where, action, executionReason(reason, match[3]))
}

// Reasons of text/template, as executionReason tells them again.
var (
	calledFunction = regexp.MustCompile(`^error calling [^:]+: (?:reflect: )?`)
	fieldOfValue   = regexp.MustCompile(`^can't evaluate field (\S+) in type .*$`)
	fieldOfNil     = regexp.MustCompile(`^nil pointer evaluating [^.]*\.(\S+)$`)
)

// executionReason gives the reason text/template tells for a failure at action in the words of a
// template: a field of a value that has no fields, a field of nothing, or the error of a function.
func executionReason(reason, action string) string {
	if match := fieldOfValue.FindStringSubmatch(reason); match != nil {
		if owner, isField := strings.CutSuffix(action, "."+match[1]); isField && strings.HasPrefix(owner, ".") {
			return fmt.Sprintf(reasonNotMapping, owner, match[1])
		}
		return fmt.Sprintf(reasonNoField, match[1])
	}
	if match := fieldOfNil.FindStringSubmatch(reason); match != nil {
		if owner, isField := strings.CutSuffix(action, "."+match[1]); isField && strings.HasPrefix(owner, ".") {
			return fmt.Sprintf(reasonNil, owner, match[1])
		}
		return fmt.Sprintf(reasonNoField, match[1])
	}
	reason = calledFunction.ReplaceAllString(reason, "")
	return strings.NewReplacer("[]interface {}", "list", "map[string]interface {}", "mapping", "interface {}", "value").Replace(reason)
}

// validOutputPath says outputPath is a relative slash path that stays under where the recipe is
// applied, without empty elements, in UTF-8 and without control characters.
func validOutputPath(outputPath string) bool {
	parts := strings.Split(outputPath, "/")
	return utf8.ValidString(outputPath) && !hasControl(outputPath) && !slices.Contains(parts, "") &&
		!slices.Contains(parts, "..") && filepath.IsLocal(filepath.FromSlash(outputPath))
}

// hasControl says text has a character from U+0000 to U+001F or U+007F.
func hasControl(text string) bool {
	return strings.ContainsFunc(text, func(char rune) bool { return char < ' ' || char == '\x7f' })
}

// firstError gives the first of the errors go/format found.
func firstError(err error) string {
	if list, isList := errors.AsType[scanner.ErrorList](err); isList && len(list) > 0 {
		return list[0].Error()
	}
	return err.Error()
}
