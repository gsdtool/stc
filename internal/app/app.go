// Package app is stc: its commands, from finding the project and reading its recipes to writing the
// plan and running the after commands.
//
// Read from Run: openProject in project.go finds .stc/, reads config.yaml and the partials, and
// checks the sources against sources.lock (sources.go); loadRecipe reads and checks a recipe.yaml. A
// run of new goes in stages, each printing all its refusals and stopping before the next: the
// command line, the recipe, resolve in resolve.go (parameters, data from data.go, the tree of
// includes), buildPlan in plan.go (every template executed and checked, inserts by insert.go,
// after commands by after.go), writeFiles in write.go (written at once, undone on a failure), then
// the after commands. check.go checks every recipe, output.go prints, and the name forms of a value
// come from internal/names. Exit code 0 is success, 1 a refusal with nothing changed on disk, 2 a
// failed write, 3 a failed after command.
package app

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"
)

// The lines stc prints. What a person typed or named (arguments, keys, recipes, paths) goes quoted
// with %q, so it stands apart from the text around it and a control character in it cannot break
// the line; reference text and error texts go as they are; values given to a recipe are never
// printed. The lines of a node have no "stc: " of their own: node.refusal adds it with the chain.
const (
	msgUsage = `usage: stc <command> [arguments]

Applies the recipes of the project in .stc/recipes/: creates files and inserts text into existing
files at stc:<anchor> marker lines. stc never overwrites a file, and a refused run changes nothing.
The built-in recipes stc/init, stc/recipe and the others write .stc/ itself: in a directory without
one, stc new stc/init starts a project.

commands:
  new <recipe> [-at <dir>] [-values <file>] [-dry-run [-diff]] [-no-run] [-json] [key=value ...]
                    apply a recipe at the project root, or at <dir>; -values reads
                    parameters from a JSON or YAML file, or from stdin for -;
                    -dry-run -diff prints the changes as a unified diff;
                    -no-run skips the after commands of the recipes
  list [-json]      list the recipes, the built-in stc/ recipes last
  show <recipe> [-json]
                    show the parameters, includes, commands and examples of a recipe
  check [-update] [-no-run]
                    check every recipe and plan its examples, comparing each with
                    its expected output in .stc/expected; -update writes it;
                    then run the check commands of config.yaml with each
                    example applied in a copy of the project, unless -no-run
  fetch [-update]   fetch the sources of config.yaml and write sources.lock
  schema [recipe|config]
                    print the JSON Schema of recipe.yaml or config.yaml
  version           print the version
  help              print this help`

	// The command line.
	msgUnknownCommand     = "stc: unknown command %q: commands are new, list, show, check, fetch, schema, version and help"
	msgDiffWithoutDryRun  = "stc: -diff goes with -dry-run: it prints the changes the plan would make"
	msgExtraArgument      = "stc: %s takes no argument %q"
	msgNoRecipeArgument   = "stc: no recipe: write stc %s <recipe>; recipes: %s"
	msgNotKeyValue        = "stc: argument %q is not key=value: write, for example, name=open_appeal"
	msgInvalidKey         = "stc: key %q is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _"
	msgKeyTwice           = "stc: key %q is given twice: keep one value"
	msgControlValue       = "stc: value of %q has a control character or is not UTF-8: remove it"
	msgAtOutside          = "stc: -at %q is outside the project %q"
	msgSchemaUnknown      = "stc: no schema %q: write stc schema recipe or stc schema config"
	msgNoWorkingDirectory = "stc: the current directory cannot be read: %s"
	msgSeeHelp            = "stc: stc help gives the commands and their flags"
	msgProjectUnopenable  = "stc: the project %q cannot be opened: %s"
	msgNoProject          = "stc: no .stc directory in %q or its parents: in the project root, start one with stc new stc/init"
	msgValuesUnreadable   = "stc: -values %q cannot be read: %s"
	msgValuesInvalid      = "stc: -values %q is not JSON or YAML: %s"
	msgValuesNotMapping   = "stc: -values %q is not a mapping of parameters to values"
	msgValuesShape        = "stc: -values %q: value of %q is neither text, a number, true or false, nor a list of them"
	msgValuesItem         = "stc: -values %q: an item of %q is empty or has a comma, which a list item cannot have"
	msgValuesTwice        = "stc: key %q is given in -values and on the command line: keep one value"

	// The files of .stc/.
	msgFileUnreadable        = "stc: %s cannot be read: %s"
	msgUnknownField          = "stc: %s:%s: unknown field %q"
	msgWrongShape            = "stc: %s:%s: expected %s, found %s"
	msgYAMLInvalid           = "stc: %s: %s"
	msgYAMLInvalidAt         = "stc: %s:%s: %s"
	msgConfigKeyInvalid      = "stc: %s: key %q is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _"
	msgNoRecipes             = "stc: %s has no recipes: put a recipe in %s/<recipe>/recipe.yaml, or start one with stc new stc/recipe name=<recipe>"
	msgUnknownRecipe         = "stc: recipe %q does not exist; recipes: %s"
	msgUnknownSource         = "stc: recipe %q is of the source %q, which .stc/config.yaml does not name: add it with stc new stc/source"
	msgUnknownSourceRecipe   = "stc: the source %q has no recipe %q; its recipes: %s"
	msgRecipeWithoutManifest = "stc: recipe %q has no recipe.yaml: add %s"
	msgSourceBuiltin         = "stc: %s: source %q is the name of the recipes built into stc: choose another name"
	msgSourceNameInvalid     = "stc: %s: source %q is invalid: a name is a lowercase Latin letter followed by lowercase letters, digits and _"
	msgSourceIncomplete      = "stc: %s: source %q needs git and ref"
	msgSourceDash            = "stc: %s: source %q has a git or ref that starts with - or has a control character"
	msgLockCommitInvalid     = "stc: %s: source %q has a commit that is not a full commit hash: run stc fetch -update"
	msgSourceNotFetched      = "stc: source %q is not fetched: run stc fetch"
	msgSourceChanged         = "stc: source %q changed in config.yaml since stc fetch: run stc fetch"
	msgUntrustedData         = "stc: %s: data %q runs a command, and the source %q is not trusted: read the recipe with stc show, then add trust: true to the source %q in .stc/config.yaml"
	msgUntrustedAfter        = "stc: %s: after %d runs a command, and the source %q is not trusted: read the recipe with stc show, then add trust: true to the source %q in .stc/config.yaml"
	msgParamNameInvalid      = "stc: %s: parameter %q is invalid: a name is a lowercase Latin letter followed by lowercase letters, digits and _"
	msgParamNameReserved     = "stc: %s: parameter %q is reserved: templates already have %s"
	msgParamNameAt           = "stc: %s: parameter \"at\" is reserved: examples give where they are applied with it"
	msgParamTypeUnknown      = "stc: %s: parameter %q has unknown type %q: use string, words, list or bool"
	msgChoicesForType        = "stc: %s: parameter %q is a %s and cannot have choices"
	msgPatternInvalid        = "stc: %s: pattern of parameter %q is not a regular expression: %s"
	msgPatternForBool        = "stc: %s: parameter %q is bool, which takes no pattern"
	msgChoiceInvalid         = "stc: %s: parameter %q: choice %q: %s"
	msgDefaultInvalid        = "stc: %s: parameter %q: default: %s"
	msgIncludeWithoutRecipe  = "stc: %s: include has no recipe: add recipe: <recipe>"
	msgEachNotList           = "stc: %s: each %q is neither a list parameter, a data, nor a field of a data such as spec.ops: declare a parameter with type: list, or a data"
	msgFieldParse            = "stc: %s: %s does not parse: %s"
	msgAfterRunEmpty         = "stc: %s: after %d has no run: add run: [<command>, <argument>...]"
	msgAfterTimeoutInvalid   = "stc: %s: after %d: timeout %q is not a positive duration such as 5m"
	msgPartialParse          = "stc: %s does not parse: %s"
	msgDataNameInvalid       = "stc: %s: data %q is invalid: a name is a lowercase Latin letter followed by lowercase letters, digits and _"
	msgDataNameTaken         = "stc: %s: data %q has the name of a parameter or of %s"
	msgDataSource            = "stc: %s: data %q needs either run or file"
	msgDataTimeoutInvalid    = "stc: %s: data %q: timeout %q is not a positive duration such as 30s"
	msgInsertModeInvalid     = "stc: %s: inserts.%s is %q: write block, the text once, or lines, each line the file does not have"
	msgInsertAnchorUnused    = "stc: %s: inserts.%s names no template of the recipe: add <file>@%s.tmpl or remove it"
	msgDelimsInvalid         = "stc: %s: delims must be two different delimiters without spaces, for example [\"[[\", \"]]\"]"
	msgWithKeyInvalid        = "stc: %s: with key %q is invalid: a key is a lowercase Latin letter followed by lowercase letters, digits and _"

	// What is wrong with a value, after "parameter %q: " or "default: ".
	problemNotWords  = "the value is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal"
	problemNotBool   = "the value is not true or false"
	problemBadList   = "the value has an empty item: write items separated by commas, for example a,b"
	problemNotChoice = "the value is not one of %s"
	problemNoMatch   = "does not match the pattern %s"

	// Lines of a node.
	msgParamUndeclared      = "parameter %q is not declared; parameters: %s"
	msgParamUndeclaredNone  = "parameter %q is not declared: the recipe has no parameters"
	msgParamRequired        = "parameter %q is required: add %s=<value>"
	msgParamRequiredInclude = "parameter %q is required: add it to with of the include in recipe %q"
	msgParamValue           = "parameter %q: %s"
	msgParamControl         = "value of parameter %q has a control character or is not UTF-8"
	msgInInclude            = "include %d: %s"
	msgCycle                = "recipe %q includes itself: %s"
	msgEachNotListValue     = "include %d: each %q is not a list"
	msgAfterDirInvalid      = "after %d: dir gives a path outside the place the recipe is applied: a path must be relative, without .. and empty parts"
	msgDataRunFailed        = "data %q: %s failed: %s"
	msgDataTimeout          = "data %q: %s did not finish in %s"
	msgDataEmpty            = "data %q: %s gives no output: it must print JSON or YAML"
	msgDataNotJSON          = "data %q: the output of %s is not JSON or YAML: %s"
	msgDataFileOutside      = "data %q: file %q is outside the project: a path must be relative, without .. and empty parts"
	msgDataFileUnreadable   = "data %q: file %q cannot be read: %s"
	msgDataFileNotJSON      = "data %q: file %q is not JSON or YAML: %s"
	msgIfNotBool            = "include %d: if gives neither true nor false"
	msgAtInvalid            = "include %d: at gives a path outside the project: a path is relative to where the recipe is applied, or from the project root after /, without .. and empty parts"
	msgRecipeEmpty          = "recipe has no templates and no includes: add *.tmpl files to %s"
	msgTemplatesUnreadable  = "templates cannot be read: %s"
	msgTemplateUnreadable   = "template %q cannot be read: %s"
	msgParse                = "%s does not parse: %s"
	msgUsesMissing          = "%s uses %q, which is neither a parameter of the recipe nor a value of config.yaml"
	msgUsesMissingProject   = "%s uses %q, which config.yaml has no value for: add it with stc new stc/value key=%s value=<value>"
	msgUsesMissingField     = "%s uses %q, but %q has no %q"
	hintFunctions           = "; the functions of stc are words, snake, Camel, camel, base, join and fail, beside those of text/template"
	hintDelims              = "; for text with ${{ of its own, set delims: [\"[[\", \"]]\"] in recipe.yaml"
	msgNotWordsIn           = "%s: value of %q is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal"
	msgFailed               = "%s failed: %s"
	msgFailedByRecipe       = "%s: %s"
	msgFailedAt             = "%s failed at %s, %s: %s"
	reasonNotMapping        = "%s is not a mapping, so it has no field %q"
	reasonNil               = "%s is empty, so it has no field %q"
	reasonNoField           = "the value has no field %q"
	msgPathOutside          = "%s gives path %q outside the place the recipe is applied: a path must be relative, without .. and empty parts"
	msgSamePath             = "%s gives the file %q, which %s gives too: fix the template paths"
	msgFileExists           = "%s gives %q, which already exists: stc does not overwrite files; choose another value or remove the file yourself"
	msgFileExistsFixed      = "%s gives %q, which already exists: stc does not overwrite files; remove the file yourself to make it anew"
	msgPlannedRefused       = "stc: as this run would write it, %s"
	msgPlannedOrphan        = "stc: %s gives %q in .stc/recipes/%s, which has no recipe.yaml: start the recipe with stc new stc/recipe name=%s"
	msgPathBackslash        = "%s gives path %q with \\, which Windows takes for a separator: write / between directories"
	msgPathUnusable         = "%s gives %q, which stc cannot create there: %s"
	msgPathUnderFile        = "%s gives %q inside %q, which %s gives as a file: fix the template paths"
	msgPathOverFile         = "%s gives the file %q, which %s needs as a directory: fix the template paths"
	msgUntrustedPlace       = "%s writes %q, inside %s/: a recipe of the source %q, which is not trusted, writes no files there"
	msgInvalidGo            = "%s gives invalid Go in %q: %s"
	msgTargetMissing        = "%s inserts into %q, which does not exist and is not created before it: create the file first or fix the template path"
	msgTargetNotFile        = "%s inserts into %q, which is not a regular file"
	msgTargetUnreadable     = "%s cannot read %q: %s"
	msgNoMarker             = "%s inserts at stc:%s, but %q has no line with it: add a line with stc:%s where the text goes"
	msgManyMarkers          = "%s inserts at stc:%s, but %q has %d lines with it: keep one"
	msgMarkerInText         = "%s gives text with its own marker stc:%s: remove the marker from the template"
	msgAlreadyInserted      = "%q already has the text %s inserts: stc does not insert it twice"

	// The write and its result.
	msgWriteFailed          = "stc: writing %q failed: %s; the changes of this run are undone"
	msgWriteFailedLeftovers = "stc: writing %q failed: %s; could not undo the changes to %s; check them yourself"
	msgCreated              = "created %s"
	msgUpdated              = "updated %s"
	msgVersion              = "stc %s"
	msgRun                  = "run %s"
	msgSkip                 = "skip %s"
	msgCommandIn            = "%s in %s"
	msgAfterTimeout         = "did not finish in %s"
	msgAfterFailed          = "stc: %s failed: %s; the files of this run are kept"
	msgAfterFailedNotRun    = "stc: %s failed: %s; not run: %s; the files of this run are kept"

	// fetch.
	msgNoSources                = "no sources in .stc/config.yaml"
	msgGitMissing               = "stc: fetching sources needs git in PATH"
	msgFetchFailed              = "stc: fetching source %q failed: %s"
	msgFetched                  = "fetched %s %s at %s"
	msgCached                   = "%s %s at %s, cached"
	msgFetchedChanged           = "fetched %s %s at %s, was %s"
	msgTrustedChanged           = "%s is trusted: its recipes run these commands, new since the last commit; read them first"
	msgCommandChanged           = "  %s: %s"
	problemSourceWithoutRecipes = "the repository of %q has no .stc/recipes"
	problemCommitMismatch       = "the repository gives commit %s for %s"
	problemGit                  = "git %s: %s"
	problemIrregularFile        = "the repository has %q, a symbolic link or another file that is not regular: a source has only files and directories"

	// check.
	msgExampleRefusal      = "stc: %s example %d: %s"
	msgExampleAtInvalid    = "stc: at %q is outside the project: a path must be relative, without .. and empty parts"
	msgNoExamples          = "stc: recipe %q has no examples: add examples to %s so that stc check plans it"
	msgChecked             = "checked %s and %s"
	msgCheckRunEmpty       = "stc: %s: check %d has no run: give the command and its arguments, such as run: [go, build, ./...]"
	msgCheckTimeoutInvalid = "stc: %s: check %d has timeout %q, which is not a duration such as 5m"
	msgCheckCopyFailed     = "a copy of the project to run the checks in could not be made: %s"
	msgCheckFailed         = "with the example applied in a copy of the project, %s failed: %s"
	msgCheckRan            = "ran %s with each example applied in a copy of the project"
	msgCheckedExpected     = "checked %s and %s, %d of them against .stc/expected"
	msgWroteExpected       = "wrote the expected output of %s to .stc/expected"
	msgExpectedExtra       = "gives %q, which %s does not have: if the change is meant, run stc check -update"
	msgExpectedMissing     = "does not give %q, which %s has: if the change is meant, run stc check -update"
	msgExpectedDiffers     = "gives %q other than %s: if the change is meant, run stc check -update"
	msgExpectedStale       = "stc: %s is the expected output of no example: run stc check -update"
	msgExpectedFailed      = "stc: writing .stc/expected failed: %s"
)

// Exit codes: a refusal leaves the disk as it was, a failed write may not.
const (
	exitSuccess      = 0
	exitRefusal      = 1
	exitWriteFailure = 2
	exitAfterFailure = 3
)

// version is set at build time with
// -ldflags "-X github.com/gsdtool/stc/internal/app.version=v1.2.3"; without it the module version
// from the build information is used, as go install gives it.
var version = ""

// Run runs the command in args and gives the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printLines(stderr, []string{msgUsage})
		return exitRefusal
	}
	command, rest := args[0], args[1:]
	switch command {
	case "new":
		return runNew(rest, stdout, stderr)
	case "list":
		return runList(rest, stdout, stderr)
	case "show":
		return runShow(rest, stdout, stderr)
	case "check":
		return runCheck(rest, stdout, stderr)
	case "fetch":
		return runFetch(rest, stdout, stderr)
	case "schema":
		return runSchema(rest, stdout, stderr)
	case "version", "-version", "--version":
		printLines(stdout, []string{fmt.Sprintf(msgVersion, currentVersion())})
		return exitSuccess
	case "help", "-h", "-help", "--help":
		printLines(stdout, []string{msgUsage})
		return exitSuccess
	default:
		return refuse(stderr, []string{fmt.Sprintf(msgUnknownCommand, command)})
	}
}

// refuse prints the refusals of a stage and gives the exit code of a refusal.
func refuse(stderr io.Writer, refusals []string) int {
	printLines(stderr, refusals)
	return exitRefusal
}

// newCommand is what one run of new is asked to do.
type newCommand struct {
	recipe string
	at     string // slash path from the project root
	dryRun bool
	json   bool
	values map[string]string
}

// parseFlags reads the flags of a command anywhere among its arguments and gives the other
// arguments in order. Help asked with -h is printed to stdout; a wrong flag is printed by the flag
// package to stderr with the usage after it. Both are given as an error.
func parseFlags(flags *flag.FlagSet, args []string, stdout, stderr io.Writer) ([]string, error) {
	flags.SetOutput(stderr)
	flags.Usage = func() {}
	var positional, afterDashes []string
	if index := slices.Index(args, "--"); index >= 0 {
		// Everything after -- is an argument, as for any command line.
		args, afterDashes = args[:index], args[index+1:]
	}
	for {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				printLines(stdout, []string{msgUsage})
			} else {
				printLines(stderr, []string{msgSeeHelp}) // after the line of the flag package
			}
			return nil, fmt.Errorf("read flags: %w", err)
		}
		if flags.NArg() == 0 {
			return append(positional, afterDashes...), nil
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// exitOfFlags gives the exit code of a failed parseFlags.
func exitOfFlags(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return exitSuccess
	}
	return exitRefusal
}

// runNew applies a recipe.
func runNew(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	at := flags.String("at", "", "directory the recipe is applied at")
	valuesFile := flags.String("values", "", "JSON or YAML file of parameters, - for stdin")
	dryRun := flags.Bool("dry-run", false, "plan and print the plan, write nothing")
	noRun := flags.Bool("no-run", false, "skip the after commands")
	showDiff := flags.Bool("diff", false, "with -dry-run, print the changes as a unified diff")
	asJSON := flags.Bool("json", false, "print the result as JSON")
	positional, err := parseFlags(flags, args, stdout, stderr)
	if err != nil {
		return exitOfFlags(err)
	}
	report := reporter{stdout: stdout, stderr: stderr, json: *asJSON}
	if *showDiff && !*dryRun {
		return report.refuse([]string{msgDiffWithoutDryRun})
	}

	current, refusals := openProjectOrNot(true)
	if len(refusals) > 0 {
		return report.refuse(refusals)
	}
	command, refusals := readNewCommand(current, positional, *at, *valuesFile)
	command.dryRun, command.json = *dryRun, *asJSON
	if len(refusals) > 0 {
		return report.refuse(refusals)
	}

	top, refusals := current.loadRecipe(command.recipe)
	if len(refusals) > 0 {
		return report.refuse(refusals)
	}
	tree, refusals := current.resolve(top, command.values, command.at, top.name, "", "", []string{top.name})
	if len(refusals) > 0 {
		return report.refuse(refusals)
	}
	plan, refusals := buildPlan(current, tree)
	if len(refusals) > 0 {
		return report.refuse(refusals)
	}

	if command.dryRun {
		report.printPlan(plan, *showDiff)
		return exitSuccess
	}
	if failure := writeFiles(current.disk, plan); failure != nil {
		report.failWrite(failure.String())
		return exitWriteFailure
	}
	return report.finish(current.root, plan, *noRun)
}

// readNewCommand reads the recipe, -at, -values and key=value values of new.
func readNewCommand(current *project, positional []string, at, valuesFile string) (newCommand, []string) {
	command := newCommand{at: "."}
	var refusals []string
	if len(positional) == 0 || strings.Contains(positional[0], "=") {
		refusals = append(refusals, current.noRecipeArgument("new"))
	} else {
		command.recipe, positional = positional[0], positional[1:]
	}

	if at != "" {
		absolute, err := filepath.Abs(at)
		relative, relErr := filepath.Rel(current.root, absolute)
		if err != nil || relErr != nil || (relative != "." && !filepath.IsLocal(relative)) {
			refusals = append(refusals, fmt.Sprintf(msgAtOutside, at, current.root))
		} else {
			command.at = filepath.ToSlash(relative)
		}
	}

	values, valueRefusals := readValues(positional)
	refusals = append(refusals, valueRefusals...)
	if valuesFile != "" {
		fileValues, fileRefusals := readValuesFile(valuesFile)
		refusals = append(refusals, fileRefusals...)
		for _, key := range slices.Sorted(maps.Keys(fileValues)) {
			if _, given := values[key]; given {
				refusals = append(refusals, fmt.Sprintf(msgValuesTwice, key))
				continue
			}
			values[key] = fileValues[key]
		}
	}
	command.values = values
	return command, refusals
}

// noRecipeArgument gives the refusal of a command without its recipe.
func (current *project) noRecipeArgument(command string) string {
	names := current.recipeNames()
	if len(names) == 0 {
		return fmt.Sprintf(msgNoRecipes, recipesDisplay(), recipesDisplay())
	}
	return fmt.Sprintf(msgNoRecipeArgument, command, strings.Join(names, ", "))
}

// readValues reads key=value arguments into values by key.
func readValues(args []string) (map[string]string, []string) {
	values := map[string]string{}
	given := map[string]bool{}
	var refusals []string
	for _, arg := range args {
		key, value, isKeyValue := strings.Cut(arg, "=")
		switch {
		case !isKeyValue:
			refusals = append(refusals, fmt.Sprintf(msgNotKeyValue, arg))
		case !keyPattern.MatchString(key):
			refusals = append(refusals, fmt.Sprintf(msgInvalidKey, key))
		case given[key]:
			refusals = append(refusals, fmt.Sprintf(msgKeyTwice, key))
		case hasControl(value) || !utf8.ValidString(value):
			refusals = append(refusals, fmt.Sprintf(msgControlValue, key))
		default:
			values[key] = value
		}
		if isKeyValue {
			given[key] = true
		}
	}
	return values, refusals
}

// runList lists the recipes of the project.
func runList(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the recipes as JSON")
	positional, err := parseFlags(flags, args, stdout, stderr)
	if err != nil {
		return exitOfFlags(err)
	}
	if len(positional) > 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "list", positional[0])})
	}
	current, refusals := openProjectOrNot(true)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	var recipes []*recipe
	for _, name := range append(current.recipeNames(), current.sourceRecipeNames(true)...) {
		loaded, loadRefusals := current.loadRecipe(name)
		refusals = append(refusals, loadRefusals...)
		if loaded != nil {
			recipes = append(recipes, loaded)
		}
	}
	// The recipes that load are listed, and the refusals of the others follow on stderr; a source
	// the run cannot use is told without failing the list.
	printRecipes(stdout, recipes, *asJSON)
	for _, sourceName := range slices.Sorted(maps.Keys(current.sources)) {
		if problem := current.sources[sourceName].problem; problem != "" {
			printLines(stderr, []string{problem})
		}
	}
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	return exitSuccess
}

// runShow shows one recipe.
func runShow(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("show", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the recipe as JSON")
	positional, err := parseFlags(flags, args, stdout, stderr)
	if err != nil {
		return exitOfFlags(err)
	}
	current, refusals := openProjectOrNot(true)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	switch {
	case len(positional) == 0:
		return refuse(stderr, []string{current.noRecipeArgument("show")})
	case len(positional) > 1:
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "show", positional[1])})
	}

	loaded, refusals := current.loadRecipe(positional[0])
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	printRecipe(stdout, loaded, *asJSON)
	return exitSuccess
}

// runSchema prints the JSON Schema of recipe.yaml or config.yaml.
func runSchema(args []string, stdout, stderr io.Writer) int {
	which := "recipe"
	switch {
	case len(args) > 1:
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "schema", args[1])})
	case len(args) == 1:
		which = args[0]
	}
	switch which {
	case "recipe":
		printLines(stdout, []string{strings.TrimSuffix(recipeSchema, "\n")})
	case "config":
		printLines(stdout, []string{strings.TrimSuffix(configSchema, "\n")})
	default:
		return refuse(stderr, []string{fmt.Sprintf(msgSchemaUnknown, which)})
	}
	return exitSuccess
}

// currentVersion gives the version stc was built with, or devel for a build from a work tree.
func currentVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "devel"
}

// printLines writes lines, each ended by a newline. A failed write to a terminal has nowhere to be
// reported, so its error is dropped.
func printLines(output io.Writer, lines []string) {
	for _, line := range lines {
		_, _ = io.WriteString(output, line+"\n")
	}
}

// count gives n with noun, in the plural unless n is 1.
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// quotedList gives paths quoted and joined by ", ".
func quotedList(paths []string) string {
	quoted := make([]string, 0, len(paths))
	for _, listedPath := range paths {
		quoted = append(quoted, fmt.Sprintf("%q", listedPath))
	}
	return strings.Join(quoted, ", ")
}
