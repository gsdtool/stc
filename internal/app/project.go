package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/gsdtool/stc/internal/names"
)

// The files of a project: .stc/ holds config.yaml and one directory per recipe in recipes/, each with
// its recipe.yaml.
const (
	projectDirectory = ".stc"
	configFile       = "config.yaml"
	recipesDirectory = "recipes"
	partialsDir      = "partials"
	manifestFile     = "recipe.yaml"
)

// Parameter types of recipe.yaml.
const (
	typeString = "string"
	typeWords  = "words"
	typeList   = "list"
	typeBool   = "bool"
)

// keyPattern is the grammar of a key, the same on the command line, in recipe.yaml and in config.yaml.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// reservedKeys are names templates already have: the project values, and the item of an each.
var reservedKeys = []string{"project", "item", "index"}

// project is the directory with .stc/ that a run works in, with its configuration.
type project struct {
	root     string             // directory on disk that holds .stc/
	files    fs.FS              // the files under root
	disk     *os.Root           // root, for the files a run reads and writes outside .stc/
	missing  bool               // no .stc/ was found: root is the working directory, for built-in recipes
	values   map[string]string  // values of config.yaml, {{.project.<key>}} in templates
	partials map[string]string  // texts of .stc/partials/, by name: path without .tmpl
	sources  map[string]*source // sources of config.yaml, by name
	recipes  map[string]*recipe // recipes loaded so far, by name: source/recipe for a recipe of a source
	checks   []plannedCommand   // check of config.yaml: what stc check runs with each example applied
}

// findProject gives the nearest directory from directory up that has .stc/, or "".
func findProject(directory string) string {
	for {
		if info, err := os.Stat(filepath.Join(directory, projectDirectory)); err == nil && info.IsDir() {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return ""
		}
		directory = parent
	}
}

// configDocument is config.yaml.
type configDocument struct {
	Values  map[string]string     `yaml:"values"`
	Sources map[string]sourceSpec `yaml:"sources"`
	Check   []checkSpec           `yaml:"check"`
}

// openProject finds the project from the current directory and reads its config.yaml.
func openProject() (*project, []string) {
	return openProjectOrNot(false)
}

// openProjectOrNot is openProject that, with orNot and no .stc/ found, gives the working directory
// as a project without recipes of its own: the built-in recipes start a project there.
func openProjectOrNot(orNot bool) (*project, []string) {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return nil, []string{fmt.Sprintf(msgNoWorkingDirectory, err.Error())}
	}
	root := findProject(workingDirectory)
	if root == "" && !orNot {
		return nil, []string{fmt.Sprintf(msgNoProject, workingDirectory)}
	}

	current := &project{root: root, missing: root == "", values: map[string]string{}, sources: builtinSources(), recipes: map[string]*recipe{}}
	if current.missing {
		current.root = workingDirectory
	}
	if current.disk, err = os.OpenRoot(current.root); err != nil {
		return nil, []string{fmt.Sprintf(msgProjectUnopenable, current.root, err.Error())}
	}
	current.files = os.DirFS(current.root)
	if current.missing {
		current.partials = map[string]string{}
		return current, nil
	}
	partials, refusals := readPartials(current.files)
	if len(refusals) > 0 {
		return nil, refusals
	}
	current.partials = partials
	source, err := os.ReadFile(filepath.Join(root, projectDirectory, configFile))
	if errors.Is(err, fs.ErrNotExist) {
		return current, nil
	}
	displayPath := projectDirectory + "/" + configFile
	if err != nil {
		return nil, []string{fmt.Sprintf(msgFileUnreadable, displayPath, err.Error())}
	}
	config, refusals := checkConfig(displayPath, source)
	if len(refusals) > 0 {
		return nil, refusals
	}
	maps.Copy(current.values, config.Values)
	current.checks = checkCommands(config.Check)
	return current, current.readSources(config.Sources)
}

// checkConfig decodes config.yaml at displayPath and gives the refusals of its values and sources.
func checkConfig(displayPath string, source []byte) (configDocument, []string) {
	var config configDocument
	if refusals := decodeStrict(displayPath, source, &config); len(refusals) > 0 {
		return config, refusals
	}
	var refusals []string
	for _, key := range slices.Sorted(maps.Keys(config.Values)) {
		if !keyPattern.MatchString(key) {
			refusals = append(refusals, fmt.Sprintf(msgConfigKeyInvalid, displayPath, key))
		}
	}
	refusals = append(refusals, validateChecks(displayPath, config.Check)...)
	return config, append(refusals, checkSources(displayPath, config.Sources)...)
}

// readPartials reads the templates of .stc/partials/ of files by name, and refuses one that does
// not parse.
func readPartials(files fs.FS) (map[string]string, []string) {
	directory := projectDirectory + "/" + partialsDir
	if _, err := fs.Stat(files, directory); errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	templatePaths, err := listTemplates(files, directory)
	if err != nil {
		return nil, []string{fmt.Sprintf(msgFileUnreadable, projectDirectory+"/"+partialsDir, err.Error())}
	}
	partials := map[string]string{}
	var refusals []string
	for _, templatePath := range templatePaths {
		displayPath := projectDirectory + "/" + partialsDir + "/" + templatePath
		source, err := fs.ReadFile(files, directory+"/"+templatePath)
		if err != nil {
			refusals = append(refusals, fmt.Sprintf(msgFileUnreadable, displayPath, err.Error()))
			continue
		}
		name := strings.TrimSuffix(templatePath, templateSuffix)
		if _, err := parseTemplate(name, string(source), nil); err != nil {
			refusals = append(refusals, fmt.Sprintf(msgPartialParse, displayPath, err.Error()))
			continue
		}
		partials[name] = string(source)
	}
	return partials, refusals
}

// recipeNames gives the names of the recipes a run can use in name order: those of the project, the
// directories in .stc/recipes/ that have a recipe.yaml, then those of the fetched sources. The built-in
// recipes are not among them: stc list shows them apart.
func (current *project) recipeNames() []string {
	return append(current.localRecipeNames(), current.sourceRecipeNames(false)...)
}

// localRecipeNames gives the names of the recipes of the project itself, in name order.
func (current *project) localRecipeNames() []string {
	if current.missing {
		return nil
	}
	return recipesIn(current.files, recipesDisplay())
}

// recipesDisplay is the recipes directory as refusals name it.
func recipesDisplay() string {
	return projectDirectory + "/" + recipesDirectory
}

// unknownRecipe gives the refusal line of a recipe that is not in the project, or not in its source.
func (current *project) unknownRecipe(name string) string {
	if sourceName, recipeName := splitRecipeName(name); sourceName != "" {
		usable, known := current.sources[sourceName]
		switch {
		case !known:
			return fmt.Sprintf(msgUnknownSource, name, sourceName)
		case usable.problem == "":
			recipeNames := recipesIn(usable.files, recipesDisplay())
			for index, recipeName := range recipeNames {
				recipeNames[index] = sourceName + sourceRecipeSep + recipeName
			}
			return fmt.Sprintf(msgUnknownSourceRecipe, sourceName, recipeName, strings.Join(recipeNames, ", "))
		}
	}
	names := current.recipeNames()
	if len(names) == 0 {
		return fmt.Sprintf(msgNoRecipes, recipesDisplay(), recipesDisplay())
	}
	return fmt.Sprintf(msgUnknownRecipe, name, strings.Join(names, ", "))
}

// recipe is a loaded recipe.yaml with the directory of its templates.
type recipe struct {
	name        string // source/recipe for a recipe of a source
	source      string // the source of the recipe, "" for a recipe of the project
	partials    map[string]string
	files       fs.FS  // of the project or the source the recipe is in
	directory   string // of the recipe in files, a slash path
	displayPath string // of recipe.yaml, as refusals name it
	manifest    manifest
	paramOrder  []string // parameter names in the order recipe.yaml declares them
	dataOrder   []string // data names in the order recipe.yaml declares them
	lines       *yaml.Node
}

// manifest is recipe.yaml.
type manifest struct {
	Description string               `yaml:"description"`
	Params      map[string]paramSpec `yaml:"params"`
	Data        map[string]dataSpec  `yaml:"data"`
	Include     []includeSpec        `yaml:"include"`
	After       []afterSpec          `yaml:"after"`
	Next        string               `yaml:"next"`
	Examples    []map[string]string  `yaml:"examples"`
	Delims      []string             `yaml:"delims"`  // of the text of the templates, nil for {{ and }}
	Inserts     map[string]string    `yaml:"inserts"` // how text goes in at an anchor, by anchor
}

// How an insert template puts its text in at its marker.
const (
	insertBlock = "block" // the text as one block, refused when the file has it already
	insertLines = "lines" // each line the file does not have yet
)

// paramSpec is one parameter of recipe.yaml.
type paramSpec struct {
	Help    string   `yaml:"help"`
	Type    string   `yaml:"type"`
	Choices []string `yaml:"choices"`
	Pattern string   `yaml:"pattern"` // a regular expression the whole value, or each item, matches
	Default *string  `yaml:"default"`
}

// compiledPattern gives the pattern of the parameter as a regular expression of the whole value,
// nil when it has none.
func (spec paramSpec) compiledPattern() (*regexp.Regexp, error) {
	if spec.Pattern == "" {
		return nil, nil
	}
	if _, err := regexp.Compile(spec.Pattern); err != nil {
		return nil, fmt.Errorf("compile pattern: %w", err)
	}
	return regexp.MustCompile(`^(?:` + spec.Pattern + `)$`), nil
}

// dataSpec is one data of recipe.yaml: values read from a command's output or from a file.
type dataSpec struct {
	Run     []string `json:"run,omitempty"     yaml:"run"`
	File    string   `json:"file,omitempty"    yaml:"file"`
	Timeout string   `json:"timeout,omitempty" yaml:"timeout"`
}

// includeSpec is one include of recipe.yaml.
type includeSpec struct {
	Recipe string            `json:"recipe"           yaml:"recipe"`
	At     string            `json:"at,omitempty"   yaml:"at"`
	Each   string            `json:"each,omitempty" yaml:"each"`
	If     string            `json:"if,omitempty"   yaml:"if"`
	With   map[string]string `json:"with,omitempty" yaml:"with"`
}

// paramType gives the type of a parameter, string when recipe.yaml gives none.
func (spec paramSpec) paramType() string {
	if spec.Type == "" {
		return typeString
	}
	return spec.Type
}

// loadRecipe gives the recipe named name, reading and checking its recipe.yaml the first time.
func (current *project) loadRecipe(name string) (*recipe, []string) {
	if loaded, found := current.recipes[name]; found {
		return loaded, nil
	}
	sourceName, recipeName := splitRecipeName(name)
	if recipeName == "." || strings.HasPrefix(name, sourceRecipeSep) || !filepath.IsLocal(recipeName) || strings.ContainsAny(recipeName, `/\`) {
		return nil, []string{current.unknownRecipe(name)}
	}
	files, directory := current.files, recipesDisplay()+"/"+recipeName
	displayPath := directory + "/" + manifestFile
	partials := current.partials
	if sourceName == "" && current.missing {
		return nil, []string{fmt.Sprintf(msgNoProject, current.root)}
	}
	if sourceName != "" {
		var refusals []string
		if files, displayPath, partials, refusals = current.sourceRecipePlace(sourceName, recipeName); len(refusals) > 0 {
			return nil, refusals
		}
	}
	source, err := fs.ReadFile(files, directory+"/"+manifestFile)
	if errors.Is(err, fs.ErrNotExist) {
		if info, statErr := fs.Stat(files, directory); statErr == nil && info.IsDir() {
			return nil, []string{fmt.Sprintf(msgRecipeWithoutManifest, name, displayPath)}
		}
		return nil, []string{current.unknownRecipe(name)}
	}
	if err != nil {
		return nil, []string{fmt.Sprintf(msgFileUnreadable, displayPath, err.Error())}
	}

	loaded := &recipe{name: name, source: sourceName, partials: partials, files: files, directory: directory, displayPath: displayPath}
	if refusals := loaded.parse(source); len(refusals) > 0 {
		return nil, refusals
	}
	current.recipes[name] = loaded
	return loaded, nil
}

// parse decodes recipe.yaml from source into the recipe and validates it.
func (loaded *recipe) parse(source []byte) []string {
	if refusals := decodeStrict(loaded.displayPath, source, &loaded.manifest); len(refusals) > 0 {
		return refusals
	}
	var document yaml.Node
	if err := yaml.Unmarshal(source, &document); err == nil && len(document.Content) > 0 {
		loaded.lines = document.Content[0]
	}
	loaded.paramOrder = loaded.keysInOrder("params", slices.Sorted(maps.Keys(loaded.manifest.Params)))
	loaded.dataOrder = loaded.keysInOrder("data", slices.Sorted(maps.Keys(loaded.manifest.Data)))
	return loaded.validate()
}

// keysInOrder gives the keys of the mapping at field of recipe.yaml in the order they are written,
// or sorted when the order cannot be read.
func (loaded *recipe) keysInOrder(field string, sorted []string) []string {
	mapping := loaded.node(field)
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return sorted
	}
	var keys []string
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		keys = append(keys, mapping.Content[index].Value)
	}
	return keys
}

// node gives the node of recipe.yaml at the path of mapping keys and sequence indexes, or nil.
func (loaded *recipe) node(path ...any) *yaml.Node {
	current := loaded.lines
	for _, step := range path {
		if current == nil {
			return nil
		}
		switch step := step.(type) {
		case string:
			var next *yaml.Node
			if current.Kind == yaml.MappingNode {
				for index := 0; index+1 < len(current.Content); index += 2 {
					if current.Content[index].Value == step {
						next = current.Content[index+1]
					}
				}
			}
			current = next
		case int:
			if current.Kind != yaml.SequenceNode || step >= len(current.Content) {
				return nil
			}
			current = current.Content[step]
		}
	}
	return current
}

// at gives the position "path:line" of the field at path, the line of its key when the path ends
// in one, or the path alone when recipe.yaml has no such field.
func (loaded *recipe) at(path ...any) string {
	found := loaded.node(path...)
	if found == nil {
		return loaded.displayPath
	}
	line := found.Line
	if key, isKey := path[len(path)-1].(string); isKey {
		if mapping := loaded.node(path[:len(path)-1]...); mapping != nil && mapping.Kind == yaml.MappingNode {
			for index := 0; index+1 < len(mapping.Content); index += 2 {
				if mapping.Content[index].Value == key {
					line = mapping.Content[index].Line
				}
			}
		}
	}
	return fmt.Sprintf("%s:%d", loaded.displayPath, line)
}

// validate checks what recipe.yaml declares, before any value is given.
func (loaded *recipe) validate() []string {
	var refusals []string
	for _, name := range loaded.paramOrder {
		spec := loaded.manifest.Params[name]
		position := loaded.at("params", name)
		switch {
		case !keyPattern.MatchString(name):
			refusals = append(refusals, fmt.Sprintf(msgParamNameInvalid, position, name))
			continue
		case slices.Contains(reservedKeys, name):
			refusals = append(refusals, fmt.Sprintf(msgParamNameReserved, position, name, strings.Join(reservedKeys, ", ")))
			continue
		case name == exampleAtKey:
			refusals = append(refusals, fmt.Sprintf(msgParamNameAt, position))
			continue
		}
		paramType := spec.paramType()
		if !slices.Contains([]string{typeString, typeWords, typeList, typeBool}, paramType) {
			refusals = append(refusals, fmt.Sprintf(msgParamTypeUnknown, loaded.at("params", name, "type"), name, spec.Type))
			continue
		}
		if _, err := spec.compiledPattern(); err != nil {
			refusals = append(refusals, fmt.Sprintf(msgPatternInvalid, loaded.at("params", name, "pattern"), name, strings.TrimPrefix(errors.Unwrap(err).Error(), "error parsing regexp: ")))
			continue
		}
		if spec.Pattern != "" && paramType == typeBool {
			refusals = append(refusals, fmt.Sprintf(msgPatternForBool, loaded.at("params", name, "pattern"), name))
			continue
		}
		if len(spec.Choices) > 0 && (paramType == typeList || paramType == typeBool) {
			refusals = append(refusals, fmt.Sprintf(msgChoicesForType, loaded.at("params", name, "choices"), name, paramType))
			continue
		}
		for _, choice := range spec.Choices {
			if problem := checkValue(spec, choice, false); problem != "" {
				refusals = append(refusals, fmt.Sprintf(msgChoiceInvalid, loaded.at("params", name, "choices"), name, choice, problem))
			}
		}
		if spec.Default != nil {
			if problem := checkValue(spec, *spec.Default, true); problem != "" {
				refusals = append(refusals, fmt.Sprintf(msgDefaultInvalid, loaded.at("params", name, "default"), name, problem))
			}
		}
	}

	refusals = append(refusals, loaded.validateData()...)
	refusals = append(refusals, loaded.validateAfter()...)

	for index, include := range loaded.manifest.Include {
		position := loaded.at("include", index)
		if include.Recipe == "" {
			refusals = append(refusals, fmt.Sprintf(msgIncludeWithoutRecipe, position))
		}
		if include.Each != "" {
			// A list parameter, a data, or a field of a data: spec.ops.
			name, field, hasField := strings.Cut(include.Each, ".")
			spec, isParam := loaded.manifest.Params[name]
			_, isData := loaded.manifest.Data[name]
			valid := false
			switch {
			case isData:
				valid = !hasField || !slices.Contains(strings.Split(field, "."), "")
			case isParam:
				valid = spec.paramType() == typeList && !hasField
			}
			if !valid {
				refusals = append(refusals, fmt.Sprintf(msgEachNotList, loaded.at("include", index, "each"), include.Each))
			}
		}
		for _, field := range []struct{ name, text string }{{"at", include.At}, {"if", include.If}} {
			if _, err := parseTemplate(field.name, field.text, nil); err != nil {
				refusals = append(refusals, fmt.Sprintf(msgFieldParse, loaded.at("include", index, field.name), field.name, err.Error()))
			}
		}
		for _, key := range slices.Sorted(maps.Keys(include.With)) {
			if !keyPattern.MatchString(key) {
				refusals = append(refusals, fmt.Sprintf(msgWithKeyInvalid, loaded.at("include", index, "with", key), key))
			} else if _, err := parseTemplate(key, include.With[key], nil); err != nil {
				refusals = append(refusals, fmt.Sprintf(msgFieldParse, loaded.at("include", index, "with", key), "with."+key, err.Error()))
			}
		}
	}
	if _, err := parseTemplate("next", loaded.manifest.Next, nil); err != nil {
		refusals = append(refusals, fmt.Sprintf(msgFieldParse, loaded.at("next"), "next", err.Error()))
	}
	refusals = append(refusals, loaded.validateInserts()...)
	if delims := loaded.manifest.Delims; delims != nil {
		if len(delims) != 2 || delims[0] == "" || delims[1] == "" || delims[0] == delims[1] ||
			strings.ContainsFunc(delims[0]+delims[1], unicode.IsSpace) {
			refusals = append(refusals, fmt.Sprintf(msgDelimsInvalid, loaded.at("delims")))
		}
	}
	return refusals
}

// validateInserts checks inserts of recipe.yaml: each an anchor of an insert template of the recipe,
// when its templates can be read, with a mode stc knows.
func (loaded *recipe) validateInserts() []string {
	var anchors []string
	if loaded.files != nil {
		templatePaths, err := listTemplates(loaded.files, loaded.directory)
		if err != nil {
			return nil // the plan refuses templates that cannot be read
		}
		for _, templatePath := range templatePaths {
			if _, anchor, isInsert := insertTemplate(templatePath); isInsert && !slices.Contains(anchors, anchor) {
				anchors = append(anchors, anchor)
			}
		}
	}
	var refusals []string
	for _, anchor := range slices.Sorted(maps.Keys(loaded.manifest.Inserts)) {
		position := loaded.at("inserts", anchor)
		switch mode := loaded.manifest.Inserts[anchor]; {
		case mode != insertBlock && mode != insertLines:
			refusals = append(refusals, fmt.Sprintf(msgInsertModeInvalid, position, anchor, mode))
		case loaded.files != nil && !slices.Contains(anchors, anchor):
			refusals = append(refusals, fmt.Sprintf(msgInsertAnchorUnused, position, anchor, anchor))
		}
	}
	return refusals
}

// validateData checks the data of recipe.yaml: names, one source each, templates that parse and a
// timeout that is a duration.
func (loaded *recipe) validateData() []string {
	var refusals []string
	for _, name := range loaded.dataOrder {
		spec := loaded.manifest.Data[name]
		position := loaded.at("data", name)
		_, isParam := loaded.manifest.Params[name]
		switch {
		case !keyPattern.MatchString(name):
			refusals = append(refusals, fmt.Sprintf(msgDataNameInvalid, position, name))
			continue
		case isParam || slices.Contains(reservedKeys, name):
			refusals = append(refusals, fmt.Sprintf(msgDataNameTaken, position, name, strings.Join(reservedKeys, ", ")))
			continue
		case (len(spec.Run) == 0) == (spec.File == ""):
			refusals = append(refusals, fmt.Sprintf(msgDataSource, position, name))
			continue
		}
		if spec.Timeout != "" {
			if timeout, err := time.ParseDuration(spec.Timeout); err != nil || timeout <= 0 {
				refusals = append(refusals, fmt.Sprintf(msgDataTimeoutInvalid, loaded.at("data", name, "timeout"), name, spec.Timeout))
			}
		}
		for _, text := range append(slices.Clone(spec.Run), spec.File) {
			if _, err := parseTemplate(name, text, nil); err != nil {
				refusals = append(refusals, fmt.Sprintf(msgFieldParse, position, "data."+name, err.Error()))
				break
			}
		}
	}
	return refusals
}

// checkValue gives what is wrong with value for spec, or "". A default may be an empty list.
func checkValue(spec paramSpec, value string, isDefault bool) string {
	switch spec.paramType() {
	case typeWords:
		if _, err := names.Split(value); err != nil {
			return problemNotWords
		}
	case typeBool:
		if value != "true" && value != "false" {
			return problemNotBool
		}
	case typeList:
		if _, ok := splitList(value); !ok && !(isDefault && value == "") {
			return problemBadList
		}
	}
	if len(spec.Choices) > 0 && !slices.Contains(spec.Choices, value) {
		return fmt.Sprintf(problemNotChoice, strings.Join(spec.Choices, ", "))
	}
	if pattern, err := spec.compiledPattern(); err == nil && pattern != nil {
		items := []string{value}
		if spec.paramType() == typeList {
			items, _ = splitList(value)
		}
		for _, item := range items {
			if !pattern.MatchString(item) {
				return fmt.Sprintf(problemNoMatch, spec.Pattern)
			}
		}
	}
	return ""
}

// splitList gives the items of a comma-separated list, trimmed; ok is false for an empty item.
func splitList(value string) ([]string, bool) {
	if value == "" {
		return []string{}, true
	}
	items := strings.Split(value, ",")
	for index, item := range items {
		items[index] = strings.TrimSpace(item)
		if items[index] == "" {
			return nil, false
		}
	}
	return items, true
}

// yamlFieldError and yamlTypeError are the errors of the YAML decoder worth rewording: they name Go
// types, which mean nothing to the writer of the file.
var (
	yamlFieldError = regexp.MustCompile(`^line (\d+): field (\S+) not found in type \S+$`)
	yamlTypeError  = regexp.MustCompile(`^line (\d+): cannot unmarshal !!(\w+)(?: .*)? into (\S+)$`)
)

// yamlLine is the line a YAML error starts with.
var yamlLine = regexp.MustCompile(`^line (\d+): (.*)$`)

// decodeStrict decodes source into target, refusing unknown fields, and gives a refusal line per
// problem, each with the file and line as path:line.
func decodeStrict(displayPath string, source []byte, target any) []string {
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	decoder.KnownFields(true)
	err := decoder.Decode(target)
	if err == nil || errors.Is(err, io.EOF) { // an empty file is an empty document
		return nil
	}
	problems := []string{strings.TrimPrefix(err.Error(), "yaml: ")}
	if typeErr, isType := errors.AsType[*yaml.TypeError](err); isType && len(typeErr.Errors) > 0 {
		problems = typeErr.Errors
	}
	refusals := make([]string, 0, len(problems))
	for _, problem := range problems {
		if match := yamlFieldError.FindStringSubmatch(problem); match != nil {
			refusals = append(refusals, fmt.Sprintf(msgUnknownField, displayPath, match[1], match[2]))
			continue
		}
		if match := yamlTypeError.FindStringSubmatch(problem); match != nil {
			refusals = append(refusals, fmt.Sprintf(msgWrongShape, displayPath, match[1], yamlShape(match[3]), yamlTag(match[2])))
			continue
		}
		if match := yamlLine.FindStringSubmatch(problem); match != nil {
			refusals = append(refusals, fmt.Sprintf(msgYAMLInvalidAt, displayPath, match[1], match[2]))
			continue
		}
		refusals = append(refusals, fmt.Sprintf(msgYAMLInvalid, displayPath, problem))
	}
	return refusals
}

// yamlTag names a YAML tag for the writer of the file.
func yamlTag(tag string) string {
	switch tag {
	case "seq":
		return "a list"
	case "map":
		return "a mapping"
	default:
		return "a single value"
	}
}

// yamlShape names the Go type the decoder wanted as a YAML shape.
func yamlShape(goType string) string {
	switch {
	case strings.HasPrefix(goType, "map["), strings.Contains(goType, "."): // a map or a struct of stc
		return "a mapping"
	case strings.HasPrefix(goType, "[]"):
		return "a list"
	default:
		return "a single value"
	}
}
