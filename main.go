// Command stc (standard template construction) is a scaffolding tool: from the templates of one
// kind and KEY=VALUE values it creates new files, inserts text into existing files at marker lines,
// and prints what is left to do by hand. It never overwrites a file, so a file written by hand is
// never spoiled. It knows nothing about the project that calls it: every path, name and kind comes
// from the templates directory and the command line.
//
// Read from run: the values and flags are checked, then the kind, then the templates; a refusal at
// one stage prints all its lines and stops before the next. buildPlan in plan.go executes every
// template and its path and checks the output before anything is written; insert.go places the
// text of insert templates at their markers; writeFiles in write.go writes the plan and undoes the
// run on a failure; names.go gives the name forms of a value. Exit code 0 is success, 1 a refusal
// with nothing changed on disk, 2 a failed write.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"
)

// The lines stc prints. What a person typed or named (arguments, keys, kinds, paths) goes quoted
// with %q, so it stands apart from the text around it and a control character in it cannot break
// the line; reference text and error texts go as they are; values are never printed.
const (
	msgUsage = `usage: stc -templates <dir> [-out <dir>] KIND=<kind> [KEY=VALUE ...]

Creates the files of one kind from templates and inserts text into existing files at
stc:<anchor> marker lines. stc never overwrites a file, and a refused run changes nothing.

  -templates <dir>  templates directory, one subdirectory per kind
  -out <dir>        directory the output paths start from (default ".")
  -version          print the version and exit`
	msgNoTemplatesFlag      = "stc: no templates directory: add -templates <dir>"
	msgNotKeyValue          = "stc: argument %q is not KEY=VALUE: write, for example, NAME=open_appeal"
	msgInvalidKey           = "stc: key %q is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _"
	msgKeyTwice             = "stc: key %q is given twice: keep one value"
	msgControlValue         = "stc: value of %q has a control character or is not UTF-8: remove it"
	msgNoOutputDirectory    = "stc: output directory %q does not exist: check -out"
	msgNoTemplatesDirectory = "stc: templates directory %q does not exist: check -templates"
	msgNoKind               = "stc: no kind: add KIND=<kind>; kinds: %s"
	msgNoKindNoKinds        = "stc: no kind, and %q has no kinds: put templates in %s/<kind>/"
	msgUnknownKind          = "stc: kind %q is not in %q; kinds: %s"
	msgUnknownKindNoKinds   = "stc: kind %q does not exist, and %q has no kinds: put templates in %s/<kind>/"
	msgKindWithoutTemplates = "stc: kind %q has no templates: put *.tmpl files in %q"
	msgTemplateUnreadable   = "stc: template %q cannot be read: %s"
	msgTemplateParse        = "stc: template %q does not parse: %s"
	msgTemplateNeedsKey     = "stc: template %q needs %q: add %s=<value>"
	msgTemplateNotWords     = "stc: template %q: value of %q is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal"
	msgTemplateFailed       = "stc: template %q failed: %s"
	msgPathOutside          = "stc: template %q gives path %q outside the output directory: a path must be relative, without .. and empty parts"
	msgSamePath             = "stc: templates %q and %q give the same file %q: fix the template paths"
	msgFileExists           = "stc: file %q already exists: stc does not overwrite files; choose another value or remove the file yourself"
	msgInvalidGo            = "stc: template %q gives invalid Go in %q: %s"
	msgTargetMissing        = "stc: template %q inserts into %q, which does not exist: create the file first or fix the template path"
	msgTargetNotFile        = "stc: template %q inserts into %q, which is not a regular file"
	msgTargetUnreadable     = "stc: template %q cannot read %q: %s"
	msgNoMarker             = "stc: template %q inserts at stc:%s, but %q has no line with it: add a line with stc:%s where the text goes"
	msgManyMarkers          = "stc: template %q inserts at stc:%s, but %q has %d lines with it: keep one"
	msgMarkerInText         = "stc: template %q gives text with its own marker stc:%s: remove the marker from the template"
	msgAlreadyInserted      = "stc: %q already has the text template %q inserts: stc does not insert it twice"
	msgWriteFailed          = "stc: writing %q failed: %s; the changes of this run are undone"
	msgWriteFailedLeftovers = "stc: writing %q failed: %s; could not undo the changes to %s; check them yourself"
	msgCreated              = "created %s"
	msgUpdated              = "updated %s"
	msgVersion              = "stc %s"
)

// Exit codes: a refusal leaves the disk as it was, a failed write may not.
const (
	exitSuccess      = 0
	exitRefusal      = 1
	exitWriteFailure = 2
)

// version is set at release build time with -ldflags "-X main.version=v1.2.3"; without it the
// module version from the build information is used, as go install gives it.
var version = ""

// kindKey is the value that selects the kind; stc treats every other key alike.
const kindKey = "KIND"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run creates the files of one kind from args and gives the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	command, refusals, parseErr := readCommandLine(args, stdout, stderr)
	switch {
	case errors.Is(parseErr, flag.ErrHelp):
		return exitSuccess
	case parseErr != nil:
		return exitRefusal
	case command.showVersion:
		printLines(stdout, []string{fmt.Sprintf(msgVersion, currentVersion())})
		return exitSuccess
	case len(refusals) > 0:
		return refuse(stderr, refusals)
	}

	kind := command.values[kindKey]
	if refusals := checkKind(command.templatesDirectory, kind); len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	plan, refusals := buildPlan(command.templatesDirectory, kind, command.outputDirectory, command.values)
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	if failure := writeFiles(command.outputDirectory, plan); failure != nil {
		printLines(stderr, []string{failure.String()})
		return exitWriteFailure
	}

	printSummary(stdout, plan)
	return exitSuccess
}

// refuse prints the refusals of a stage and gives the exit code of a refusal.
func refuse(stderr io.Writer, refusals []string) int {
	printLines(stderr, refusals)
	return exitRefusal
}

// commandLine is what one run is asked to do.
type commandLine struct {
	templatesDirectory string
	outputDirectory    string
	values             map[string]string // by key as written, KIND among them
	showVersion        bool
}

// readCommandLine reads the flags and KEY=VALUE values of args. Help asked with -h is printed to
// stdout; a wrong flag is printed by the flag package to stderr with the usage after it. Both are
// given as an error; the other refusals are lines.
func readCommandLine(args []string, stdout, stderr io.Writer) (commandLine, []string, error) {
	flags := flag.NewFlagSet("stc", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {}
	templatesDirectory := flags.String("templates", "", "templates directory, one subdirectory per kind")
	outputDirectory := flags.String("out", ".", "directory the output paths start from")
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		usageOutput := stderr
		if errors.Is(err, flag.ErrHelp) {
			usageOutput = stdout
		}
		printLines(usageOutput, []string{msgUsage})
		return commandLine{}, nil, fmt.Errorf("read flags: %w", err)
	}
	if *showVersion {
		return commandLine{showVersion: true}, nil, nil
	}

	var refusals []string
	if *templatesDirectory == "" {
		refusals = append(refusals, msgNoTemplatesFlag)
	}
	if info, err := os.Stat(*outputDirectory); err != nil || !info.IsDir() {
		refusals = append(refusals, fmt.Sprintf(msgNoOutputDirectory, *outputDirectory))
	}
	values, valueRefusals := readValues(flags.Args())
	command := commandLine{
		templatesDirectory: *templatesDirectory,
		outputDirectory:    *outputDirectory,
		values:             values,
	}
	return command, append(refusals, valueRefusals...), nil
}

// keyPattern is the grammar of a key: it has no character that needs escaping in a line.
var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// readValues reads KEY=VALUE arguments into values by key.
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

// hasControl says text has a character from U+0000 to U+001F or U+007F.
func hasControl(text string) bool {
	return strings.ContainsFunc(text, func(char rune) bool { return char < ' ' || char == '\x7f' })
}

// checkKind checks that the templates directory exists and has kind as a subdirectory.
func checkKind(templatesDirectory, kind string) []string {
	entries, err := os.ReadDir(templatesDirectory)
	if err != nil {
		return []string{fmt.Sprintf(msgNoTemplatesDirectory, templatesDirectory)}
	}

	var kinds []string
	for _, entry := range entries {
		if entry.IsDir() {
			kinds = append(kinds, entry.Name())
		}
	}
	kindList := strings.Join(kinds, ", ")
	switch {
	case slices.Contains(kinds, kind):
		return nil
	case kind == "" && len(kinds) > 0:
		return []string{fmt.Sprintf(msgNoKind, kindList)}
	case kind == "":
		return []string{fmt.Sprintf(msgNoKindNoKinds, templatesDirectory, templatesDirectory)}
	case len(kinds) > 0:
		return []string{fmt.Sprintf(msgUnknownKind, kind, templatesDirectory, kindList)}
	default:
		return []string{fmt.Sprintf(msgUnknownKindNoKinds, kind, templatesDirectory, templatesDirectory)}
	}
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

// printSummary prints a line per created or updated file in path order, then the executed
// NEXT.md.tmpl after an empty line.
func printSummary(stdout io.Writer, plan writePlan) {
	type summaryLine struct{ path, text string }
	summary := make([]summaryLine, 0, len(plan.files)+len(plan.updates))
	for _, file := range plan.files {
		summary = append(summary, summaryLine{file.path, fmt.Sprintf(msgCreated, file.path)})
	}
	for _, update := range plan.updates {
		summary = append(summary, summaryLine{update.path, fmt.Sprintf(msgUpdated, update.path)})
	}
	slices.SortFunc(summary, func(first, second summaryLine) int { return strings.Compare(first.path, second.path) })

	lines := make([]string, 0, len(summary)+1)
	for _, line := range summary {
		lines = append(lines, line.text)
	}
	if plan.next != "" {
		lines = append(lines, "\n"+strings.TrimSuffix(plan.next, "\n"))
	}
	printLines(stdout, lines)
}

// printLines writes lines, each ended by a newline. A failed write to a terminal has nowhere to be
// reported, so its error is dropped.
func printLines(output io.Writer, lines []string) {
	for _, line := range lines {
		_, _ = io.WriteString(output, line+"\n")
	}
}

// quotedList gives paths quoted and joined by ", ".
func quotedList(paths []string) string {
	quoted := make([]string, 0, len(paths))
	for _, listedPath := range paths {
		quoted = append(quoted, fmt.Sprintf("%q", listedPath))
	}
	return strings.Join(quoted, ", ")
}
