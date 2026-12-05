package app

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// runCheck checks every recipe of the project: its recipe.yaml, that its templates parse, that its
// includes name recipes that exist and include no recipe in a cycle; then it plans each example of
// each recipe against the project as it is, without writing. A recipe without examples is the one
// warning stc has.
func runCheck(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	update := flags.Bool("update", false, "write the expected output of every example")
	noRun := flags.Bool("no-run", false, "do not run the check commands of config.yaml")
	positional, err := parseFlags(flags, args, stdout, stderr)
	if err != nil {
		return exitOfFlags(err)
	}
	if len(positional) > 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "check", positional[0])})
	}
	current, refusals := openProject()
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	// The recipes of a source are checked in its own repository, so a project with only those has
	// nothing of its own to check.
	names := current.localRecipeNames()
	if len(current.recipeNames()) == 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgNoRecipes, recipesDisplay(), recipesDisplay())})
	}

	var recipes []*recipe
	for _, name := range names {
		loaded, loadRefusals := current.loadRecipe(name)
		refusals = append(refusals, loadRefusals...)
		if loaded == nil {
			continue
		}
		recipes = append(recipes, loaded)
		refusals = append(refusals, checkTemplates(loaded, loaded.partials)...)
		for index, include := range loaded.manifest.Include {
			switch {
			case include.Recipe == "":
			case strings.Contains(include.Recipe, sourceRecipeSep):
				if _, loadRefusals := current.loadRecipe(include.Recipe); len(loadRefusals) > 0 {
					refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgInInclude, loaded.name, index+1, strings.TrimPrefix(loadRefusals[0], "stc: ")))
				}
			case !slices.Contains(names, include.Recipe):
				refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgInInclude, loaded.name, index+1, strings.TrimPrefix(current.unknownRecipe(include.Recipe), "stc: ")))
			}
		}
	}
	refusals = append(refusals, includeCycles(recipes)...)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	var warnings []string
	examples, compared := 0, 0
	outputs := map[string][]map[string][]byte{}
	var trials []trial
	counts := map[string]int{}
	for _, checked := range recipes {
		counts[checked.name] = len(checked.manifest.Examples)
		if len(checked.manifest.Examples) == 0 {
			warnings = append(warnings, fmt.Sprintf(msgNoExamples, checked.name, checked.displayPath))
		}
		for index, example := range checked.manifest.Examples {
			examples++
			prefix := fmt.Sprintf(msgExampleRefusal, checked.name, index+1, "")
			plan, exampleRefusals := current.planExample(checked, example)
			for _, line := range exampleRefusals {
				refusals = append(refusals, prefix+strings.TrimPrefix(line, "stc: "))
			}
			if len(exampleRefusals) > 0 {
				continue
			}
			trials = append(trials, trial{prefix: prefix, plan: plan})
			output := expectedOutput(plan)
			if *update {
				outputs[checked.name] = append(outputs[checked.name], output)
				continue
			}
			display := expectedDisplay(checked.name, index+1)
			want, found, err := readExpected(filepath.Join(current.root, filepath.FromSlash(display)))
			switch {
			case err != nil:
				refusals = append(refusals, fmt.Sprintf(msgFileUnreadable, display, err.Error()))
			case found:
				compared++
				refusals = append(refusals, compareExpected(prefix, display, output, want)...)
			}
		}
	}
	if !*update {
		refusals = append(refusals, staleExpected(current.root, counts)...)
	}
	printLines(stderr, warnings)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	ranChecks := !*update && !*noRun && len(current.checks) > 0 && len(trials) > 0
	if ranChecks {
		for _, tried := range trials {
			if refusal := current.tryExample(tried, stderr); refusal != "" {
				refusals = append(refusals, refusal)
			}
		}
		if len(refusals) > 0 {
			return refuse(stderr, refusals)
		}
	}
	if *update {
		if err := writeExpected(current.root, outputs); err != nil {
			printLines(stderr, []string{fmt.Sprintf(msgExpectedFailed, err.Error())})
			return exitWriteFailure
		}
		printLines(stdout, []string{fmt.Sprintf(msgChecked, count(len(recipes), "recipe"), count(examples, "example")), fmt.Sprintf(msgWroteExpected, count(examples, "example"))})
		return exitSuccess
	}
	if compared > 0 {
		printLines(stdout, []string{fmt.Sprintf(msgCheckedExpected, count(len(recipes), "recipe"), count(examples, "example"), compared)})
	} else {
		printLines(stdout, []string{fmt.Sprintf(msgChecked, count(len(recipes), "recipe"), count(examples, "example"))})
	}
	if ranChecks {
		ran := make([]string, 0, len(current.checks))
		for _, command := range current.checks {
			ran = append(ran, command.String())
		}
		printLines(stdout, []string{fmt.Sprintf(msgCheckRan, strings.Join(ran, ", "))})
	}
	return exitSuccess
}

// checkTemplates gives the refusals of the templates of a recipe that do not parse, text or path.
func checkTemplates(checked *recipe, partials map[string]string) []string {
	templatePaths, err := listTemplates(checked.files, checked.directory)
	if err != nil {
		return []string{fmt.Sprintf("stc: %s: "+msgTemplatesUnreadable, checked.name, err.Error())}
	}
	var refusals []string
	for _, templatePath := range templatePaths {
		subject := fmt.Sprintf("template %q", templatePath)
		source, err := fs.ReadFile(checked.files, checked.directory+"/"+templatePath)
		if err != nil {
			refusals = append(refusals, fmt.Sprintf("stc: %s: "+msgTemplateUnreadable, checked.name, templatePath, err.Error()))
			continue
		}
		_, err = parseDelimited(templatePath, string(source), partials, checked.manifest.Delims)
		if err == nil {
			_, err = parseTemplate(templatePath, strings.TrimSuffix(templatePath, templateSuffix), partials)
		}
		if err != nil {
			refusals = append(refusals, "stc: "+checked.name+": "+parseProblem(subject, err, string(source)))
		}
	}
	return refusals
}

// includeCycles gives a refusal per cycle of includes among recipes, each cycle once, written from
// its recipe first in name order.
func includeCycles(recipes []*recipe) []string {
	includes := map[string][]string{}
	for _, listed := range recipes {
		for _, include := range listed.manifest.Include {
			includes[listed.name] = append(includes[listed.name], include.Recipe)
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

// planExample resolves and plans one example of a recipe where it says, the project root by default,
// and gives its refusals.
func (current *project) planExample(checked *recipe, example map[string]string) (writePlan, []string) {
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
		return writePlan{}, refusals
	}
	tree, refusals := current.resolve(checked, given, path.Clean(at), checked.name, "", "", []string{checked.name})
	if len(refusals) > 0 {
		return writePlan{}, refusals
	}
	return buildPlan(current, tree)
}
