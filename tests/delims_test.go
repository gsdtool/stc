package stc_test

// Tests of delims: other delimiters for the text of the templates of a recipe, for files that have
// {{ of their own.

import (
	"testing"
)

// With delims, the text of the templates of the recipe uses them, and {{ in it is text; template
// paths and partials keep {{ and }}, and stc check parses the text with the recipe's delimiters.
func TestStc_Delims_TextUsesThem(test *testing.T) {
	test.Parallel()
	// Arrange
	files := recipeK(nameParam+"delims: ['[[', ']]']\n", map[string]string{
		"{{snake .name}}.yml.tmpl": "[[template \"header\" .]]name: [[.name]]\nrun: echo ${{ secrets.TOKEN }}\n# stc:steps\n",
		"ci.yml@jobs.tmpl":         "- [[.name]]: ${{ matrix.os }}\n",
	})
	files[".stc/partials/header.tmpl"] = templateFile("# by {{.project.org}}\n")
	files[".stc/config.yaml"] = templateFile("values:\n  org: shop\n")
	files["ci.yml"] = templateFile("jobs:\n  # stc:jobs\n")
	fixture := newFixture(test, files)

	// Act
	checked := fixture.run("check")
	created := fixture.run("new", "k", "name=deploy")

	// Assert
	if checked.code != 0 {
		test.Errorf("check = %+v, want success", checked)
	}
	if want := (outcome{stdout: "updated ci.yml\ncreated deploy.yml\n"}); created != want {
		test.Errorf("new = %+v, want %+v", created, want)
	}
	if got, want := fixture.read("deploy.yml"), "# by shop\nname: deploy\nrun: echo ${{ secrets.TOKEN }}\n# stc:steps\n"; got != want {
		test.Errorf("deploy.yml = %q, want %q", got, want)
	}
	if got, want := fixture.read("ci.yml"), "jobs:\n  - deploy: ${{ matrix.os }}\n  # stc:jobs\n"; got != want {
		test.Errorf("ci.yml = %q, want %q", got, want)
	}
}

// delims that are not two different delimiters without spaces are a refusal with their line.
func TestStc_Delims_InvalidRefused(test *testing.T) {
	test.Parallel()
	for _, delims := range []string{"['[[']", "['[[', '[[']", "['', ']]']", "['[ [', ']]']"} {
		// Arrange
		fixture := newFixture(test, recipeK(nameParam+"delims: "+delims+"\n", map[string]string{"a.tmpl": "a"}))
		before := fixture.snapshot()

		// Act
		result := fixture.run("new", "k", "name=x")

		// Assert
		want := outcome{stderr: "stc: .stc/recipes/k/recipe.yaml:3: delims must be two different delimiters without spaces, for example [\"[[\", \"]]\"]\n", code: 1}
		if result != want {
			test.Errorf("delims %s: new = %+v, want %+v", delims, result, want)
		}
		fixture.assertUnchanged(before)
	}
}
