# 0006. Adapter describes, core writes

- Status: Accepted
- Date: 2026-11-27
- Supersedes: the adapter model in 0004

## Context

ADR 0004 modeled the adapter on the base project's interface: path getters, injection strategies and capability booleans, with feature code asking the adapter for paths and writing files itself. The install pipeline, uninstall and upgrade decisions (`docs/feature-decisions.md`) put ownership, the manifest, the surgical JSON writer and the plan in one core pipeline, and drop the base planner and pipeline runner.

## Decision

- The adapter renders the runtime-neutral desired state into a pure, ordered list of artifacts (whole files and JSON entries with ownership policies). Core plans, classifies, writes, verifies and records them. The adapter never writes files.
- The adapter also supplies typed runtime pieces: config root resolution, the Engram slug and plugin probes, runtime checks, and a separate hook event codec.
- Bushi does not detect or special-case any other harness or product.
  - Exception (2026-12-21): on Pi, install looks for an existing `pi-web-access` package entry and, when the user already has one, leaves it alone instead of adding and updating its own copy (always the latest version, so new releases reach users without a Bushi release or test); two entries of one package would replace each other.
- Details: `docs/feature-decisions.md`, section Adapters.

## Consequences

- Feature code produces desired state, not files; adding a runtime means a new renderer and codec.
- The package list in 0004 no longer includes `components/` writers, `planner/` or `pipeline/`.
- Uninstall works from the manifest alone, without rendering.
