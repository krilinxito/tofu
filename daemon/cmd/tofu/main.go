// Command tofu is the Tofu daemon and CLI (DESIGN §22).
package main

import (
	"fmt"
	"os"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "dev"

const usage = `tofu: run coding agents in parallel and control them from anywhere

Usage:
  tofu daemon                         run the daemon (foreground)
  tofu new <project> <agent> [title]  start a session (agent: claude | agy | shell)
  tofu ls [-a]                        list sessions on this host (-a: include ended)
  tofu attach <session>               attach this terminal (session: id or 6-char sid)
  tofu token [rotate]                 print the API token and debug page URL, or rotate it
  tofu version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "daemon":
		err = runDaemon(args)
	case "new":
		err = runNew(args)
	case "ls":
		err = runLs(args)
	case "attach":
		err = runAttach(args)
	case "token":
		err = runToken(args)
	case "version", "--version", "-v":
		fmt.Println("tofu", Version)
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "tofu: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tofu:", err)
		os.Exit(1)
	}
}
