package app

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// node is one recipe applied at one place: the recipe of the command line, or an include of it. The
// resolve stage builds the tree of nodes with their values; the plan stage fills in what each one
// creates and updates.
type node struct {
	recipe   *recipe
	label    string         // the recipe name, with "(2 of 3)" for an item of each
	chain    string         // labels from the top, joined by " > "
	base     string         // slash path from the project root the recipe is applied at, "." for the root
	values   map[string]any // parameters by name: string, []string or bool
	data     map[string]any // what templates see: values and project
	children []*node

	creates []string // planned by this node, in the order planned
	updates []string
	after   []plannedCommand // executed after of recipe.yaml
	next    string           // executed next of recipe.yaml
}

// refusal gives a refusal line of the node: it names where in the tree it happened.
func (current *node) refusal(format string, args ...any) string {
	return "stc: " + current.chain + ": " + fmt.Sprintf(format, args...)
}

// resolve gives the node of recipe k applied at base with the given parameters, and the nodes of its
// includes, depth-first. parent is the recipe whose include gives the parameters, "" for the command
// line; stack holds the recipes from the top, to refuse a recipe that includes itself.
func (current *project) resolve(k *recipe, given map[string]string, base, label, parentChain, parent string, stack []string) (*node, []string) {
	chain := label
	if parentChain != "" {
		chain = parentChain + " > " + label
	}
	resolved := &node{recipe: k, label: label, chain: chain, base: base}
	if refusals := current.untrustedCommands(k); len(refusals) > 0 {
		return resolved, refusals
	}
	values, refusals := resolved.resolveParams(given, parent)
	if len(refusals) > 0 {
		return resolved, refusals
	}
	resolved.values = values
	resolved.data = templateData(values, current.values)
	for _, name := range k.dataOrder {
		value, problem := current.loadData(resolved, name, k.manifest.Data[name])
		if problem != "" {
			refusals = append(refusals, resolved.refusal("%s", problem))
			continue
		}
		resolved.data[name] = value
	}
	if len(refusals) > 0 {
		return resolved, refusals
	}

	for index, include := range k.manifest.Include {
		number := index + 1
		items := []any{nil}
		if include.Each != "" {
			var isList bool
			if items, isList = listItems(fieldOf(resolved.data, include.Each)); !isList {
				refusals = append(refusals, resolved.refusal(msgEachNotListValue, number, include.Each))
				continue
			}
		}
		included, loadRefusals := current.loadRecipe(qualify(include.Recipe, k))
		if len(loadRefusals) > 0 {
			for _, line := range loadRefusals {
				refusals = append(refusals, resolved.refusal(msgInInclude, number, strings.TrimPrefix(line, "stc: ")))
			}
			continue
		}
		if slices.Contains(stack, included.name) {
			refusals = append(refusals, resolved.refusal(msgCycle, included.name, strings.Join(append(slices.Clone(stack), included.name), " > ")))
			continue
		}

		for itemIndex, item := range items {
			data := maps.Clone(resolved.data)
			childLabel := included.name
			if include.Each != "" {
				data["item"], data["index"] = item, itemIndex+1
				childLabel = fmt.Sprintf("%s (%d of %d)", included.name, itemIndex+1, len(items))
			}
			child, childRefusals := resolved.resolveInclude(current, number, include, included, data, childLabel, stack)
			refusals = append(refusals, childRefusals...)
			if child != nil {
				resolved.children = append(resolved.children, child)
			}
		}
	}
	return resolved, refusals
}

// resolveInclude executes the if, at and with of one include, or one item of its each, and
// resolves the included recipe; it gives no node when if gives false.
func (resolved *node) resolveInclude(current *project, number int, include includeSpec, included *recipe, data map[string]any, label string, stack []string) (*node, []string) {
	if include.If != "" {
		condition, problem := execute(fmt.Sprintf("include %d if", number), "if", include.If, data, resolved.recipe.partials)
		switch {
		case problem != "":
			return nil, []string{resolved.refusal("%s", problem)}
		case strings.TrimSpace(condition) == "false":
			return nil, nil
		case strings.TrimSpace(condition) != "true":
			return nil, []string{resolved.refusal(msgIfNotBool, number)}
		}
	}

	base := resolved.base
	if include.At != "" {
		rendered, problem := execute(fmt.Sprintf("include %d at", number), "at", include.At, data, resolved.recipe.partials)
		if problem != "" {
			return nil, []string{resolved.refusal("%s", problem)}
		}
		// A path that starts with / is from the project root: a recipe applied deep in the project
		// can still write to the files of its root.
		relative, fromRoot := strings.CutPrefix(rendered, "/")
		if fromRoot {
			base = "."
		}
		if relative != "." && relative != "" && !validOutputPath(relative) {
			return nil, []string{resolved.refusal(msgAtInvalid, number)}
		}
		base = path.Join(base, relative)
	}

	given := map[string]string{}
	var refusals []string
	for _, key := range slices.Sorted(maps.Keys(include.With)) {
		value, problem := execute(fmt.Sprintf("include %d with.%s", number, key), key, include.With[key], data, resolved.recipe.partials)
		if problem != "" {
			refusals = append(refusals, resolved.refusal("%s", problem))
			continue
		}
		given[key] = value
	}
	if len(refusals) > 0 {
		return nil, refusals
	}
	return current.resolve(included, given, base, label, resolved.chain, resolved.recipe.name, append(slices.Clone(stack), included.name))
}

// resolveParams checks the given parameters against recipe.yaml and gives every parameter its value,
// given or default, as the type it declares.
func (resolved *node) resolveParams(given map[string]string, parent string) (map[string]any, []string) {
	declared := resolved.recipe.paramOrder
	var refusals []string
	for _, key := range slices.Sorted(maps.Keys(given)) {
		if _, isDeclared := resolved.recipe.manifest.Params[key]; isDeclared {
			continue
		}
		if len(declared) == 0 {
			refusals = append(refusals, resolved.refusal(msgParamUndeclaredNone, key))
		} else {
			refusals = append(refusals, resolved.refusal(msgParamUndeclared, key, strings.Join(declared, ", ")))
		}
	}

	values := map[string]any{}
	for _, name := range declared {
		spec := resolved.recipe.manifest.Params[name]
		value, isGiven := given[name]
		switch {
		case isGiven && (hasControl(value) || !utf8.ValidString(value)):
			refusals = append(refusals, resolved.refusal(msgParamControl, name))
			continue
		case !isGiven && spec.Default != nil:
			value = *spec.Default
		case !isGiven && parent == "":
			refusals = append(refusals, resolved.refusal(msgParamRequired, name, name))
			continue
		case !isGiven:
			refusals = append(refusals, resolved.refusal(msgParamRequiredInclude, name, parent))
			continue
		}
		if problem := checkValue(spec, value, !isGiven); problem != "" {
			refusals = append(refusals, resolved.refusal(msgParamValue, name, problem))
			continue
		}
		values[name] = typedValue(spec, value)
	}
	return values, refusals
}

// listItems gives the items of a list parameter or of a data that is a list.
func listItems(value any) ([]any, bool) {
	switch typed := value.(type) {
	case []string:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			items = append(items, item)
		}
		return items, true
	case []any:
		return typed, true
	default:
		return nil, false
	}
}

// typedValue gives a checked value as templates see it.
func typedValue(spec paramSpec, value string) any {
	switch spec.paramType() {
	case typeList:
		items, _ := splitList(value)
		return items
	case typeBool:
		return value == "true"
	default:
		return value
	}
}

// templateData gives what templates see: the parameters, and the project values under project.
func templateData(values map[string]any, projectValues map[string]string) map[string]any {
	data := maps.Clone(values)
	data["project"] = maps.Clone(projectValues)
	return data
}

// fieldOf gives the value at a dotted path of data, such as spec.ops: the field ops of the data
// spec; nil when a part of it is missing or not a mapping.
func fieldOf(data map[string]any, dotted string) any {
	parts := strings.Split(dotted, ".")
	value := any(data)
	for _, part := range parts {
		mapping, isMapping := value.(map[string]any)
		if !isMapping {
			return nil
		}
		value = mapping[part]
	}
	return value
}
