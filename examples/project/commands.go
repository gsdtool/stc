package main

// commands are the commands of greeter by name. bop inserts new ones above the marker line.
var commands = map[string]func(){
	"hello": hello,
	// bop:commands
}
