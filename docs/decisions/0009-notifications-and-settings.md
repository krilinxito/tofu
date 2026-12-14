# 0009: Notifications are opt-in, say little, and are decided by looking at the sessions

- **Status:** Accepted (Phase 4; the user received the test on their phone). The ntfy app is provisional: the user wants Tofu's own
  notifications once there are apps (Phases 7 and 10)
- **Date:** 2026-12-14

## Context

The phone has to buzz when an agent needs the user, and only then. Checked against the docs and the real ntfy.sh (2026-12-14):

- A topic is a password: whoever knows it can read it. The server sees the text and keeps it for 12 hours. ntfy.sh allows 250 messages a day.
- Messages with the same `sequence_id` replace each other, and `PUT /<topic>/<sequence_id>/clear` takes one off the phone (Android and web app).
- Android opens `ntfy://<host>/<topic>?display=…` in the app and subscribes.

## Decision

- **Off until the user turns it on** in Settings. Nothing goes to ntfy before that. Turning it on makes a random topic.
- **Little is said.** By default only "Claude Code needs you". "Show session names" adds the session's name, project, device and a link. Nothing from
  a conversation is ever sent. Errors that reach the log don't name the topic, and redirects aren't followed.
- **Decided by looking** at the live sessions every 2 s instead of reacting to each event. A state has to last 3 s, so a permission that resolves
  itself says nothing. One notification per session, at most one per minute; a new one replaces the old, and it is cleared when nothing in that
  session is waiting any more. What was already waiting when the daemon started, or when notifications were turned on, isn't told.
- **The user is there** if they touched Tofu (pointer, keys, wheel) on any device in the last 60 s; the web client says so over `/events`
  (`{"type":"active"}`). Meanwhile questions and finished turns wait, and errors count as seen. This replaces "the app window is focused" from the
  first spec: a window left focused on an empty desk would have silenced exactly the notifications that matter.
- **Settings** changed in the app live in the database (`settings` table) and win over `config.toml`, which Tofu never writes: it belongs to the
  user, with their comments.

## Alternatives

- Web Push needs no extra app, but it needs HTTPS and a service worker per device, and browsers on Android delay it. It can be added later.
- A self-hosted ntfy keeps the text private. It already works (Settings → Server and topic), as long as the server doesn't ask for a login.

## Consequences

- If the user walks away from a question they just saw, the phone buzzes a minute later.
- A phone that is offline when a notification is cleared may keep showing it.
