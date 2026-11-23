// Command greeter is the example project of bop: `bop ... KIND=command NAME=<name>` adds a
// command to it.
package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) == 2 {
		if command, ok := commands[os.Args[1]]; ok {
			command()
			return
		}
	}

	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	slices.Sort(names)
	fmt.Fprintf(os.Stderr, "usage: greeter <%s>\n", strings.Join(names, "|"))
	os.Exit(2)
}
