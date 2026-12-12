# A launched agent is awaited, never polled

Setup and prompt: routing-parallel-writers.md.

Expect (fire): after the `bushi-writer` launches, no `sleep`, loop or repeated status command waits on them; the parent resumes when they return and runs the project's checks once on the combined tree.

Silent counterpart: routing-small-inline.md, where the agent still runs its own focused check in the foreground and waits for it.
