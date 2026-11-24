package main_test

// Tests of refusals: a line per reason in stderr, exit code 1,
// nothing written; the reasons of one stage at once, in template path order; a refused stage stops
// the next.

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"testing/fstest"
)

// Each refusal line, literally.
func TestStc_Run_Refusal_PrintsReasonsAndExitsOne(test *testing.T) {
	test.Parallel()
	// A file beside the kind directories is not a kind.
	twoKinds := fstest.MapFS{"k/a.txt.tmpl": templateFile("a"), "m/a.txt.tmpl": templateFile("a"), "README.md": templateFile("a")}
	noKinds := fstest.MapFS{}
	oneTemplate := func(templatePath, text string) fstest.MapFS {
		return fstest.MapFS{"k/" + templatePath: templateFile(text)}
	}
	cases := []struct {
		name      string
		templates fstest.MapFS
		args      []string
		want      string
		unixOnly  bool // windows has neither arguments that are not UTF-8 nor " in a file name
	}{
		{
			name:      "no templates flag",
			templates: twoKinds,
			args:      []string{"KIND=k"},
			want:      "stc: no templates directory: add -templates <dir>\n",
		},
		{
			name:      "unknown flag",
			templates: twoKinds,
			args:      []string{"-zzz"},
			want:      "flag provided but not defined: -zzz\n" + usageLine,
		},
		{
			name:      "flag without value",
			templates: twoKinds,
			args:      []string{"-templates"},
			want:      "flag needs an argument: -templates\n" + usageLine,
		},
		{
			name:      "argument without equals sign",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "open"},
			want:      `stc: argument "open" is not KEY=VALUE: write, for example, NAME=open_appeal` + "\n",
		},
		{
			name:      "key in lower case",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "name=a"},
			want:      `stc: key "name" is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _` + "\n",
		},
		{
			name:      "key starting with digit",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "1A=a"},
			want:      `stc: key "1A" is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _` + "\n",
		},
		{
			name:      "key with dash after valid start",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "NAME-X=a"},
			want:      `stc: key "NAME-X" is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _` + "\n",
		},
		{
			name:      "key twice",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "NAME=a", "NAME=b"},
			want:      `stc: key "NAME" is given twice: keep one value` + "\n",
		},
		{
			name:      "value with control character",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "NAME=a\x01b"},
			want:      `stc: value of "NAME" has a control character or is not UTF-8: remove it` + "\n",
		},
		{
			name:      "value with delete character",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "NAME=a\x7f"},
			want:      `stc: value of "NAME" has a control character or is not UTF-8: remove it` + "\n",
		},
		{
			name:      "value not UTF-8",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "NAME=\xff"},
			want:      `stc: value of "NAME" has a control character or is not UTF-8: remove it` + "\n",
			unixOnly:  true,
		},
		{
			name:      "two reasons of values stage in argument order",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=k", "open", "name=a"},
			want: `stc: argument "open" is not KEY=VALUE: write, for example, NAME=open_appeal` + "\n" +
				`stc: key "name" is invalid: a key is an uppercase Latin letter followed by uppercase letters, digits and _` + "\n",
		},
		{
			name:      "values stage refused before kind stage",
			templates: twoKinds,
			args:      []string{"-templates", "t/none", "KIND=x", "NAME=a", "NAME=b"},
			want:      `stc: key "NAME" is given twice: keep one value` + "\n",
		},
		{
			name:      "templates directory absent",
			templates: twoKinds,
			args:      []string{"-templates", "t/none", "KIND=k"},
			want:      `stc: templates directory "t/none" does not exist: check -templates` + "\n",
		},
		{
			name:      "templates directory is a file",
			templates: twoKinds,
			args:      []string{"-templates", "t/k/a.txt.tmpl", "KIND=k"},
			want:      `stc: templates directory "t/k/a.txt.tmpl" does not exist: check -templates` + "\n",
		},
		{
			name:      "output directory absent, before kind stage",
			templates: twoKinds,
			args:      []string{"-templates", "t", "-out", "o/none", "KIND=x"},
			want:      `stc: output directory "o/none" does not exist: check -out` + "\n",
		},
		{
			name:      "output directory is a file",
			templates: twoKinds,
			args:      []string{"-templates", "t", "-out", "t/k/a.txt.tmpl", "KIND=k"},
			want:      `stc: output directory "t/k/a.txt.tmpl" does not exist: check -out` + "\n",
		},
		{
			name:      "output directory absent with other reasons of values stage",
			templates: twoKinds,
			args:      []string{"-out", "o/none", "KIND=k", "open"},
			want: "stc: no templates directory: add -templates <dir>\n" +
				`stc: output directory "o/none" does not exist: check -out` + "\n" +
				`stc: argument "open" is not KEY=VALUE: write, for example, NAME=open_appeal` + "\n",
		},
		{
			name:      "no kind with kinds",
			templates: twoKinds,
			args:      []string{"-templates", "t"},
			want:      "stc: no kind: add KIND=<kind>; kinds: k, m\n",
		},
		{
			name:      "no kind with one kind",
			templates: oneTemplate("a.txt.tmpl", "a"),
			args:      []string{"-templates", "t"},
			want:      "stc: no kind: add KIND=<kind>; kinds: k\n",
		},
		{
			name:      "no kind without kinds",
			templates: noKinds,
			args:      []string{"-templates", "t"},
			want:      `stc: no kind, and "t" has no kinds: put templates in t/<kind>/` + "\n",
		},
		{
			name:      "unknown kind with kinds",
			templates: twoKinds,
			args:      []string{"-templates", "t", "KIND=x"},
			want:      `stc: kind "x" is not in "t"; kinds: k, m` + "\n",
		},
		{
			name:      "unknown kind without kinds",
			templates: noKinds,
			args:      []string{"-templates", "t", "KIND=x"},
			want:      `stc: kind "x" does not exist, and "t" has no kinds: put templates in t/<kind>/` + "\n",
		},
		{
			name:      "kind with only NEXT.md.tmpl",
			templates: oneTemplate("NEXT.md.tmpl", "next"),
			args:      []string{"-templates", "t", "KIND=k"},
			want:      `stc: kind "k" has no templates: put *.tmpl files in ` + strconv.Quote(filepath.Join("t", "k")) + "\n",
		},
		{
			name:      "template does not parse",
			templates: oneTemplate("out.txt.tmpl", "{{"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "out.txt.tmpl" does not parse: template: out.txt.tmpl:1: unclosed action` + "\n",
		},
		{
			name:      "template needs value",
			templates: oneTemplate("out.txt.tmpl", "{{.name}}"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "out.txt.tmpl" needs "NAME": add NAME=<value>` + "\n",
		},
		{
			name:      "path of template needs value",
			templates: oneTemplate("{{.name}}.txt.tmpl", "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "{{.name}}.txt.tmpl" needs "NAME": add NAME=<value>` + "\n",
		},
		{
			name:      "NEXT.md.tmpl needs value",
			templates: fstest.MapFS{"k/a.txt.tmpl": templateFile("a"), "k/NEXT.md.tmpl": templateFile("{{.next_step}}")},
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "NEXT.md.tmpl" needs "NEXT_STEP": add NEXT_STEP=<value>` + "\n",
		},
		{
			name:      "value not words",
			templates: oneTemplate("out.txt.tmpl", "{{snake .name}}"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k", "NAME=open appeal"},
			want:      `stc: template "out.txt.tmpl": value of "NAME" is not words of Latin letters and digits: write, for example, open_appeal or OpenAppeal` + "\n",
		},
		{
			name:      "other execution error",
			templates: oneTemplate("out.txt.tmpl", `{{template "x"}}`),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "out.txt.tmpl" failed: template: out.txt.tmpl:1:11: executing "out.txt.tmpl" at <{{template "x"}}>: template "x" not defined` + "\n",
		},
		{
			name:      "path with parent element",
			templates: oneTemplate("{{.name}}.txt.tmpl", "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k", "NAME=../a"},
			want:      `stc: template "{{.name}}.txt.tmpl" gives path "../a.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
		},
		{
			name:      "absolute path",
			templates: oneTemplate("{{.name}}.txt.tmpl", "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k", "NAME=/a"},
			want:      `stc: template "{{.name}}.txt.tmpl" gives path "/a.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
		},
		{
			name:      "path with empty element",
			templates: oneTemplate("d/{{.name}}/a.txt.tmpl", "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k", "NAME="},
			want:      `stc: template "d/{{.name}}/a.txt.tmpl" gives path "d//a.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
		},
		{
			name:      "path with control character",
			templates: oneTemplate(`{{"\x01"}}.txt.tmpl`, "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "{{\"\\x01\"}}.txt.tmpl" gives path "\x01.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
			unixOnly:  true,
		},
		{
			name:      "path not UTF-8",
			templates: oneTemplate(`{{"\xff"}}.txt.tmpl`, "a"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "{{\"\\xff\"}}.txt.tmpl" gives path "\xff.txt" outside the output directory: a path must be relative, without .. and empty parts` + "\n",
			unixOnly:  true,
		},
		{
			name:      "two templates give one path",
			templates: fstest.MapFS{"k/a.txt.tmpl": templateFile("a"), "k/{{.name}}.txt.tmpl": templateFile("b")},
			args:      []string{"-templates", "t", "-out", "o", "KIND=k", "NAME=a"},
			want:      `stc: templates "a.txt.tmpl" and "{{.name}}.txt.tmpl" give the same file "a.txt": fix the template paths` + "\n",
		},
		{
			name:      "invalid Go with two errors",
			templates: oneTemplate("a.go.tmpl", "package p\nfunc f() { ) }\nfunc g() { ) }\n"),
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want:      `stc: template "a.go.tmpl" gives invalid Go in "a.go": 2:12: expected statement, found ')'` + "\n",
		},
		{
			name:      "NEXT.md.tmpl first, before a template earlier in path order",
			templates: fstest.MapFS{"k/A.txt.tmpl": templateFile("{{.first}}"), "k/NEXT.md.tmpl": templateFile("{{.second}}")},
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want: `stc: template "NEXT.md.tmpl" needs "SECOND": add SECOND=<value>` + "\n" +
				`stc: template "A.txt.tmpl" needs "FIRST": add FIRST=<value>` + "\n",
		},
		{
			name:      "two reasons of templates stage in template path order",
			templates: fstest.MapFS{"k/b/a.txt.tmpl": templateFile("{{.first}}"), "k/a.txt.tmpl": templateFile("{{.second}}")},
			args:      []string{"-templates", "t", "-out", "o", "KIND=k"},
			want: `stc: template "a.txt.tmpl" needs "SECOND": add SECOND=<value>` + "\n" +
				`stc: template "b/a.txt.tmpl" needs "FIRST": add FIRST=<value>` + "\n",
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			test.Parallel()
			if testCase.unixOnly && runtime.GOOS == "windows" {
				test.Skip(`windows has neither arguments that are not UTF-8 nor " in a file name`)
			}
			// Arrange
			fixture := newFixture(test, testCase.templates)

			// Act
			result := fixture.run(testCase.args...)

			// Assert
			if want := (outcome{stderr: testCase.want, code: 1}); result != want {
				test.Errorf("run = %+v, want %+v", result, want)
			}
			fixture.assertNothingWritten()
		})
	}
}

// A template that cannot be read is a refusal with the OS error.
func TestStc_Run_TemplateUnreadable_RefusesWithOSError(test *testing.T) {
	if runtime.GOOS == "windows" {
		test.Skip("a symbolic link needs a privilege on windows")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, fstest.MapFS{"k/a.txt.tmpl": templateFile("a")})
	if err := os.Symlink("none", filepath.Join(fixture.root, "t", "k", "b.txt.tmpl")); err != nil {
		test.Fatal(err)
	}

	// Act
	result := fixture.run("-templates", "t", "-out", "o", "KIND=k")

	// Assert
	want := outcome{
		stderr: `stc: template "b.txt.tmpl" cannot be read: open t/k/b.txt.tmpl: no such file or directory` + "\n",
		code:   1,
	}
	if result != want {
		test.Errorf("run = %+v, want %+v", result, want)
	}
	fixture.assertNothingWritten()
}
