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
  tofu audit [--days N] [--project P] [--json]
                                           0-token deterministic efficiency & loop-hotspot audit
  tofu team [ask|wait|msg|inbox|note|clear|cancel|diff|merge|stop] ...
                                           run by an agent of a team: hand tasks, async mailbox,
                                           shared notes, inspect/merge worktrees
  tofu mem [search|get|list|add|rm] ...    persistent project memory (SQLite FTS5, --key upsert)
  tofu spec [list|get|write] ...           lightweight Spec-Driven contracts (.tofu/specs/)
  tofu check [name]                        run deterministic project checks (.tofu/checks/) at 0 tokens
  tofu tasks [ready|list|add|claim|done|block] ...
                                           executable Task Graph on .tofu/cards with Verification Gates
  tofu mcp                                 local stdio MCP server for agents (memory, tasks, mailbox)
  tofu rm <session>                        delete an ended session from history

  tofu project ls
  tofu project add <path> [--slug S]       register a folder as a project
  tofu project rm <slug>                   unregister (never deletes files)
  tofu init [path]                         set a folder up for Tofu (.tofu/ with the board) and register it
  tofu layout <project>                    save its open sessions to .tofu/layout.json
  tofu restore <address | folder> [--into DIR] [--start]
                                           clone or pull a project, set this device up for it
                                           and (--start) open its saved sessions

  tofu integrate [--agent claude|agy|codex|opencode] [--remove] [--no-mcp]
                                           let agents report their state (hooks + statusline + tofu mcp)

  tofu pair                                print a one-time link (5 min) that pairs a phone,
                                           browser or computer
  tofu devices [revoke <id>]               paired devices, or revoke one
  tofu token [rotate]                      print this computer's own token (CLI and desktop
                                           app only), or rotate it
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
	case "audit":
		err = runAudit(os.Args[2:])
	case "team":
		err = runTeam(os.Args[2:])
	case "mem":
		err = runMem(os.Args[2:])
	case "spec":
		err = runSpec(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "tasks":
		err = runTasks(os.Args[2:])
	case "mcp":
		err = runMCP(os.Args[2:])
	case "add":
		err = runAdd(args)
	case "ls":
		err = runLs(args)
	case "end":
		err = runEnd(args)
	case "rm":
		err = runRm(args)
	case "init":
		err = runInit(args)
	case "layout":
		err = runLayout(args)
	case "restore":
		err = runRestore(args)
	case "project":
		err = runProject(args)
	case "attach":
		err = runAttach(args)
	case "token":
		err = runToken(args)
	case "pair":
		err = runPair(args)
	case "devices":
		err = runDevices(args)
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
