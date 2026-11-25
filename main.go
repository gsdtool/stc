// Command stc (Standard Template Construct) is a scaffolding tool: a project keeps its standard in
// .stc/ as kinds, recipes of templates with declared parameters that may include each other, and
// `stc new <kind>` applies one. It creates files, inserts text into existing files at marker
// lines, and prints what is left to do by hand. It never overwrites a file, so a file written by
// hand is never spoiled, and a refused run changes nothing.
//
// The code is in internal/app; README.md describes what stc does.
package main

import (
	"os"

	"github.com/gsdtool/stc/internal/app"
)

func main() {
	os.Exit(app.Run(os.Args[1:], os.Stdout, os.Stderr))
}
