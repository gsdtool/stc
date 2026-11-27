package app

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// runCheck checks every kind of the project: its kind.yaml, that its templates parse, that its
// includes name kinds that exist and include no kind in a cycle; then it plans each example of
// each kind against the project as it is, without writing. A kind without examples is the one
// warning stc has.
func runCheck(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "check", args[0])})
	}
	current, refusals := openProject()
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	names := current.localKindNames()
	if len(names) == 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgNoKinds, kindsDisplay(), kindsDisplay())})
	}

	var kinds []*kind
	for _, name := range names {
		loaded, loadRefusals := current.loadKind(name)
		refusals = append(refusals, loadRefusals...)
		if loaded == nil {
			continue
		}
		kinds = append(kinds, loaded)
		refusals = append(refusals, checkTemplates(loaded, loaded.partials)...)
		for index, include := range loaded.manifest.Include {
			switch {
			case include.Kind == "":
			case strings.Contains(include.Kind, sourceKindSep):
				if _, loadRefusals := current.loadKind(include.Kind); len(loadRefusals) > 0 {
					refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgInInclude, loaded.name, index+1, strings.TrimPrefix(loadRefusals[0], "stc: ")))
				}
			case !slices.Contains(names, include.Kind):
				refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgInInclude, loaded.name, index+1, strings.TrimPrefix(current.unknownKind(include.Kind), "stc: ")))
			}
		}
	}
	refusals = append(refusals, includeCycles(kinds)...)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	var warnings []string
	examples := 0
	for _, checked := range kinds {
		if len(checked.manifest.Examples) == 0 {
			warnings = append(warnings, fmt.Sprintf(msgNoExamples, checked.name, checked.displayPath))
		}
		for index, example := range checked.manifest.Examples {
			examples++
			for _, line := range current.planExample(checked, example) {
				refusals = append(refusals, fmt.Sprintf(msgExampleRefusal, checked.name, index+1, strings.TrimPrefix(line, "stc: ")))
			}
		}
	}
	printLines(stderr, warnings)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	printLines(stdout, []string{fmt.Sprintf(msgChecked, len(kinds), examples)})
	return exitSuccess
}

// checkTemplates gives the refusals of the templates of a kind that do not parse, text or path.
func checkTemplates(checked *kind, partials map[string]string) []string {
	templatePaths, err := listTemplates(checked.directory)
	if err != nil {
		return []string{fmt.Sprintf("stc: %s: "+msgTemplatesUnreadable, checked.name, err.Error())}
	}
	var refusals []string
	for _, templatePath := range templatePaths {
		subject := fmt.Sprintf("template %q", templatePath)
		source, err := os.ReadFile(filepath.Join(checked.directory, filepath.FromSlash(templatePath)))
		if err != nil {
			refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgTemplateUnreadable, checked.name, templatePath, err.Error()))
			continue
		}
		_, err = parseDelimited(templatePath, string(source), partials, checked.manifest.Delims)
		if err == nil {
			_, err = parseTemplate(templatePath, strings.TrimSuffix(templatePath, templateSuffix), partials)
		}
		if err != nil {
			refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgParse, checked.name, subject, err.Error()))
		}
	}
	return refusals
}

// includeCycles gives a refusal per cycle of includes among kinds, each cycle once, written from
// its kind first in name order.
func includeCycles(kinds []*kind) []string {
	includes := map[string][]string{}
	for _, listed := range kinds {
		for _, include := range listed.manifest.Include {
			includes[listed.name] = append(includes[listed.name], include.Kind)
		}
	}

	found := map[string]bool{}
	var refusals []string
	var walk func(start string, path []string)
	walk = func(start string, path []string) {
		last := path[len(path)-1]
		for _, next := range includes[last] {
			switch {
			case next == start:
				cycle := append(slices.Clone(path), start)
				if key := strings.Join(cycle, ">"); !found[key] && slices.Min(path) == start {
					found[key] = true
					refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgCycle, start, start, strings.Join(cycle, " > ")))
				}
			case !slices.Contains(path, next):
				walk(start, append(slices.Clone(path), next))
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(includes)) {
		walk(name, []string{name})
	}
	return refusals
}

// exampleAtKey is the key of an example that gives where it is applied, as -at does; so no
// parameter is named at.
const exampleAtKey = "at"

// planExample resolves and plans one example of a kind where it says, the project root by default,
// and gives its refusals.
func (current *project) planExample(checked *kind, example map[string]string) []string {
	given := maps.Clone(example)
	at, hasAt := given[exampleAtKey]
	delete(given, exampleAtKey)
	var refusals []string
	switch {
	case !hasAt || at == "." || at == "":
		at = "."
	case !validOutputPath(at):
		refusals = append(refusals, fmt.Sprintf(msgExampleAtInvalid, at))
	}
	for _, key := range slices.Sorted(maps.Keys(given)) {
		if !keyPattern.MatchString(key) {
			refusals = append(refusals, fmt.Sprintf(msgInvalidKey, key))
		}
	}
	if len(refusals) > 0 {
		return refusals
	}
	tree, refusals := current.resolve(checked, given, path.Clean(at), checked.name, "", "", []string{checked.name})
	if len(refusals) > 0 {
		return refusals
	}
	_, refusals = buildPlan(current, tree)
	return refusals
}
