# 0008: Dialogs are read from the screen and answered with keys; messages are typed

- **Status:** Accepted (Phase 5; the user tried it on their phone)
- **Date:** 2026-12-14

## Context

The reader view has to make a whole session usable from a phone, including "may I run this?" and multiple-choice questions. Measured on Claude
Code 2.1.346, agy 1.5.30 and psmux 3.4.0:

- No hook, statusline or transcript says which **options** a dialog offers. They also change from case to case ("always allow…", "switch to auto
  mode"), so a fixed "approve = press 1" would sometimes press the wrong thing.
- agy's questions (`ask_question`) don't even set `tool_confirmation_pending`: the statusline says `tool_use`.
- "Do you trust this folder?" appears before either agent reports anything.
- **Pasting** a message (`paste-buffer -p`) makes Claude wrap it in `<pasted_content>`, which it treats as text that isn't the user's own words.
  A single burst of about 800 characters or more counts as a paste too.
- psmux types `\n` in `send-keys -l` as the two characters `\` and `n`. `C-j` is a line break in both agents.
- agy drops characters such as `“ ” ’ — … • → €` from its input box. Phone keyboards insert several of them on their own.

## Decision

- **Reading:** `agent.ParsePrompt` finds the dialog in `capture-pane` text: below the last full-width rule, a menu with a cursor and a line of
  keys under it. Tested against captured screens of every dialog we could produce (`docs/samples/*/screen-*.txt`).
- **Answering:** the client sends the dialog's `id` (a hash of its text, options and checkboxes) and the index of an option. The daemon checks that
  the screen still shows that dialog, moves with the arrow keys, checks that the cursor is on that option, and only then presses Enter. Anything
  unexpected is a 409 and nothing is confirmed. Tofu never chooses by itself: one answer is one tap by the user.
- **Messages** are typed, not pasted: `send-keys -l` in pieces of at most 500 bytes, `C-j` between lines, then Enter. They are refused (409) while
  a dialog is open, because the keys would answer it. Control characters are refused. For agy the dropped characters are replaced with plain ones.
- **States:** while an agent is starting, and while agy works, the daemon's 2 s reconcile also looks for a dialog on the screen → `needs_input`.
- **Live updates:** the conversation is a long poll on `GET …/transcript?after=`, not a WebSocket: a request that fails is simply repeated from
  the same offset. `/events` keeps carrying only states, so clients that don't show a conversation never receive its text.

## Alternatives

- `PermissionRequest` hooks can answer permissions, but hooks must stay observe-only (AGENTS.md rule 2, ADR 0007).
- Numeric shortcuts (`1`, `2`) are shorter, but nothing can be checked between the key and its effect.

## Consequences

- A new version of an agent can draw its dialogs differently. Then no options are found and the reader says the agent needs you, with a button to
  open the terminal. Capture the new screens, add them to the samples and adjust the parser.
- The daemon runs one extra `capture-pane` every 2 s per agy agent that is working.
