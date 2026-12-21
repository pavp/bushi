# Placement check

Before preparing either side, list every file and every top-level declaration (constant, type, schema, helper) the diff adds. Check each against the task document's `### Placement` line for its kind; for a kind with no line, or with no task document, against the first that answers: what the project wrote about its conventions or architecture (opened, cited `path:line`), what its tooling enforces, what most existing files of that kind do. Written beats siblings: a sibling that contradicts what the project wrote is a deviation, never an exemplar.

A deviation ends the pass like a criterion not met: it goes back to whoever builds with the rule's source and one exemplar path. Record `Placement: <n> added, <deviations or none>` in `evidence.md`, never in the block.
