package app

import (
	"embed"
	"io/fs"
)

// builtinSource is the name of the source built into stc: recipes that set up stc in a project,
// stc/recipe, stc/config and the others of builtin/.stc/recipes. config.yaml cannot name a source so.
const builtinSource = "stc"

// builtinFiles holds the built-in source, a project of its own under builtin/.
//
//go:embed all:builtin
var builtinFiles embed.FS

// builtinSources gives the sources every project has before those of config.yaml: the built-in
// one, trusted, though its recipes run no commands.
func builtinSources() map[string]*source {
	files, err := fs.Sub(builtinFiles, "builtin")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	return map[string]*source{
		builtinSource: {name: builtinSource, spec: sourceSpec{Trust: true}, files: files},
	}
}
