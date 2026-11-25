package main

// commands are the commands of greeter by name. stc inserts new ones above the marker line.
var commands = map[string]func(){
	"hello": hello,
	// stc:commands
}
