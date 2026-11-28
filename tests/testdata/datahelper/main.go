// Command datahelper is a data command for the tests of stc: what it prints and how it fails is
// chosen by its first argument.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	switch os.Args[1] {
	case "print": // print the second argument as it is
		fmt.Print(os.Args[2])
	case "env": // print the arguments, the environment stc gives and the working directory
		directory, _ := os.Getwd()
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"args":    os.Args[2:],
			"at":      os.Getenv("STC_AT"),
			"project": os.Getenv("STC_PROJECT"),
			"cwd":     directory,
		})
	case "fail": // fail with a reason on stderr
		fmt.Fprintln(os.Stderr, "broken input")
		fmt.Fprintln(os.Stderr, "second line")
		os.Exit(3)
	case "sleep": // run longer than any timeout of the tests
		time.Sleep(time.Minute)
	case "orphan": // leave a process behind that holds stdout open, then run longer than any timeout
		child := exec.Command(os.Args[0], "nap")
		child.Stdout = os.Stdout
		if err := child.Start(); err != nil {
			os.Exit(4)
		}
		time.Sleep(time.Minute)
	case "nap": // hold stdout open for a while
		time.Sleep(6 * time.Second)
	case "silent": // print nothing
	}
}
