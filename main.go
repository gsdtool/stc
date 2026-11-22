// Package main is bop, a scaffolding tool: from the templates of one kind and KEY=VALUE values it
// creates new files once, never overwriting or appending to an existing file, and prints what to
// add by hand. It knows nothing about the project that calls it: every path, name and kind comes
// from the templates directory and the command line.
//
// Read from run: the values and flags are checked, then the kind, then the templates; a refusal at
// one stage prints all its lines and stops before the next. buildPlan in plan.go executes every
// template and its path and checks the output before anything is written; writeFiles in write.go
// writes the plan and rolls the run back on a failure; names.go gives the name forms of a value.
// Exit code 0 is success, 1 a refusal with nothing changed on disk, 2 a failed write.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The lines bop prints. What a person typed or named (arguments, keys, kinds, paths) goes quoted
// with %q, so it stands apart from the text around it and a control character in it cannot break
// the line; reference text and error texts go as they are; values are never printed.
const (
	msgUsage                = "usage: bop -templates <dir> [-out <dir>] KIND=<kind> [KEY=VALUE ...]"
	msgNoTemplatesFlag      = "bop: no templates directory: add -templates <dir>"
	msgNotKeyValue          = "bop: argument %q is not KEY=VALUE: write, for example, NAME=open_appeal"
	msgInvalidKey           = "bop: key %q is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _"
	msgKeyTwice             = "bop: key %q is given twice: keep one value"
	msgControlValue         = "bop: value of %q has a control character or is not UTF-8: remove it"
	msgNoOutputDirectory    = "bop: output directory %q does not exist: check -out"
	msgNoTemplatesDirectory = "bop: templates directory %q does not exist: check -templates"
	msgNoKind               = "bop: no kind: add KIND=<kind>; kinds: %s"
	msgNoKindNoKinds        = "bop: no kind, and %q has no kinds: put templates in %s/<kind>/"
	msgUnknownKind          = "bop: kind %q is not in %q; kinds: %s"
	msgUnknownKindNoKinds   = "bop: kind %q does not exist, and %q has no kinds: put templates in %s/<kind>/"
	msgKindWithoutTemplates = "bop: kind %q has no templates: put *.tmpl files in %q"
	msgTemplateUnreadable   = "bop: template %q cannot be read: %s"
	msgTemplateParse        = "bop: template %q does not parse: %s"
	msgTemplateNeedsKey     = "bop: template %q needs %q: add %s=<value>"
	msgTemplateNotWords     = "bop: template %q: value of %q is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal"
	msgTemplateFailed       = "bop: template %q failed: %s"
	msgPathOutside          = "bop: template %q gives path %q outside the output directory: a path must be relative, without .. and empty parts"
	msgSamePath             = "bop: templates %q and %q give the same file %q: fix the template paths"
	msgFileExists           = "bop: file %q already exists: bop does not overwrite files; choose another value or remove the file yourself"
	msgInvalidGo            = "bop: template %q gives invalid Go in %q: %s"
	msgWriteFailed          = "bop: writing %q failed: %s; files written by this run are removed"
	msgWriteFailedLeftovers = "bop: writing %q failed: %s; could not remove %s; remove them yourself"
	msgCreated              = "created %s"
)

// Exit codes: a refusal leaves the disk as it was, a failed write may not.
const (
	exitSuccess      = 0
	exitRefusal      = 1
	exitWriteFailure = 2
)

// kindKey is the value that selects the kind; bop treats every other key alike.
const kindKey = "KIND"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run creates the files of one kind from args and gives the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	command, refusals, parseErr := readCommandLine(args, stderr)
	switch {
	case errors.Is(parseErr, flag.ErrHelp):
		return exitSuccess
	case parseErr != nil:
		return exitRefusal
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

	if failure := writeFiles(command.outputDirectory, plan.files); failure != nil {
		printLines(stderr, []string{failure.String()})
		return exitWriteFailure
	}

	printCreated(stdout, plan)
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
}

// readCommandLine reads the flags and KEY=VALUE values of args. A wrong flag is printed by the flag
// package with the usage line and given as an error; the other refusals are lines.
func readCommandLine(args []string, stderr io.Writer) (commandLine, []string, error) {
	flags := flag.NewFlagSet("bop", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { printLines(stderr, []string{msgUsage}) }
	templatesDirectory := flags.String("templates", "", "templates directory, one subdirectory per kind")
	outputDirectory := flags.String("out", ".", "directory the output paths start from")
	if err := flags.Parse(args); err != nil {
		return commandLine{}, nil, fmt.Errorf("read flags: %w", err)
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

// printCreated prints a line per created file, then the executed NEXT.md.tmpl after an empty line.
func printCreated(stdout io.Writer, plan writePlan) {
	lines := make([]string, 0, len(plan.files)+1)
	for _, file := range plan.files {
		lines = append(lines, fmt.Sprintf(msgCreated, filepath.ToSlash(file.path)))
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
