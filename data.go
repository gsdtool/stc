package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// defaultDataTimeout is how long a data command may run when kind.yaml gives no timeout.
const defaultDataTimeout = time.Minute

// The environment a data command gets besides stc's own: where the project is, and where the kind
// is applied, from the project root.
const (
	envProject = "STC_PROJECT"
	envAt      = "STC_AT"
)

// loadData gives the value of one data of a node: the output of its command or the content of its
// file, as JSON or YAML. Its run and file are templates executed with what the node has so far,
// so a data may use the parameters and the data before it.
func (current *project) loadData(resolved *node, name string, spec dataSpec) (any, string) {
	if spec.File != "" {
		return current.loadDataFile(resolved, name, spec.File)
	}

	args := make([]string, 0, len(spec.Run))
	for index, text := range spec.Run {
		arg, problem := execute(fmt.Sprintf("data %q run %d", name, index+1), name, text, resolved.data, resolved.kind.partials)
		if problem != "" {
			return nil, problem
		}
		args = append(args, arg)
	}
	program := args[0]
	if strings.ContainsAny(program, `/\`) && !filepath.IsAbs(program) {
		program = filepath.Join(current.root, filepath.FromSlash(program))
	}

	timeout := defaultDataTimeout
	if spec.Timeout != "" {
		timeout, _ = time.ParseDuration(spec.Timeout) // checked by validateData
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, program, args[1:]...)
	command.Dir = current.root
	command.Env = append(os.Environ(), envProject+"="+current.root, envAt+"="+resolved.base)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Sprintf(msgDataTimeout, name, args[0], timeout)
	case err != nil:
		reason := err.Error()
		if line := firstLine(stderr.String()); line != "" {
			reason += ": " + line
		}
		return nil, fmt.Sprintf(msgDataRunFailed, name, args[0], reason)
	case strings.TrimSpace(stdout.String()) == "":
		return nil, fmt.Sprintf(msgDataEmpty, name, args[0])
	}
	value, err := decodeData(stdout.Bytes())
	if err != nil {
		return nil, fmt.Sprintf(msgDataNotJSON, name, args[0], err.Error())
	}
	return value, ""
}

// loadDataFile gives the content of the data file of a node, from the project root.
func (current *project) loadDataFile(resolved *node, name, fileTemplate string) (any, string) {
	filePath, problem := execute(fmt.Sprintf("data %q file", name), name, fileTemplate, resolved.data, resolved.kind.partials)
	if problem != "" {
		return nil, problem
	}
	if !validOutputPath(filePath) {
		return nil, fmt.Sprintf(msgDataFileOutside, name, filePath)
	}
	source, err := os.ReadFile(filepath.Join(current.root, filepath.FromSlash(filePath)))
	if err != nil {
		return nil, fmt.Sprintf(msgDataFileUnreadable, name, filePath, err.Error())
	}
	value, err := decodeData(source)
	if err != nil {
		return nil, fmt.Sprintf(msgDataFileNotJSON, name, filePath, err.Error())
	}
	return value, ""
}

// decodeData decodes JSON or YAML, which JSON is a part of.
func decodeData(source []byte) (any, error) {
	var value any
	if err := yaml.Unmarshal(source, &value); err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return value, nil
}

// readValuesFile reads the parameters of -values from a file, or from stdin for "-": a JSON or
// YAML mapping of keys to text, numbers, true or false, or lists of them.
func readValuesFile(source string) (map[string]string, []string) {
	var content []byte
	var err error
	if source == "-" {
		content, err = io.ReadAll(os.Stdin)
	} else {
		content, err = os.ReadFile(source)
	}
	if err != nil {
		return nil, []string{fmt.Sprintf(msgValuesUnreadable, source, err.Error())}
	}
	var document any
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, []string{fmt.Sprintf(msgValuesInvalid, source, strings.TrimPrefix(err.Error(), "yaml: "))}
	}
	mapping, isMapping := document.(map[string]any)
	if document != nil && !isMapping {
		return nil, []string{fmt.Sprintf(msgValuesNotMapping, source)}
	}

	values := map[string]string{}
	var refusals []string
	for key, value := range mapping {
		text, problem := valueText(value)
		switch {
		case !keyPattern.MatchString(key):
			refusals = append(refusals, fmt.Sprintf(msgInvalidKey, key))
		case problem != "":
			refusals = append(refusals, fmt.Sprintf(problem, source, key))
		default:
			values[key] = text
		}
	}
	slices.Sort(refusals)
	return values, refusals
}

// valueText gives a value of -values as the command line would give it: a list as items joined by
// commas, so an item may have no comma.
func valueText(value any) (string, string) {
	switch typed := value.(type) {
	case string, bool, int, int64, uint64, float64:
		return fmt.Sprint(typed), ""
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text, problem := valueText(item)
			switch {
			case problem != "" || isList(item):
				return "", msgValuesShape
			case strings.Contains(text, ",") || strings.TrimSpace(text) == "":
				return "", msgValuesItem
			}
			items = append(items, text)
		}
		return strings.Join(items, ","), ""
	default:
		return "", msgValuesShape
	}
}

// isList says value is a list.
func isList(value any) bool {
	_, list := value.([]any)
	return list
}
