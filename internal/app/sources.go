package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// A source is a repository of recipes shared by projects: itself a project, with .stc/recipes/ and
// .stc/partials/. config.yaml names each source with its git URL and ref; stc fetch resolves the
// ref to a commit, keeps the files in the cache by commit and writes the commits to
// .stc/sources.lock. Every other command uses the lock and the cache only, never the network.
const (
	lockFile        = "sources.lock"
	envCache        = "STC_CACHE"
	fetchTimeout    = 5 * time.Minute
	sourceRecipeSep = "/"
	lockFileHeader  = "# Written by stc fetch: the commit of each source. Commit this file.\n"
)

// commitPattern is a full commit hash, SHA-1 or SHA-256: what a lock may hold, so a lock edited by
// hand cannot pass git an option.
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// gitProtocols are the protocols git may use for a source: not ext::, which runs a command.
const gitProtocols = "https:ssh:git:file"

// sourceSpec is one source of config.yaml.
type sourceSpec struct {
	Git   string `yaml:"git"`
	Ref   string `yaml:"ref"`
	Trust bool   `yaml:"trust"` // its recipes may run data and after commands
}

// lockedSource is one source of sources.lock.
type lockedSource struct {
	Git    string `yaml:"git"`
	Ref    string `yaml:"ref"`
	Commit string `yaml:"commit"`
}

// lockDocument is sources.lock.
type lockDocument struct {
	Sources map[string]lockedSource `yaml:"sources"`
}

// source is a source of the project as a run can use it.
type source struct {
	name     string
	spec     sourceSpec
	dir      string            // the files of the commit in the cache, "" when not there
	files    fs.FS             // the files of dir, or of stc for the built-in source
	problem  string            // why it cannot be used, "" when it can
	partials map[string]string // of the source, read on first use
}

// lockDisplay is the lock file as refusals name it.
func lockDisplay() string {
	return projectDirectory + "/" + lockFile
}

// cacheRoot gives the directory stc keeps fetched sources in: STC_CACHE, or stc in the user cache.
func cacheRoot() (string, error) {
	if directory := os.Getenv(envCache); directory != "" {
		return directory, nil
	}
	directory, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("cache directory: %w", err)
	}
	return filepath.Join(directory, "stc"), nil
}

// commitDir gives where the files of a commit of a git repository are kept in the cache.
func commitDir(cache, git, commit string) string {
	sum := sha256.Sum256([]byte(git))
	return filepath.Join(cache, "sources", hex.EncodeToString(sum[:8]), commit)
}

// checkSources gives the refusals of the sources of config.yaml at displayPath, each on its own.
func checkSources(displayPath string, specs map[string]sourceSpec) []string {
	var refusals []string
	for _, name := range slices.Sorted(maps.Keys(specs)) {
		spec := specs[name]
		switch {
		case name == builtinSource:
			refusals = append(refusals, fmt.Sprintf(msgSourceBuiltin, displayPath, name))
		case !keyPattern.MatchString(name):
			refusals = append(refusals, fmt.Sprintf(msgSourceNameInvalid, displayPath, name))
		case spec.Git == "" || spec.Ref == "":
			refusals = append(refusals, fmt.Sprintf(msgSourceIncomplete, displayPath, name))
		case strings.HasPrefix(spec.Git, "-") || strings.HasPrefix(spec.Ref, "-") || hasControl(spec.Git+spec.Ref):
			refusals = append(refusals, fmt.Sprintf(msgSourceDash, displayPath, name))
		}
	}
	return refusals
}

// readSources checks the sources of config.yaml against sources.lock and the cache, and gives each
// as a run can use it: a source not fetched, or changed since, or with a lock that cannot be read,
// has the problem that says so. The sources themselves are checked by checkConfig.
func (current *project) readSources(specs map[string]sourceSpec) []string {
	if len(specs) == 0 {
		return nil
	}
	lock, lockProblem := current.readLock()
	cache, cacheErr := cacheRoot()
	for name, spec := range specs {
		usable := &source{name: name, spec: spec}
		locked, isLocked := lock.Sources[name]
		switch {
		case lockProblem != "":
			usable.problem = lockProblem
		case !isLocked:
			usable.problem = fmt.Sprintf(msgSourceNotFetched, name)
		case locked.Git != spec.Git || locked.Ref != spec.Ref:
			usable.problem = fmt.Sprintf(msgSourceChanged, name)
		case cacheErr != nil:
			usable.problem = fmt.Sprintf(msgSourceNotFetched, name)
		default:
			usable.dir = commitDir(cache, spec.Git, locked.Commit)
			if info, err := os.Stat(usable.dir); err != nil || !info.IsDir() {
				usable.problem = fmt.Sprintf(msgSourceNotFetched, name)
				usable.dir = ""
			} else if root, err := os.OpenRoot(usable.dir); err != nil {
				usable.problem = fmt.Sprintf(msgSourceNotFetched, name)
			} else {
				// A source reads no file outside its own directory, through a link or otherwise.
				usable.files = root.FS()
			}
		}
		current.sources[name] = usable
	}
	return nil
}

// readLock reads sources.lock, empty when there is none.
func (current *project) readLock() (lockDocument, string) {
	lock := lockDocument{Sources: map[string]lockedSource{}}
	content, err := os.ReadFile(filepath.Join(current.root, projectDirectory, lockFile))
	if errors.Is(err, fs.ErrNotExist) {
		return lock, ""
	}
	if err != nil {
		return lock, fmt.Sprintf(msgFileUnreadable, lockDisplay(), err.Error())
	}
	if refusals := decodeStrict(lockDisplay(), content, &lock); len(refusals) > 0 {
		return lock, strings.Join(refusals, "\n")
	}
	if lock.Sources == nil {
		lock.Sources = map[string]lockedSource{}
	}
	for _, name := range slices.Sorted(maps.Keys(lock.Sources)) {
		if !commitPattern.MatchString(lock.Sources[name].Commit) {
			return lock, fmt.Sprintf(msgLockCommitInvalid, lockDisplay(), name)
		}
	}
	return lock, ""
}

// splitRecipeName gives the source and the recipe of a recipe name: "acme/domain" is the recipe domain of
// the source acme; a name without / is a recipe of the project.
func splitRecipeName(name string) (string, string) {
	sourceName, recipeName, found := strings.Cut(name, sourceRecipeSep)
	if !found {
		return "", name
	}
	return sourceName, recipeName
}

// qualify gives the name of a recipe an include names: inside a source, a name without / is a recipe of
// the same source.
func qualify(name string, from *recipe) string {
	if from.source == "" || strings.Contains(name, sourceRecipeSep) {
		return name
	}
	return from.source + sourceRecipeSep + name
}

// sourceRecipeNames gives the recipes of the sources a run can use, as source/recipe, in name order:
// of the built-in source only with builtin, else of the others.
func (current *project) sourceRecipeNames(builtin bool) []string {
	var names []string
	for _, sourceName := range slices.Sorted(maps.Keys(current.sources)) {
		usable := current.sources[sourceName]
		if usable.problem != "" || (sourceName == builtinSource) != builtin {
			continue
		}
		for _, recipeName := range recipesIn(usable.files, recipesDisplay()) {
			names = append(names, sourceName+sourceRecipeSep+recipeName)
		}
	}
	return names
}

// recipesIn gives the directories of recipesDir in files that have a recipe.yaml, in name order.
func recipesIn(files fs.FS, recipesDir string) []string {
	entries, err := fs.ReadDir(files, recipesDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if _, err := fs.Stat(files, recipesDir+"/"+entry.Name()+"/"+manifestFile); entry.IsDir() && err == nil {
			names = append(names, entry.Name())
		}
	}
	return names
}

// untrustedCommands gives a refusal per command a recipe of a source runs, data run or after, when
// config.yaml does not trust the source: a source that is not trusted only creates and inserts.
func (current *project) untrustedCommands(loaded *recipe) []string {
	usable, known := current.sources[loaded.source]
	if loaded.source == "" || !known || usable.spec.Trust {
		return nil
	}
	var refusals []string
	for _, name := range loaded.dataOrder {
		if len(loaded.manifest.Data[name].Run) > 0 {
			refusals = append(refusals, fmt.Sprintf(msgUntrustedData, loaded.at("data", name), name, loaded.source, loaded.source))
		}
	}
	for index := range loaded.manifest.After {
		refusals = append(refusals, fmt.Sprintf(msgUntrustedAfter, loaded.at("after", index), index+1, loaded.source, loaded.source))
	}
	return refusals
}

// sourceRecipePlace gives the files the recipe recipeName of a source is in, or the refusal of a source
// the run cannot use.
func (current *project) sourceRecipePlace(sourceName, recipeName string) (files fs.FS, displayPath string, partials map[string]string, refusals []string) {
	usable, known := current.sources[sourceName]
	if !known {
		return nil, "", nil, []string{current.unknownRecipe(sourceName + sourceRecipeSep + recipeName)}
	}
	if usable.problem != "" {
		return nil, "", nil, []string{usable.problem}
	}
	if usable.partials == nil {
		partials, partialRefusals := readPartials(usable.files)
		if len(partialRefusals) > 0 {
			for index, line := range partialRefusals {
				partialRefusals[index] = strings.Replace(line, "stc: ", "stc: "+sourceName+sourceRecipeSep, 1)
			}
			return nil, "", nil, partialRefusals
		}
		usable.partials = partials
	}
	displayPath = sourceName + sourceRecipeSep + recipesDisplay() + "/" + recipeName + "/" + manifestFile
	return usable.files, displayPath, usable.partials, nil
}

// runFetch fetches the sources of config.yaml and writes sources.lock: a source whose lock entry
// matches its config.yaml keeps its commit, fetched again only when the cache lacks it; any other,
// or every one with -update, has its ref resolved again.
func runFetch(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("fetch", flag.ContinueOnError)
	update := flags.Bool("update", false, "resolve every ref again")
	positional, err := parseFlags(flags, args, stdout, stderr)
	if err != nil {
		return exitOfFlags(err)
	}
	if len(positional) > 0 {
		return refuse(stderr, []string{fmt.Sprintf(msgExtraArgument, "fetch", positional[0])})
	}
	current, refusals := openProject()
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}
	fetched := maps.Clone(current.sources)
	delete(fetched, builtinSource)
	if len(fetched) == 0 {
		printLines(stdout, []string{msgNoSources})
		return exitSuccess
	}
	if _, err := exec.LookPath("git"); err != nil {
		return refuse(stderr, []string{msgGitMissing})
	}
	cache, err := cacheRoot()
	if err != nil {
		return refuse(stderr, []string{fmt.Sprintf(msgFetchFailed, "", err.Error())})
	}
	// -update resolves every ref again, so it needs nothing of the lock, which may be broken: it
	// only tells the commits it had.
	lock, refusal := current.readLock()
	if refusal != "" && !*update {
		return refuse(stderr, []string{refusal})
	}

	written := lockDocument{Sources: map[string]lockedSource{}}
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(fetched)) {
		spec := fetched[name].spec
		locked, isLocked := lock.Sources[name]
		keep := isLocked && !*update && locked.Git == spec.Git && locked.Ref == spec.Ref
		commit, fetched, problem := "", false, ""
		if keep {
			commit = locked.Commit
			if _, err := os.Stat(commitDir(cache, spec.Git, commit)); err != nil {
				fetched, problem = true, fetchCommit(cache, spec.Git, commit)
			}
		} else {
			commit, problem = fetchRef(cache, spec.Git, spec.Ref)
			fetched = true
		}
		if problem == "" {
			problem = checkSourceRecipes(commitDir(cache, spec.Git, commit), name)
		}
		if problem != "" {
			refusals = append(refusals, fmt.Sprintf(msgFetchFailed, name, problem))
			continue
		}
		written.Sources[name] = lockedSource{Git: spec.Git, Ref: spec.Ref, Commit: commit}
		switch {
		case isLocked && locked.Git == spec.Git && locked.Commit != commit:
			lines = append(lines, fmt.Sprintf(msgFetchedChanged, name, spec.Ref, commit, locked.Commit))
			if spec.Trust {
				lines = append(lines, changedCommands(name, commitDir(cache, spec.Git, locked.Commit), commitDir(cache, spec.Git, commit))...)
			}
		case fetched:
			lines = append(lines, fmt.Sprintf(msgFetched, name, spec.Ref, commit))
		default:
			lines = append(lines, fmt.Sprintf(msgCached, name, spec.Ref, commit))
		}
	}
	if len(refusals) > 0 {
		return refuse(stderr, refusals)
	}

	var content bytes.Buffer
	content.WriteString(lockFileHeader)
	encoder := yaml.NewEncoder(&content)
	encoder.SetIndent(2)
	if err := encoder.Encode(written); err != nil {
		return refuse(stderr, []string{fmt.Sprintf(msgFetchFailed, "", err.Error())})
	}
	if err := replaceFile(current.disk, projectDirectory+"/"+lockFile, content.Bytes(), filePermission); err != nil {
		printLines(stderr, []string{fmt.Sprintf(msgWriteFailed, lockDisplay(), err.Error())})
		return exitWriteFailure
	}
	printLines(stdout, lines)
	return exitSuccess
}

// changedCommands gives the lines of the commands of the recipes of a trusted source at its new
// commit that its recipes at the old commit did not have: trust carries over to the new commit, so
// they are for the user to read. The old commit may be missing from the cache, and then every
// command is new.
func changedCommands(name, oldDirectory, newDirectory string) []string {
	old, current := sourceCommands(oldDirectory), sourceCommands(newDirectory)
	var lines []string
	for _, recipeName := range slices.Sorted(maps.Keys(current)) {
		for _, command := range current[recipeName] {
			if !slices.Contains(old[recipeName], command) {
				lines = append(lines, fmt.Sprintf(msgCommandChanged, name+sourceRecipeSep+recipeName, command))
			}
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return append([]string{fmt.Sprintf(msgTrustedChanged, name)}, lines...)
}

// sourceCommands gives the commands of each recipe of the source files in directory, by recipe; a
// recipe that cannot be read has none.
func sourceCommands(directory string) map[string][]string {
	files := os.DirFS(directory)
	commands := map[string][]string{}
	for _, recipeName := range recipesIn(files, recipesDisplay()) {
		place := recipesDisplay() + "/" + recipeName
		source, err := fs.ReadFile(files, place+"/"+manifestFile)
		if err != nil {
			continue
		}
		loaded := &recipe{name: recipeName, files: files, directory: place, displayPath: place + "/" + manifestFile}
		if len(loaded.parse(source)) == 0 {
			commands[recipeName] = recipeCommands(loaded)
		}
	}
	return commands
}

// checkSourceRecipes gives the problem of a fetched source without .stc/recipes/, or "".
func checkSourceRecipes(directory, name string) string {
	if info, err := os.Stat(filepath.Join(directory, projectDirectory, recipesDirectory)); err != nil || !info.IsDir() {
		return fmt.Sprintf(problemSourceWithoutRecipes, name)
	}
	return ""
}

// fetchRef fetches ref of the repository git into the cache and gives its commit.
func fetchRef(cache, git, ref string) (string, string) {
	temporary, problem := fetchToTemporary(cache, git, ref)
	if problem != "" {
		return "", problem
	}
	defer os.RemoveAll(temporary)
	commit, problem := runGit(temporary, "rev-parse", "FETCH_HEAD^{commit}")
	if problem != "" {
		return "", problem
	}
	return commit, keepCheckout(temporary, commitDir(cache, git, commit))
}

// fetchCommit fetches commit of the repository git into the cache, by its hash, and checks that
// the repository gives that commit.
func fetchCommit(cache, git, commit string) string {
	temporary, problem := fetchToTemporary(cache, git, commit)
	if problem != "" {
		return problem
	}
	defer os.RemoveAll(temporary)
	got, problem := runGit(temporary, "rev-parse", "FETCH_HEAD^{commit}")
	switch {
	case problem != "":
		return problem
	case got != commit:
		return fmt.Sprintf(problemCommitMismatch, got, commit)
	}
	return keepCheckout(temporary, commitDir(cache, git, commit))
}

// fetchToTemporary fetches revision of git into a new repository in the cache and checks it out.
func fetchToTemporary(cache, git, revision string) (string, string) {
	if err := os.MkdirAll(cache, directoryPermission); err != nil {
		return "", err.Error()
	}
	temporary, err := os.MkdirTemp(cache, "fetch-")
	if err != nil {
		return "", err.Error()
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"fetch", "--quiet", "--depth", "1", "--", git, revision},
		{"checkout", "--quiet", "FETCH_HEAD"},
	} {
		if _, problem := runGit(temporary, args...); problem != "" {
			_ = os.RemoveAll(temporary)
			return "", problem
		}
	}
	return temporary, ""
}

// keepCheckout moves the files of a checkout, without .git, to their place in the cache. A place
// another fetch filled first is kept as it is.
func keepCheckout(temporary, place string) string {
	if err := os.RemoveAll(filepath.Join(temporary, ".git")); err != nil {
		return err.Error()
	}
	if problem := irregularFile(temporary); problem != "" {
		return problem
	}
	if _, err := os.Stat(place); err == nil {
		return ""
	}
	if err := os.MkdirAll(filepath.Dir(place), directoryPermission); err != nil {
		return err.Error()
	}
	files, err := os.MkdirTemp(filepath.Dir(place), "files-")
	if err != nil {
		return err.Error()
	}
	if err := os.CopyFS(files, os.DirFS(temporary)); err != nil {
		_ = os.RemoveAll(files)
		return err.Error()
	}
	if err := os.Rename(files, place); err != nil {
		_ = os.RemoveAll(files)
		if _, statErr := os.Stat(place); statErr == nil {
			return ""
		}
		return err.Error()
	}
	return ""
}

// irregularFile gives the problem of the first file under directory that is neither a regular
// file nor a directory, such as a symbolic link, which could lead a template to a file outside
// the source; or "".
func irregularFile(directory string) string {
	var found string
	err := filepath.WalkDir(directory, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() && !entry.IsDir() {
			relative, _ := filepath.Rel(directory, filePath)
			found = filepath.ToSlash(relative)
			return filepath.SkipAll
		}
		return nil
	})
	switch {
	case err != nil:
		return err.Error()
	case found != "":
		return fmt.Sprintf(problemIrregularFile, found)
	}
	return ""
}

// runGit runs git with args in directory and gives its output trimmed, or the problem: git's
// first line on stderr.
func runGit(directory string, args ...string) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = directory
	command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL="+gitProtocols)
	command.WaitDelay = waitDelay
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		reason := err.Error()
		if line := firstLine(stderr.String()); line != "" {
			reason = line
		}
		return "", fmt.Sprintf(problemGit, strings.Join(args[:1], " "), reason)
	}
	return strings.TrimSpace(stdout.String()), ""
}
