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
  tofu daemon                              run the daemon (foreground)
  tofu start                               run it in the background, if it isn't running
  tofu stop                                stop it (agents keep running)

  tofu new <project> [agent] [--title T]   start a session, optionally with its first agent
  tofu add <session> <agent> [--task T] [--worktree NAME] [--warn PCT] [--stop PCT]
                                           add an agent to a session (claude | agy | shell),
                                           with a first message, its own worktree and budget
  tofu ls [-a]                             sessions and their agents (-a: include history)
  tofu attach <agent>                      attach this terminal to an agent
  tofu end <session>                       stop all of a session's agents
  tofu usage [--json]                      what agents used of the subscriptions; run by an
                                           agent, also its own task's budget and what's left
  tofu rm <session>                        delete an ended session from history

  tofu project ls
  tofu project add <path> [--slug S]       register a folder as a project
  tofu project rm <slug>                   unregister (never deletes files)

  tofu integrate [--agent claude|agy] [--remove]
                                           let agents report their state (hooks + statusline)

  tofu pair                                print the link that pairs a browser or phone
  tofu token [rotate]                      print the API token, or rotate it
  tofu version

Sessions and agents accept a full id or its last 6 characters.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "hook":
		runHook(args)
	case "statusline":
		runStatusline(args)
	case "integrate":
		err = runIntegrate(args)
	case "daemon":
		err = runDaemon(args)
	case "start":
		err = runStart(args)
	case "stop":
		err = runStop(args)
	case "new":
		err = runNew(args)
	case "usage":
		err = runUsage(os.Args[2:])
	case "add":
		err = runAdd(args)
	case "ls":
		err = runLs(args)
	case "end":
		err = runEnd(args)
	case "rm":
		err = runRm(args)
	case "project":
		err = runProject(args)
	case "attach":
		err = runAttach(args)
	case "token":
		err = runToken(args)
	case "pair":
		err = runPair(args)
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
