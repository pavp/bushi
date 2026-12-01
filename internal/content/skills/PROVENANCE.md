# Skill provenance

Upstream sources of Bushi's skills. Generic improvements go upstream first, then are pulled here by hand; Bushi-only behavior stays in bounded sections. Exception: substacks and milestone roadmaps in the bushi-slice-plan and bushi-slice-diff Bushi sections were built here first (user decision, 2026-12-01); take them upstream after real use. Exception: bushi-evidence rewrites the evidence shape (check kinds, the short block, the commit rule replacing tree binding) and the walk prompt rules directly here (user decision, 2026-12-01: "has los cambios directo en bushi"); its copy diverges from upstream verify-before-pr by design. The frontmatter descriptions are Bushi's own, shortened to fit the start-up budget; keep them when pulling.

| Skill | Upstream repository | Upstream path | Version | Commit |
|---|---|---|---|---|
| bushi-slice-plan | https://github.com/pavp/skillkit | skills/workflow/slice-plan | 1.8.1 (frontmatter) | fa2b26bfbdcc14bbf91c312418e22e4a861a1f67 |
| bushi-slice-diff | https://github.com/pavp/skillkit | skills/workflow/slice-diff | 1.8.1 (frontmatter) | fa2b26bfbdcc14bbf91c312418e22e4a861a1f67 |
| bushi-evidence | https://github.com/pavp/skillkit | skills/workflow/verify-before-pr | 1.10.1 (frontmatter) | 101b135979c9685d5d15f1ca7c09b4f9224b2bff |
| bushi-work-unit-commits | gentleman-programming work-unit-commits skill (Apache-2.0) | work-unit-commits/SKILL.md | 1.0 (frontmatter) | rewritten for Bushi; no upstream commit pinned |
