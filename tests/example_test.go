package stc_test

// The examples in examples/ work as examples/README.md shows: stc adds to the example projects,
// and the projects build and run what it adds.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// greeter: stc adds commands, one at a time and several at once.
func TestStc_Example_GreeterAddsCommands(test *testing.T) {
	if testing.Short() {
		test.Skip("builds and runs the example project")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, os.DirFS(filepath.Join("..", "examples", "greeter")))

	// Act
	checked := fixture.run("check")
	one := fixture.run("new", "command", "name=say_goodbye")
	again := fixture.run("new", "command", "name=say_goodbye")
	many := fixture.run("new", "commands", "names=wave,shrug")

	// Assert
	if want := (outcome{stdout: "checked 2 recipes and 3 examples, 3 of them against .stc/expected\n"}); checked != want {
		test.Errorf("check = %+v, want %+v", checked, want)
	}
	want := outcome{stdout: "updated commands.go\ncreated say_goodbye.go\n\nrun go vet .\n\ncommand:\n" +
		"  Write the body of sayGoodbye in say_goodbye.go, then try it: go run . say_goodbye\n"}
	if one != want {
		test.Errorf("new command = %+v, want %+v", one, want)
	}
	if again.code != 1 || !strings.Contains(again.stderr, `"say_goodbye.go", which already exists`) ||
		!strings.Contains(again.stderr, `"commands.go" already has the text`) {
		test.Errorf("second run = %+v, want both refusals and exit code 1", again)
	}
	if !strings.HasPrefix(many.stdout, "updated commands.go\ncreated shrug.go\ncreated wave.go\n\nrun go vet .\n\n") || many.code != 0 {
		test.Errorf("new commands = %+v, want commands.go updated, both files created and go vet run once", many)
	}
	for command, output := range map[string]string{"say_goodbye": "say goodbye\n", "wave": "wave\n", "shrug": "shrug\n"} {
		run := exec.CommandContext(test.Context(), "go", "run", ".", command)
		run.Dir = fixture.root
		got, err := run.CombinedOutput()
		if err != nil || string(got) != output {
			test.Errorf("go run . %s = %q, %v; want %q", command, got, err, output)
		}
	}
}

// shop: a module with its HTTP API and entities from their schemas, mounted in main.go; an entity
// added to it later; a module without HTTP; a repeated module refused.
func TestStc_Example_ShopAddsModules(test *testing.T) {
	if testing.Short() {
		test.Skip("builds and runs the example project")
	}
	test.Parallel()
	// Arrange
	fixture := newFixture(test, os.DirFS(filepath.Join("..", "examples", "shop")))
	routes := func() string {
		test.Helper()
		run := exec.CommandContext(test.Context(), "go", "run", ".", "routes")
		run.Dir = fixture.root
		output, err := run.CombinedOutput()
		if err != nil {
			test.Fatalf("go run . routes: %v\n%s", err, output)
		}
		return string(output)
	}

	// Act
	checked := fixture.run("check")
	module := fixture.run("new", "module", "name=billing", "entities=invoice,payment")
	afterModule := routes()
	entity := fixture.runIn("internal", "new", "entity", "-at", "billing", "name=refund", "module=billing", "http=true")
	afterEntity := routes()
	quiet := fixture.run("new", "module", "name=audit", "http=false")
	again := fixture.run("new", "module", "name=billing")

	// Assert
	wantChecked := "checked 3 recipes and 4 examples, 4 of them against .stc/expected\n" +
		"ran go build ./... with each example applied in a copy of the project\n"
	if want := (outcome{stdout: wantChecked}); checked != want {
		test.Errorf("check = %+v, want %+v", checked, want)
	}
	wantModule := "created internal/billing/doc.go\ncreated internal/billing/http.go\n" +
		"created internal/billing/invoice.go\ncreated internal/billing/invoice_http.go\n" +
		"created internal/billing/payment.go\ncreated internal/billing/payment_http.go\nupdated main.go\n\n" +
		"run go vet ./...\n\nmodule:\n  Try it: go run . routes\n\n" +
		"module > entity (1 of 2):\n  Invoice has 3 fields from schemas/invoice.yaml. Fill in listInvoices in invoice_http.go.\n\n" +
		"module > entity (2 of 2):\n  Payment has 2 fields from schemas/payment.yaml. Fill in listPayments in payment_http.go.\n"
	if module.stdout != wantModule || module.code != 0 {
		test.Errorf("new module = %+v, want stdout %q", module, wantModule)
	}
	if afterModule != "GET /billing/invoices\nGET /billing/payments\n" {
		test.Errorf("routes after the module = %q", afterModule)
	}
	if !strings.HasPrefix(entity.stdout, "updated internal/billing/http.go\ncreated internal/billing/refund.go\n") || entity.code != 0 {
		test.Errorf("new entity = %+v", entity)
	}
	if afterEntity != "GET /billing/invoices\nGET /billing/payments\nGET /billing/refunds\n" {
		test.Errorf("routes after the entity = %q", afterEntity)
	}
	if !strings.HasPrefix(quiet.stdout, "created internal/audit/doc.go\n\nrun go vet ./...\n") || quiet.code != 0 ||
		strings.Contains(fixture.read("main.go"), "audit") {
		test.Errorf("new module without http = %+v; want only its package, main.go untouched", quiet)
	}
	if again.code != 1 || strings.Count(again.stderr, "\n") != 4 {
		test.Errorf("repeated module = %+v, want 4 refusals and exit code 1", again)
	}
	if got := fixture.read("internal/billing/invoice.go"); !strings.Contains(got, "TotalCents int64  `json:\"total_cents\"`") {
		test.Errorf("invoice.go = %q, want the fields of schemas/invoice.yaml", got)
	}
}
