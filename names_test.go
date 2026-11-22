package main_test

// Tests of ADR-0708, «Шаблоны вида заготовки»: the name forms words, snake, Camel, camel and base
// of a value, seen in the file a template gives.

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// ADR-0708, «Шаблоны вида заготовки»: words split at _ and -, at a lower-case letter or digit
// before an upper-case one and before the last upper-case letter of a run followed by a lower-case
// one; Camel writes Go initialisms in upper case.
func TestBop_Run_NameForm_GivesWordsOfValue(test *testing.T) {
	test.Parallel()
	cases := []struct {
		name  string
		form  string
		value string
		want  string
	}{
		{name: "snake of upper camel", form: "snake", value: "OpenAppeal", want: "open_appeal"},
		{name: "snake of kebab", form: "snake", value: "open-appeal", want: "open_appeal"},
		{name: "snake of snake", form: "snake", value: "open_appeal", want: "open_appeal"},
		{name: "snake of initialism run", form: "snake", value: "HTTPServer", want: "http_server"},
		{name: "snake of short initialism run", form: "snake", value: "ABc", want: "a_bc"},
		{name: "snake keeps digits in word", form: "snake", value: "Utf8Reader", want: "utf8_reader"},
		{name: "snake of first and last letters and digits", form: "snake", value: "az09_AZ", want: "az09_az"},
		{name: "snake splits digit before upper", form: "snake", value: "a1B", want: "a1_b"},
		{name: "snake of later word with digit first", form: "snake", value: "item_2nd", want: "item_2nd"},
		{name: "Camel of snake", form: "Camel", value: "open_appeal", want: "OpenAppeal"},
		{name: "Camel of initialism", form: "Camel", value: "action_call_id", want: "ActionCallID"},
		{name: "Camel of initialism with digit", form: "Camel", value: "utf8_reader", want: "UTF8Reader"},
		{name: "camel of initialism", form: "camel", value: "action_call_id", want: "actionCallID"},
		{name: "camel of one initialism", form: "camel", value: "id", want: "id"},
		{name: "camel of upper camel", form: "camel", value: "HTTPServer", want: "httpServer"},
		{name: "base of path", form: "base", value: "domain/notification_journal", want: "notification_journal"},
		{name: "base of one element", form: "base", value: "domain", want: "domain"},
		{name: "words of upper camel", form: "words", value: "OpenAppeal", want: "open appeal"},
		{name: "words of snake", form: "words", value: "open_appeal", want: "open appeal"},
		{name: "words of initialism run", form: "words", value: "HTTPServer", want: "http server"},
		{name: "words of one word", form: "words", value: "appeal", want: "appeal"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, fstest.MapFS{"k/out.txt.tmpl": templateFile("{{" + testCase.form + " .name}}")})

			// Act
			result := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME="+testCase.value)

			// Assert
			if result.code != 0 {
				test.Fatalf("exit code %d, stderr %q", result.code, result.stderr)
			}
			if got := fixture.read("o/out.txt"); got != testCase.want {
				test.Errorf("%s %q = %q, want %q", testCase.form, testCase.value, got, testCase.want)
			}
		})
	}
}

// ADR-0708, «Шаблоны вида заготовки»: only Latin letters and digits, a letter first, no empty
// word; otherwise the template is a refusal and nothing is written.
func TestBop_Run_ValueNotWords_RefusesWithoutFiles(test *testing.T) {
	test.Parallel()
	cases := []struct{ name, form, value string }{
		{name: "space", form: "snake", value: "open appeal"},
		{name: "empty word inside", form: "snake", value: "open__appeal"},
		{name: "empty word at end", form: "Camel", value: "open-"},
		{name: "empty value", form: "camel", value: ""},
		{name: "digit first", form: "snake", value: "1st_item"},
		{name: "not Latin", form: "Camel", value: "открыть"},
		{name: "dot", form: "camel", value: "open.appeal"},
		{name: "words of space", form: "words", value: "open appeal"},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			// Arrange
			fixture := newFixture(test, fstest.MapFS{"k/out.txt.tmpl": templateFile("{{" + testCase.form + " .name}}")})

			// Act
			result := fixture.run("-templates", "t", "-out", "o", "KIND=k", "NAME="+testCase.value)

			// Assert
			if result.code != 1 {
				test.Errorf("exit code %d, want 1; stderr %q", result.code, result.stderr)
			}
			fixture.assertNothingWritten()
		})
	}
}

// ADR-0708, «Шаблоны вида заготовки», property: a value bop accepts has the same words as its snake
// form, so snake is idempotent and Camel, camel and words of the snake form are those of the value.
func TestBop_Run_AcceptedValue_FormsAgreeWithSnake(test *testing.T) {
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{"k/out.txt.tmpl": templateFile(
		"{{snake .name}} {{Camel .name}} {{camel .name}} {{words .name}}|" +
			"{{snake (snake .name)}} {{Camel (snake .name)}} {{camel (snake .name)}} {{words (snake .name)}}")})
	random := rand.New(rand.NewPCG(1, 2))
	const alphabet = "aBc1_-xYZ"
	accepted := 0

	for range 100 {
		value := make([]byte, 1+random.IntN(8))
		for index := range value {
			value[index] = alphabet[random.IntN(len(alphabet))]
		}
		output := test.TempDir()

		// Act
		result := fixture.run("-templates", "t", "-out", output, "KIND=k", "NAME="+string(value))

		// Assert
		if result.code == 1 {
			continue
		}
		accepted++
		content, err := os.ReadFile(filepath.Join(output, "out.txt"))
		if err != nil {
			test.Fatalf("value %q: exit code %d, stderr %q: %v", value, result.code, result.stderr, err)
		}
		if forms, snakeForms, _ := strings.Cut(string(content), "|"); forms != snakeForms {
			test.Errorf("value %q: forms %q, forms of its snake form %q", value, forms, snakeForms)
		}
	}
	if accepted < 20 {
		test.Fatalf("accepted %d values of 100: the generator tests too little", accepted)
	}
}
