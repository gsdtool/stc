// Package names gives the name forms of a value that templates of stc use: its words, and the words
// joined as snake_case, CamelCase and camelCase, with Go initialisms in upper case.
package names

import (
	"path"
	"slices"
	"strings"
)

// commonInitialisms are the initialisms golint writes in upper case, so a name made by Camel
// passes the Go naming linters as written.
const commonInitialisms = "ACL API ASCII CPU CSS DNS EOF GUID HTML HTTP HTTPS ID IP JSON LHS QPS RAM RHS RPC " +
	"SLA SMTP SQL SSH TCP TLS TTL UDP UI UID UUID URI URL UTF8 VM XML XMPP XSRF XSS"

// NotWordsError is the error of a name form: the value is not words of Latin letters and digits.
// It carries the value, so stc can name the parameter that gave it.
type NotWordsError struct{ Value string }

func (NotWordsError) Error() string { return "value is not words of Latin letters and digits" }

// Words gives the words of value in lower case joined by spaces: OpenAppeal, open_appeal → open
// appeal.
func Words(value string) (string, error) {
	parts, err := Split(value)
	if err != nil {
		return "", err
	}
	return strings.Join(parts, " "), nil
}

// Snake gives the words of value in lower case joined by _: OpenAppeal, open-appeal → open_appeal.
func Snake(value string) (string, error) {
	parts, err := Split(value)
	if err != nil {
		return "", err
	}
	return strings.Join(parts, "_"), nil
}

// UpperCamel is the template function Camel: every word capitalized, initialisms in upper case,
// action_call_id → ActionCallID.
func UpperCamel(value string) (string, error) {
	parts, err := Split(value)
	if err != nil {
		return "", err
	}

	var name strings.Builder
	for _, word := range parts {
		name.WriteString(capitalized(word))
	}
	return name.String(), nil
}

// LowerCamel is the template function camel: as Camel, but the first word stays in lower case,
// action_call_id → actionCallID, id → id.
func LowerCamel(value string) (string, error) {
	parts, err := Split(value)
	if err != nil {
		return "", err
	}

	var name strings.Builder
	name.WriteString(parts[0])
	for _, word := range parts[1:] {
		name.WriteString(capitalized(word))
	}
	return name.String(), nil
}

// Base gives the last element of a slash path: domain/notification_journal → notification_journal.
func Base(value string) string {
	return path.Base(value)
}

// capitalized gives a lower-case word with its first letter upper, or all upper for an initialism.
func capitalized(word string) string {
	upper := strings.ToUpper(word)
	if slices.Contains(strings.Fields(commonInitialisms), upper) {
		return upper
	}
	return upper[:1] + word[1:]
}

// Split splits value into lower-case words at _ and -, at a lower-case letter or digit before an
// upper-case one, and before the last upper-case letter of a run followed by a lower-case one:
// HTTPServer → http, server. Digits stay in their word (utf8). An empty word, a character other
// than a Latin letter or digit, or a digit first is NotWordsError.
func Split(value string) ([]string, error) {
	var parts []string
	for part := range strings.SplitSeq(strings.ReplaceAll(value, "-", "_"), "_") {
		if !lettersAndDigits(part) {
			return nil, NotWordsError{Value: value}
		}
		parts = append(parts, caseWords(part)...)
	}

	if isDigit(parts[0][0]) {
		return nil, NotWordsError{Value: value}
	}
	return parts, nil
}

// caseWords splits a part of Latin letters and digits at its case boundaries, in lower case.
func caseWords(part string) []string {
	var parts []string
	start := 0
	for index := 1; index < len(part); index++ {
		previous, current := part[index-1], part[index]
		nextIsLower := index+1 < len(part) && isLower(part[index+1])
		if isUpper(current) && (!isUpper(previous) || nextIsLower) {
			parts = append(parts, strings.ToLower(part[start:index]))
			start = index
		}
	}
	return append(parts, strings.ToLower(part[start:]))
}

// lettersAndDigits says part is not empty and has only Latin letters and digits.
func lettersAndDigits(part string) bool {
	for index := range len(part) {
		if !isUpper(part[index]) && !isLower(part[index]) && !isDigit(part[index]) {
			return false
		}
	}
	return part != ""
}

func isUpper(char byte) bool { return 'A' <= char && char <= 'Z' }

func isLower(char byte) bool { return 'a' <= char && char <= 'z' }

func isDigit(char byte) bool { return '0' <= char && char <= '9' }
