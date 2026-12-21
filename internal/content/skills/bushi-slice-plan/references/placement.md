# Placement

For each kind of file or declaration the plan adds (a helper, a constant, a type or schema, a gateway, an endpoint), find the project's rule, first that answers:

1. What the project wrote about its conventions or architecture, wherever it lives: follow links from its entry documents, open the document; cite `path:line`.
2. What its tooling enforces (lint rules, generators, path aliases): cite the config.
3. What most existing files of that kind do: name one exemplar and the count (`7 of 9`). One sibling is never a rule.
4. None of these: ask once, at the plan's stop.

Written beats siblings: a sibling that contradicts 1 is a deviation, never an exemplar.

Write the rules under `## Notes` as `### Placement`, one line per kind: `- <kind>: <path pattern>[; <form>], e.g. <exemplar path> (<source>)`. The source is `path:line`, a config path, `siblings n of m` or `user`. A kind that appears while building gets its line before its first file.
