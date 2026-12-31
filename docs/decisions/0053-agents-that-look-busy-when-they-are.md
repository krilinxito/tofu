# ADR 0053: Agents look busy when they are, and ask once

- **Status:** accepted
- **Date:** 2026-12-31

## Context
Tofu showed agents resting that said they were working, and sometimes told the same approval twice. The second one, when answered, said it was no
longer waiting.

Resting while working:
- Claude can end its turn with a command running in the background and go on by itself when it is done. Its `Stop` hook lists it in
  `background_tasks` (`type: shell`), but Tofu only read the subagents there. Measured with Claude Haiku: idle for the ~17 s the command took.
- A `Stop` hook of the user's can make Claude go on without a new prompt: nothing took it out of idle.
- The home cat didn't count agents running a command, and the lounge called every cat "resting", even roles that hadn't started.
- The sidebar's "Working" group had every session that needed nothing, idle ones included.

Asking twice:
- An approval was recognized by when the agent that asked last changed state, so that agent going on or ending its turn made it news again.
- An agent repeating `tofu team ask` created a second approval for the same task.
- Claude's late `Notification` about a question could arrive after its answer.
- A browser that subscribed again kept its old address too, and its notifications stayed on screen after being answered elsewhere.

## Decision
- An agent has `background`: what it left running, from `Stop`. Its state stays **idle**: it takes messages, and a server left running must not
  look like an endless turn. The screens show it as busy, "In background: …".
- A tool used by the agent itself puts an idle one back to working.
- Running a command is work ("Running: …"); only waiting for the team is waiting. Each cat says what it is up to and since when, and the sidebar
  has "Working" and "Idle" apart.
- Notifications recognize an approval by its own id, in the daemon and in the desktop app. A question less isn't news.
- The same task asked again by the same agent while it awaits approval is the same handoff. Giving the same answer twice is no error; a different
  one still is.
- An answer given in Tofu ends the wait at once, and a notice that names no tool is ignored for 10 s after it.
- A paired device has one push address. An open page closes the notifications of sessions with nothing to tell.

## Consequences
- Only Claude reports background tasks. Antigravity (measured) stays in its turn until they end.
- The list is as of the last `Stop`: a command stopped by hand shows until the agent's next turn.
- A phone with both the ntfy topic and Tofu's own notifications still gets one from each: they can't be told apart.
