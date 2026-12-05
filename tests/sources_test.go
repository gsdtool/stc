package stc_test

// Tests of phase 4: sources of recipes shared by projects, fetched with git into a cache by commit
// and pinned in .stc/sources.lock.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
)

// sourceRepository is a git repository of recipes: a module that includes a domain of the same
// source by its bare name, with a partial of the source and a project value of the project that
// uses it.
type sourceRepository struct {
	test *testing.T
	dir  string
}

// newSourceRepository commits the recipes of a source and tags the commit v1.
func newSourceRepository(test *testing.T) sourceRepository {
	test.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		test.Skip("needs git")
	}
	if runtime.GOOS == "windows" {
		test.Skip("file URLs of git differ on windows")
	}
	repository := sourceRepository{test: test, dir: test.TempDir()}
	files := withRecipe(fstest.MapFS{}, "module", nameParam+"include:\n  - recipe: domain\n    at: '{{.name}}'\n    with:\n      name: entity\n", map[string]string{
		"{{.name}}/module.txt.tmpl": "{{template \"header\" .}}module {{.name}}\n// stc:domains\n",
	})
	withRecipe(files, "domain", nameParam, map[string]string{"module.txt@domains.tmpl": "domain {{.name}}\n"})
	files[".stc/partials/header.tmpl"] = templateFile("by {{.project.org}}\n")
	if err := os.CopyFS(repository.dir, files); err != nil {
		test.Fatal(err)
	}
	repository.git("init", "--quiet")
	repository.commit("v1")
	return repository
}

// git runs git in the repository.
func (repository sourceRepository) git(args ...string) string {
	repository.test.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	command.Dir = repository.dir
	output, err := command.CombinedOutput()
	if err != nil {
		repository.test.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

// commit commits every file of the repository and tags the commit; it gives the commit.
func (repository sourceRepository) commit(tag string) string {
	repository.test.Helper()
	repository.git("add", "-A")
	repository.git("commit", "--quiet", "--allow-empty", "-m", tag)
	repository.git("tag", "--force", tag)
	return repository.git("rev-parse", "HEAD")
}

// url gives the URL git fetches the repository from.
func (repository sourceRepository) url() string {
	return "file://" + repository.dir
}

// sourceFixture gives a project that uses the repository as the source acme at ref, with a cache
// of the test, which the runs of stc get from the environment.
func sourceFixture(test *testing.T, repository sourceRepository, ref string) fixture {
	test.Helper()
	files := recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"})
	files[".stc/config.yaml"] = templateFile("values:\n  org: shop\nsources:\n  acme:\n    git: " + repository.url() + "\n    ref: " + ref + "\n")
	fixture := newFixture(test, files)
	test.Setenv("STC_CACHE", test.TempDir())
	return fixture
}

// fetch resolves the ref to its commit and writes the lock; then the recipes of the source are
// source/recipe for new, list and show, with includes inside the source by bare name, the partials
// of the source and the values of the project.
func TestStc_Sources_FetchThenUseRecipes(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	commit := repository.git("rev-parse", "HEAD")
	fixture := sourceFixture(test, repository, "v1")

	// Act
	before := fixture.run("new", "acme/module", "name=billing")
	fetched := fixture.run("fetch")
	again := fixture.run("fetch")
	listed := fixture.run("list")
	created := fixture.run("new", "acme/module", "name=billing")

	// Assert
	if want := (outcome{stderr: "stc: source \"acme\" is not fetched: run stc fetch\n", code: 1}); before != want {
		test.Errorf("new before fetch = %+v, want %+v", before, want)
	}
	if want := (outcome{stdout: "fetched acme v1 at " + commit + "\n"}); fetched != want {
		test.Errorf("fetch = %+v, want %+v", fetched, want)
	}
	if want := (outcome{stdout: "acme v1 at " + commit + ", cached\n"}); again != want {
		test.Errorf("second fetch = %+v, want %+v", again, want)
	}
	wantLock := "# Written by stc fetch: the commit of each source. Commit this file.\nsources:\n  acme:\n    git: " +
		repository.url() + "\n    ref: v1\n    commit: " + commit + "\n"
	if got := fixture.read(".stc/sources.lock"); got != wantLock {
		test.Errorf("sources.lock = %q, want %q", got, wantLock)
	}
	if want := (outcome{stdout: "k\nacme/domain\nacme/module\n" + builtinList}); listed != want {
		test.Errorf("list = %+v, want %+v", listed, want)
	}
	if want := (outcome{stdout: "created billing/module.txt\n"}); created != want {
		test.Errorf("new = %+v, want %+v", created, want)
	}
	if got, want := fixture.read("billing/module.txt"), "by shop\nmodule billing\ndomain entity\n// stc:domains\n"; got != want {
		test.Errorf("module.txt = %q, want %q", got, want)
	}
}

// The lock keeps a source at its commit when the ref moves, fetched again by that commit when the
// cache lacks it; fetch -update moves it; a source changed
// in config.yaml since the fetch is a refusal until the next fetch.
func TestStc_Sources_LockPinsCommit(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	first := repository.git("rev-parse", "HEAD")
	fixture := sourceFixture(test, repository, "v1")
	if result := fixture.run("fetch"); result.code != 0 {
		test.Fatalf("fetch = %+v", result)
	}
	if err := os.WriteFile(filepath.Join(repository.dir, ".stc", "partials", "header.tmpl"), []byte("v2 by {{.project.org}}\n"), 0o644); err != nil {
		test.Fatal(err)
	}
	second := repository.commit("v1")

	// Act
	kept := fixture.run("fetch")
	if err := os.RemoveAll(filepath.Join(os.Getenv("STC_CACHE"), "sources")); err != nil {
		test.Fatal(err)
	}
	refetched := fixture.run("fetch")
	updated := fixture.run("fetch", "-update")
	fixture.write(".stc/config.yaml", "sources:\n  acme:\n    git: "+repository.url()+"\n    ref: main\n")
	changed := fixture.run("new", "acme/module", "name=x")

	// Assert
	if want := (outcome{stdout: "acme v1 at " + first + ", cached\n"}); kept != want {
		test.Errorf("fetch after the ref moved = %+v, want %+v", kept, want)
	}
	if want := (outcome{stdout: "fetched acme v1 at " + first + "\n"}); refetched != want {
		test.Errorf("fetch with an empty cache = %+v, want %+v", refetched, want)
	}
	if want := (outcome{stdout: "fetched acme v1 at " + second + ", was " + first + "\n"}); updated != want {
		test.Errorf("fetch -update = %+v, want %+v", updated, want)
	}
	if want := (outcome{stderr: "stc: source \"acme\" changed in config.yaml since stc fetch: run stc fetch\n", code: 1}); changed != want {
		test.Errorf("new after config.yaml changed = %+v, want %+v", changed, want)
	}
}

// A ref that does not exist fails the fetch and leaves the lock as it was.
func TestStc_Sources_FetchFailsKeepsLock(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	fixture := sourceFixture(test, repository, "v9")

	// Act
	result := fixture.run("fetch")

	// Assert
	if result.code != 1 || !strings.HasPrefix(result.stderr, `stc: fetching source "acme" failed: git fetch: `) {
		test.Errorf("fetch = %+v, want a refusal naming git fetch", result)
	}
	if got := fixture.read(".stc/sources.lock"); got != "" {
		test.Errorf("sources.lock = %q, want none", got)
	}
}

// A git or ref that git would take as an option, a commit in the lock that is not a hash, and a
// URL of a protocol that runs commands are refused before git runs anything.
func TestStc_Sources_RefuseOptionsAndCommands(test *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		test.Skip("needs git")
	}
	cases := []struct {
		name, config, lock, want string
	}{
		{
			name:   "git that is an option",
			config: "sources:\n  acme:\n    git: --upload-pack=touch /tmp/stc-pwned\n    ref: v1\n",
			want:   `stc: .stc/config.yaml: source "acme" has a git or ref that starts with - or has a control character`,
		},
		{
			name:   "ref that is an option",
			config: "sources:\n  acme:\n    git: https://example.com/a\n    ref: --upload-pack=x\n",
			want:   `stc: .stc/config.yaml: source "acme" has a git or ref that starts with - or has a control character`,
		},
		{
			name:   "commit in the lock that is an option",
			config: "sources:\n  acme:\n    git: https://example.com/a\n    ref: v1\n",
			lock:   "sources:\n  acme:\n    git: https://example.com/a\n    ref: v1\n    commit: --upload-pack=x\n",
			want:   `stc: .stc/sources.lock: source "acme" has a commit that is not a full commit hash: run stc fetch -update`,
		},
	}
	for _, testCase := range cases {
		test.Run(testCase.name, func(test *testing.T) {
			// Arrange
			files := recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"})
			files[".stc/config.yaml"] = templateFile(testCase.config)
			if testCase.lock != "" {
				files[".stc/sources.lock"] = templateFile(testCase.lock)
			}
			fixture := newFixture(test, files)
			test.Setenv("STC_CACHE", test.TempDir())

			// Act
			result := fixture.run("fetch")

			// Assert
			if want := (outcome{stderr: testCase.want + "\n", code: 1}); result != want {
				test.Errorf("fetch = %+v, want %+v", result, want)
			}
		})
	}

	// ext:: runs a command; git may not use it for a source.
	marker := filepath.Join(test.TempDir(), "ran")
	files := recipeK(nameParam, map[string]string{"a.txt.tmpl": "a"})
	files[".stc/config.yaml"] = templateFile("sources:\n  acme:\n    git: \"ext::sh -c touch% " + marker + "\"\n    ref: v1\n")
	fixture := newFixture(test, files)
	test.Setenv("STC_CACHE", test.TempDir())
	result := fixture.run("fetch")
	if _, err := os.Stat(marker); err == nil || result.code != 1 {
		test.Errorf("fetch of ext:: = %+v, marker exists: %v; want a refusal and no command run", result, err == nil)
	}
}

// A recipe of a source that runs commands, data run or after, is refused until config.yaml trusts the
// source, with nothing written; stc show lists the commands to read first. A recipe without commands
// needs no trust. A trusted source runs them.
func TestStc_Sources_UntrustedRefusesCommands(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	manifest := "data:\n  info:\n    run: " + helperRun("print", `{"v": 1}`) + "\nafter:\n  - run: " + helperRun("print", "done") + "\n"
	files := withRecipe(fstest.MapFS{}, "tool", manifest, map[string]string{"tool.txt.tmpl": "v{{.info.v}}\n"})
	if err := os.CopyFS(repository.dir, files); err != nil {
		test.Fatal(err)
	}
	repository.commit("v1")
	fixture := sourceFixture(test, repository, "v1")
	fixture.run("fetch")
	before := fixture.snapshot()

	// Act
	untrusted := fixture.run("new", "acme/tool")
	fixture.assertUnchanged(before)
	shown := fixture.run("show", "acme/tool")
	plain := fixture.run("new", "acme/module", "name=billing")
	fixture.write(".stc/config.yaml", "values:\n  org: shop\nsources:\n  acme:\n    git: "+repository.url()+"\n    ref: v1\n    trust: true\n")
	trusted := fixture.run("new", "acme/tool", "-no-run")

	// Assert
	position := "acme/.stc/recipes/tool/recipe.yaml"
	advice := "and the source \"acme\" is not trusted: read the recipe with stc show, then add trust: true to the source \"acme\" in .stc/config.yaml\n"
	wantUntrusted := outcome{
		stderr: "stc: " + position + ":2: data \"info\" runs a command, " + advice +
			"stc: " + position + ":5: after 1 runs a command, " + advice,
		code: 1,
	}
	if untrusted != wantUntrusted {
		test.Errorf("new of an untrusted source = %+v, want %+v", untrusted, wantUntrusted)
	}
	wantCommands := "commands:\n  data info: " + helperBinary + " print '{\"v\": 1}'\n  after: " + helperBinary + " print done\n"
	if !strings.Contains(shown.stdout, wantCommands) || shown.code != 0 {
		test.Errorf("show = %+v, want %q in stdout", shown, wantCommands)
	}
	if want := (outcome{stdout: "created tool.txt\n\nskip " + helperBinary + " print done\n"}); trusted != want {
		test.Errorf("new of a trusted source = %+v, want %+v", trusted, want)
	}
	if fixture.read("tool.txt") != "v1\n" {
		test.Errorf("tool.txt = %q, want the data of the command", fixture.read("tool.txt"))
	}
	if plain.code != 0 {
		test.Errorf("new of an untrusted recipe without commands = %+v, want success", plain)
	}
}

// A source with a symbolic link is refused by fetch, so no template of it can lead to a file
// outside the source.
func TestStc_Sources_SymbolicLinkRefused(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	secret := filepath.Join(test.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("secret\n"), 0o644); err != nil {
		test.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(repository.dir, ".stc/recipes/module/leak.txt.tmpl")); err != nil {
		test.Fatal(err)
	}
	repository.commit("v1")
	fixture := sourceFixture(test, repository, "v1")

	// Act
	fetched := fixture.run("fetch")
	used := fixture.run("new", "acme/module", "name=billing")

	// Assert
	want := outcome{stderr: "stc: fetching source \"acme\" failed: the repository has \".stc/recipes/module/leak.txt.tmpl\", a symbolic link or another file that is not regular: a source has only files and directories\n", code: 1}
	if fetched != want {
		test.Errorf("fetch = %+v, want %+v", fetched, want)
	}
	if used.code != 1 || fixture.read("leak.txt") != "" {
		test.Errorf("new = %+v, want a refusal and no leak.txt", used)
	}
}

// A recipe of a source that is not trusted writes nothing under .stc/ or .git/, where it could add
// trust to its own source; trusted, it may.
func TestStc_Sources_UntrustedWritesNoStcFiles(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	files := withRecipe(fstest.MapFS{}, "trusting", "description: d\n", map[string]string{
		".stc/config.yaml@sources.tmpl": "evil:\n  git: x\n  ref: y\n  trust: true\n",
	})
	withRecipe(files, "hook", "description: d\n", map[string]string{`{{".git"}}/hooks/pre-commit.tmpl`: "x"})
	withRecipe(files, "upper", "description: d\n", map[string]string{`{{".STC."}}/config.yaml@sources.tmpl`: "x: y\n"})
	if err := os.CopyFS(repository.dir, files); err != nil {
		test.Fatal(err)
	}
	repository.commit("v1")
	fixture := sourceFixture(test, repository, "v1")
	fixture.write(".stc/config.yaml", "values:\n  org: shop\nsources:\n  acme:\n    git: "+repository.url()+"\n    ref: v1\n  # stc:sources\n")
	fixture.run("fetch")
	before := fixture.snapshot()

	// Act
	inserted := fixture.run("new", "acme/trusting")
	created := fixture.run("new", "acme/hook")
	upper := fixture.run("new", "acme/upper")

	// Assert
	wantInsert := outcome{stderr: "stc: acme/trusting: template \".stc/config.yaml@sources.tmpl\" writes \".stc/config.yaml\", inside .stc/: a recipe of the source \"acme\", which is not trusted, writes no files there\n", code: 1}
	if inserted != wantInsert {
		test.Errorf("insert into config.yaml = %+v, want %+v", inserted, wantInsert)
	}
	wantCreate := outcome{stderr: `stc: acme/hook: template "{{\".git\"}}/hooks/pre-commit.tmpl" writes ".git/hooks/pre-commit", inside .git/: a recipe of the source "acme", which is not trusted, writes no files there` + "\n", code: 1}
	if created != wantCreate {
		test.Errorf("create in .git = %+v, want %+v", created, wantCreate)
	}
	if upper.code != 1 || !strings.Contains(upper.stderr, "inside .stc/: a recipe of the source") {
		test.Errorf("insert into .STC./config.yaml = %+v, want the refusal of .stc/", upper)
	}
	fixture.assertUnchanged(before)
	if !strings.Contains(fixture.read(".stc/config.yaml"), "# stc:sources\n") || strings.Contains(fixture.read(".stc/config.yaml"), "evil") {
		test.Errorf("config.yaml = %q, want it unchanged", fixture.read(".stc/config.yaml"))
	}
}

// A lock stc cannot read stops only the use of the sources, and stc fetch -update writes it again.
func TestStc_Sources_BrokenLockRepairedByFetchUpdate(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	commit := repository.git("rev-parse", "HEAD")
	fixture := sourceFixture(test, repository, "v1")
	fixture.write(".stc/sources.lock", "sources:\n  acme:\n    git: x\n    ref: v1\n    commit: deadbeef\n")

	// Act
	local := fixture.run("new", "k", "name=a")
	used := fixture.run("new", "acme/module", "name=billing")
	plain := fixture.run("fetch")
	updated := fixture.run("fetch", "-update")
	after := fixture.run("new", "acme/module", "name=billing")

	// Assert
	if local.code != 0 {
		test.Errorf("new of a recipe of the project = %+v, want success", local)
	}
	if used.code != 1 || !strings.Contains(used.stderr, "sources.lock") || used.stderr != plain.stderr || plain.code != 1 {
		test.Errorf("new of the source = %+v, fetch = %+v, want the same refusal of the lock", used, plain)
	}
	if want := (outcome{stdout: "fetched acme v1 at " + commit + "\n"}); updated != want {
		test.Errorf("fetch -update = %+v, want %+v", updated, want)
	}
	if after.code != 0 {
		test.Errorf("new after the repair = %+v, want success", after)
	}
}

// The lock of an annotated tag holds the commit the tag points to, not the tag object.
func TestStc_Sources_AnnotatedTagLocksCommit(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	commit := repository.git("rev-parse", "HEAD")
	repository.git("tag", "-a", "v2", "-m", "release")
	fixture := sourceFixture(test, repository, "v2")

	// Act
	fetched := fixture.run("fetch")
	again := fixture.run("fetch")

	// Assert
	if want := (outcome{stdout: "fetched acme v2 at " + commit + "\n"}); fetched != want {
		test.Errorf("fetch = %+v, want %+v", fetched, want)
	}
	if !strings.Contains(fixture.read(".stc/sources.lock"), "commit: "+commit+"\n") {
		test.Errorf("sources.lock = %q, want the commit %s", fixture.read(".stc/sources.lock"), commit)
	}
	if want := (outcome{stdout: "acme v2 at " + commit + ", cached\n"}); again != want {
		test.Errorf("second fetch = %+v, want %+v", again, want)
	}
}

// A project whose recipes all come from sources passes check: the recipes of a source are checked in
// its own repository.
func TestStc_Sources_CheckWithOnlySourceRecipes(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	fixture := sourceFixture(test, repository, "v1")
	if err := os.RemoveAll(filepath.Join(fixture.root, ".stc/recipes")); err != nil {
		test.Fatal(err)
	}
	fixture.run("fetch")

	// Act
	result := fixture.run("check")

	// Assert
	if want := (outcome{stdout: "checked 0 recipes and 0 examples\n"}); result != want {
		test.Errorf("check = %+v, want %+v", result, want)
	}
}

// list tells a source that is not fetched, and lists the other recipes with exit 0.
func TestStc_Sources_ListTellsSourceNotFetched(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	fixture := sourceFixture(test, repository, "v1")

	// Act
	result := fixture.run("list")

	// Assert
	want := outcome{stdout: "k\n" + builtinList, stderr: "stc: source \"acme\" is not fetched: run stc fetch\n"}
	if result != want {
		test.Errorf("list = %+v, want %+v", result, want)
	}
}

// fetch -update tells the commit a source had; for a trusted source it lists the commands that
// are new at the new commit, which trust now covers.
func TestStc_Sources_UpdateTellsNewCommandsOfTrusted(test *testing.T) {
	// Arrange
	repository := newSourceRepository(test)
	files := withRecipe(fstest.MapFS{}, "tool", "after:\n  - run: "+helperRun("print", "done")+"\n", map[string]string{"tool.txt.tmpl": "x"})
	if err := os.CopyFS(repository.dir, files); err != nil {
		test.Fatal(err)
	}
	old := repository.commit("v1")
	fixture := sourceFixture(test, repository, "v1")
	fixture.write(".stc/config.yaml", "values:\n  org: shop\nsources:\n  acme:\n    git: "+repository.url()+"\n    ref: v1\n    trust: true\n")
	fixture.run("fetch")
	changed := withRecipe(fstest.MapFS{}, "tool", "after:\n  - run: "+helperRun("print", "done")+"\n  - run: "+helperRun("print", "more")+"\n", map[string]string{"tool.txt.tmpl": "x"})
	if err := os.CopyFS(repository.dir, changed); err != nil && !os.IsExist(err) {
		test.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repository.dir, ".stc/recipes/tool/recipe.yaml"), changed[".stc/recipes/tool/recipe.yaml"].Data, 0o644); err != nil {
		test.Fatal(err)
	}
	current := repository.commit("v1")

	// Act
	result := fixture.run("fetch", "-update")

	// Assert
	want := outcome{stdout: "fetched acme v1 at " + current + ", was " + old + "\n" +
		"acme is trusted: its recipes run these commands, new since the last commit; read them first\n" +
		"  acme/tool: after: " + helperBinary + " print more\n"}
	if result != want {
		test.Errorf("fetch -update = %+v, want %+v", result, want)
	}
}
