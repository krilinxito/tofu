# ADR 0045: Messages between agents fold into one line

- **Status:** accepted
- **Date:** 2026-12-29

## Context
In a team's chats the tasks one agent hands another are long, and they looked like the user's own messages. It was hard to follow the
conversation, to know who wrote what, and to see who reports to whom. An ACP agent waiting on a connected tool said only "Waiting: mcp".

## Decision
- Fold, don't hide: a task is one line (`from → to · title · state`) that opens the whole text. The text explains what an agent does and what
  it spends, so it stays one tap away.
- The sender and receiver come from the handoffs the daemon keeps (`teamTalk.ts`). A message counts as a task only if its text is the
  handoff's, alone or after the role's brief; anything else stays a message of the user. An answer passed on with "Send to" is recognised by
  its `From <agent>:` heading, and only if that agent is in the session.
- The lead's chat shows the tasks it gave, and the worker's the answers it sent back, placed by time.
- Approvals show the text in full: the user must see what they allow.
- The daemon names the tool from the call's title, name or input (`waitlabel.go`); without any of them it says "a connected tool".

## Consequences
- Nothing changes in what agents receive, so this saves no tokens.
- The daemon keeps the last 200 handoffs: older tasks show as plain messages again.
- Mailbox messages (`tofu team msg`) are not in the chats yet.
