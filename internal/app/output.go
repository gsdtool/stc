package app

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// reporter prints the outcome of new, as lines or, with -json, as one JSON document on stdout.
type reporter struct {
	stdout, stderr io.Writer
	json           bool
}

// refuse prints the refusals of a stage and gives the exit code of a refusal.
func (report reporter) refuse(refusals []string) int {
	if report.json {
		writeJSON(report.stdout, map[string]any{"refusals": refusals})
		return exitRefusal
	}
	return refuse(report.stderr, refusals)
}

// failWrite prints the line of a failed write.
func (report reporter) failWrite(line string) {
	if report.json {
		writeJSON(report.stdout, map[string]any{"error": line})
		return
	}
	printLines(report.stderr, []string{line})
}

// nextText is the executed next of one node.
type nextText struct {
	Recipe string `json:"recipe"`
	Text   string `json:"text"`
}

// nextTexts gives the next texts that are not blank, in plan order, each text once: under the
// first recipe that gives it, so a recipe included for each item says its next once.
func nextTexts(top *node) []nextText {
	var texts []nextText
	seen := map[string]bool{}
	var walk func(*node)
	walk = func(current *node) {
		text := strings.TrimRight(current.next, "\n")
		if strings.TrimSpace(text) != "" && !seen[text] {
			seen[text] = true
			texts = append(texts, nextText{Recipe: current.chain, Text: text})
		}
		for _, child := range current.children {
			walk(child)
		}
	}
	walk(top)
	return texts
}

// finish reports a written plan: a line per created or updated file in path order; then it runs
// the after commands, a line for each before it runs, their output on stderr, unless noRun skips
// them; then each next text under its recipe. It gives the exit code: 3 when a command fails, and
// the commands after it do not run.
func (report reporter) finish(root string, plan writePlan, noRun bool) int {
	created := make([]string, 0, len(plan.files))
	for _, file := range plan.files {
		created = append(created, file.path)
	}
	updated := make([]string, 0, len(plan.updates))
	for _, update := range plan.updates {
		updated = append(updated, update.path)
	}
	texts := nextTexts(plan.top)
	if !report.json {
		report.printFiles(created, updated)
	}

	ran, skipped, notRun := []string{}, []string{}, []string{}
	failure, failed := "", ""
	for index, command := range plan.commands {
		if noRun {
			skipped = append(skipped, command.String())
			continue
		}
		if !report.json {
			if index == 0 {
				printLines(report.stdout, []string{""})
			}
			printLines(report.stdout, []string{fmt.Sprintf(msgRun, command)})
		}
		if err := runCommand(root, command, report.stderr); err != nil {
			failure, failed = failedCommand(command, err, plan.commands[index+1:]), command.String()
			for _, other := range plan.commands[index+1:] {
				notRun = append(notRun, other.String())
			}
			break
		}
		ran = append(ran, command.String())
	}
	if noRun && !report.json && len(skipped) > 0 {
		lines := []string{""}
		for _, command := range skipped {
			lines = append(lines, fmt.Sprintf(msgSkip, command))
		}
		printLines(report.stdout, lines)
	}

	if report.json {
		result := map[string]any{"created": created, "updated": updated, "ran": ran, "next": orEmpty(texts)}
		if noRun {
			result["skipped"] = skipped
		}
		if failure != "" {
			result["error"], result["failed"], result["not_run"] = failure, failed, notRun
		}
		writeJSON(report.stdout, result)
	} else {
		lines := make([]string, 0, 2*len(texts))
		for _, text := range texts {
			lines = append(lines, "", text.Recipe+":", indent(text.Text, "  "))
		}
		printLines(report.stdout, lines)
		if failure != "" {
			printLines(report.stderr, []string{failure})
		}
	}
	if failure != "" {
		return exitAfterFailure
	}
	return exitSuccess
}

// failedCommand gives the line of an after command that failed, with the commands not run.
func failedCommand(command plannedCommand, err error, notRun []plannedCommand) string {
	if len(notRun) == 0 {
		return fmt.Sprintf(msgAfterFailed, command, err.Error())
	}
	names := make([]string, 0, len(notRun))
	for _, other := range notRun {
		names = append(names, other.String())
	}
	return fmt.Sprintf(msgAfterFailedNotRun, command, err.Error(), strings.Join(names, ", "))
}

// printFiles prints a line per created or updated file in path order.
func (report reporter) printFiles(created, updated []string) {
	type resultLine struct{ path, text string }
	result := make([]resultLine, 0, len(created)+len(updated))
	for _, filePath := range created {
		result = append(result, resultLine{filePath, fmt.Sprintf(msgCreated, filePath)})
	}
	for _, filePath := range updated {
		result = append(result, resultLine{filePath, fmt.Sprintf(msgUpdated, filePath)})
	}
	slices.SortFunc(result, func(first, second resultLine) int { return strings.Compare(first.path, second.path) })

	lines := make([]string, 0, len(result))
	for _, line := range result {
		lines = append(lines, line.text)
	}
	printLines(report.stdout, lines)
}

// planJSON is a node of the plan in the JSON of -dry-run.
type planJSON struct {
	Recipe  string     `json:"recipe"`
	At      string     `json:"at"`
	Create  []string   `json:"create"`
	Update  []string   `json:"update"`
	After   []string   `json:"after"`
	Next    string     `json:"next,omitempty"`
	Include []planJSON `json:"include"`
}

// printPlan prints the tree of the plan: each node, what it creates and updates, its includes;
// with withDiff, then the diff of every file in path order.
func (report reporter) printPlan(plan writePlan, withDiff bool) {
	diffs := planDiffs(plan)
	if report.json {
		result := map[string]any{"plan": nodeJSON(plan.top)}
		if withDiff {
			byPath := map[string]string{}
			for _, fileDiff := range diffs {
				byPath[fileDiff.path] = fileDiff.text
			}
			result["diff"] = byPath
		}
		writeJSON(report.stdout, result)
		return
	}
	defer func() {
		if !withDiff {
			return
		}
		for _, fileDiff := range diffs {
			fmt.Fprint(report.stdout, "\n"+fileDiff.text)
		}
	}()
	var lines []string
	var walk func(*node, string)
	walk = func(current *node, prefix string) {
		lines = append(lines, prefix+current.label)
		for _, filePath := range current.creates {
			lines = append(lines, prefix+"  create "+filePath)
		}
		for _, filePath := range current.updates {
			lines = append(lines, prefix+"  update "+filePath)
		}
		for _, command := range current.after {
			lines = append(lines, prefix+"  "+fmt.Sprintf(msgRun, command))
		}
		for _, child := range current.children {
			walk(child, prefix+"  ")
		}
	}
	walk(plan.top, "")
	printLines(report.stdout, lines)
}

// fileDiff is the unified diff of one file of a plan.
type fileDiff struct{ path, text string }

// planDiffs gives the diff of every file a plan creates or updates, in path order.
func planDiffs(plan writePlan) []fileDiff {
	diffs := make([]fileDiff, 0, len(plan.files)+len(plan.updates))
	for _, file := range plan.files {
		diffs = append(diffs, fileDiff{file.path, unifiedDiff("/dev/null", file.path, nil, file.content)})
	}
	for _, update := range plan.updates {
		diffs = append(diffs, fileDiff{update.path, unifiedDiff(update.path, update.path, update.original, update.content)})
	}
	slices.SortFunc(diffs, func(first, second fileDiff) int { return strings.Compare(first.path, second.path) })
	return diffs
}

// nodeJSON gives a node of the plan as JSON.
func nodeJSON(current *node) planJSON {
	result := planJSON{
		Recipe: current.label,
		At:     current.base,
		Create: orEmpty(current.creates),
		Update: orEmpty(current.updates),
		After:  []string{},
		Next:   strings.TrimRight(current.next, "\n"),
	}
	for _, command := range current.after {
		result.After = append(result.After, command.String())
	}
	result.Include = []planJSON{}
	for _, child := range current.children {
		result.Include = append(result.Include, nodeJSON(child))
	}
	return result
}

// printRecipes prints the name and description of each recipe.
func printRecipes(stdout io.Writer, recipes []*recipe, asJSON bool) {
	if asJSON {
		type recipeJSON struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		result := make([]recipeJSON, 0, len(recipes))
		for _, listed := range recipes {
			result = append(result, recipeJSON{listed.name, listed.manifest.Description})
		}
		writeJSON(stdout, result)
		return
	}

	width := 0
	for _, listed := range recipes {
		width = max(width, len(listed.name))
	}
	lines := make([]string, 0, len(recipes))
	for _, listed := range recipes {
		lines = append(lines, strings.TrimRight(fmt.Sprintf("%-*s  %s", width, listed.name, firstLine(listed.manifest.Description)), " "))
	}
	printLines(stdout, lines)
}

// paramJSON is a parameter in the JSON of show.
type paramJSON struct {
	Name     string   `json:"name"`
	Help     string   `json:"help,omitempty"`
	Type     string   `json:"type"`
	Choices  []string `json:"choices,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	Default  *string  `json:"default,omitempty"`
	Required bool     `json:"required"`
}

// printRecipe prints what a recipe takes and does: its parameters, includes and examples.
func printRecipe(stdout io.Writer, shown *recipe, asJSON bool) {
	params := make([]paramJSON, 0, len(shown.paramOrder))
	for _, name := range shown.paramOrder {
		spec := shown.manifest.Params[name]
		params = append(params, paramJSON{
			Name: name, Help: spec.Help, Type: spec.paramType(), Choices: spec.Choices, Pattern: spec.Pattern,
			Default: spec.Default, Required: spec.Default == nil,
		})
	}
	commands := recipeCommands(shown)
	examples := make([]string, 0, len(shown.manifest.Examples))
	for _, example := range shown.manifest.Examples {
		examples = append(examples, exampleCommand(shown, example))
	}
	if asJSON {
		writeJSON(stdout, map[string]any{
			"name": shown.name, "description": shown.manifest.Description, "params": params,
			"include": orEmpty(shown.manifest.Include), "next": shown.manifest.Next, "examples": examples,
			"commands": commands,
		})
		return
	}

	lines := []string{shown.name}
	if shown.manifest.Description != "" {
		lines = append(lines, indent(strings.TrimRight(shown.manifest.Description, "\n"), "  "))
	}
	if len(params) > 0 {
		lines = append(lines, "", "parameters:")
		nameWidth, summaryWidth := 0, 0
		for _, param := range params {
			nameWidth, summaryWidth = max(nameWidth, len(param.Name)), max(summaryWidth, len(paramSummary(param)))
		}
		for _, param := range params {
			line := fmt.Sprintf("  %-*s  %-*s  %s", nameWidth, param.Name, summaryWidth, paramSummary(param), param.Help)
			lines = append(lines, strings.TrimRight(line, " "))
		}
	}
	if len(shown.manifest.Include) > 0 {
		lines = append(lines, "", "includes:")
		for _, include := range shown.manifest.Include {
			line := "  " + include.Recipe
			if include.At != "" {
				line += " at " + include.At
			}
			if include.Each != "" {
				line += ", for each of " + include.Each
			}
			if include.If != "" {
				line += ", if " + include.If
			}
			lines = append(lines, line)
		}
	}
	if len(commands) > 0 {
		lines = append(lines, "", "commands:")
		for _, command := range commands {
			lines = append(lines, "  "+command)
		}
	}
	if len(examples) > 0 {
		lines = append(lines, "", "examples:")
		for _, example := range examples {
			lines = append(lines, "  "+example)
		}
	}
	printLines(stdout, lines)
}

// recipeCommands gives the commands a recipe runs, as recipe.yaml writes them: each data run, then
// each after, so a recipe can be read before it is trusted.
func recipeCommands(shown *recipe) []string {
	commands := []string{}
	words := func(args []string) string {
		quoted := make([]string, 0, len(args))
		for _, arg := range args {
			quoted = append(quoted, shellWord(arg))
		}
		return strings.Join(quoted, " ")
	}
	for _, name := range shown.dataOrder {
		if run := shown.manifest.Data[name].Run; len(run) > 0 {
			commands = append(commands, "data "+name+": "+words(run))
		}
	}
	for _, spec := range shown.manifest.After {
		line := "after: " + words(spec.Run)
		if spec.Dir != "" {
			line += " in " + spec.Dir
		}
		commands = append(commands, line)
	}
	return commands
}

// paramSummary gives the type, choices and default of a parameter in a few words.
func paramSummary(param paramJSON) string {
	summary := param.Type
	if len(param.Choices) > 0 {
		summary += ": " + strings.Join(param.Choices, " | ")
	}
	if param.Pattern != "" {
		summary += " matching " + shellWord(param.Pattern)
	}
	if param.Default == nil {
		return summary + ", required"
	}
	return summary + ", default " + shellWord(*param.Default)
}

// plainWord is a value a shell takes as it is.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_,./:@+=-]+$`)

// shellWord gives value as a shell word: as it is when it can be, else quoted.
func shellWord(value string) string {
	if plainWord.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// exampleCommand gives an example of recipe.yaml as the command that runs it, parameters in the
// order recipe.yaml declares them.
func exampleCommand(shown *recipe, example map[string]string) string {
	words := []string{"stc", "new", shown.name}
	if at, given := example[exampleAtKey]; given {
		words = append(words, "-at", shellWord(at))
	}
	order := append(slices.Clone(shown.paramOrder), slices.Sorted(maps.Keys(example))...)
	seen := map[string]bool{exampleAtKey: true}
	for _, key := range order {
		if value, given := example[key]; given && !seen[key] {
			seen[key] = true
			words = append(words, shellWord(key+"="+value))
		}
	}
	return strings.Join(words, " ")
}

// firstLine gives the first line of text.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return line
}

// indent gives text with every line that is not empty after prefix.
func indent(text, prefix string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		if strings.TrimSpace(line) != "" {
			lines[index] = prefix + line
		} else {
			lines[index] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// orEmpty gives items, or an empty slice for nil, so JSON has [] and not null.
func orEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// writeJSON writes value as indented JSON. A failed write to a terminal has nowhere to be
// reported, so its error is dropped.
func writeJSON(output io.Writer, value any) {
	encoder := json.NewEncoder(output)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
