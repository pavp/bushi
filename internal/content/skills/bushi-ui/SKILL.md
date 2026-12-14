---
name: bushi-ui
description: "Rules for any change to a user interface: list its states and, with a mock or other reference, build to it in a bounded fix-and-compare loop. Load before the first edit of UI code."
license: Apache-2.0
metadata:
  author: pedro-villarreal(pavp)
  version: "1.0.0"
---

## Activation Contract

Load before the first edit of any change to a user interface: a page, screen, component, form, table, modal, navigation, layout or styling, with or without a reference. The states rule applies to every such change; the reference sections apply only when the user gave a reference (an image, an artifact, a mockup). Load `bushi-browser-safety` before the first browser call.

## Hard Rules

- Reuse the project's components and tokens. A value with no project token is a conflict to report: keep it local to the change and never add or change a project token yourself.
- For UI that shows data or takes input, list its loading, empty, error and long-content states before building; each one is a criterion or declared out of scope with a reason.
- Before the first edit, state in one message the reference's classification, the states and the checklist; with a task document they go in the document instead.
- Classify a reference once, before building, as a wireframe or a visual target, and state it in one line; choose a visual target when unsure. A wireframe binds structure only.
- Write the reference checklist from the reference alone, before building: the structure tier (regions present and their order, labels and copy, visible states, the components used, five to ten items per screen) and, for a visual target, a visual tier (type size and weight, colour, spacing, alignment, at most eight items per screen). Take exact values when the source has them (HTML, CSS, design-tool variables) and map each to the nearest project token.
- Compare with a viewport screenshot at the reference's width, never a full-page capture; a reference taller than the viewport is compared in viewport-height steps.
- Fix every difference you can and compare again: stop when no difference is left, a round fixes nothing, or after three rounds. A difference in position, size, spacing or alignment is always one you can fix; it never reaches the user as a remaining difference.
- Content that differs from the reference's sample data is not a difference. Only the screens the request names change to match the reference.
- Report only what remains: what you cannot fix and why, what conflicts with the project's design system, or what the reference leaves ambiguous; only the user accepts one.

## Decision Gates

| Situation | Action |
|---|---|
| No reference | States rule only; say what you could not exercise in a browser |
| Reference is a wireframe | Structure tier only; no visual tier, no visual loop |
| Reference is a visual target | Both tiers and the fix loop |
| A value has no project token | Report it as a design-system conflict |
| The reference contradicts the ticket or the user's words | Ask which wins before building |
| A difference persists after a round that fixed nothing | Stop the loop and report it with its reason |

## Execution Steps

1. Read the project's components, tokens and a sibling screen that does something similar.
2. List the states. With a reference: classify it, then write the checklist.
3. Record before the first edit. With a task document, the classification goes in a `decision` Log line, the checklist under `## Notes` as `### Reference checklist`, and the states as specs. Without one, give the classification, the states and the checklist in one message before the first edit.
4. Build, then run the loop: capture, compare region by region against the checklist and the reference, fix, capture again.
5. Close with the report below.

## Output Contract

The close report gives the rounds run, each remaining difference with its kind (cannot fix and why, design-system conflict, ambiguous in the reference) or `none`, the states built or declared out of scope, and what could not be exercised or compared, stated as unverified.

## References

- `bushi-browser-safety`: limits for every browser call.
- `bushi-evidence`: the reference card and checklist check at evidence time.
